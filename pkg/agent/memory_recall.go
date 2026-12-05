// PicoClaw - Ultra-lightweight personal AI agent
// License: MIT
//
// Copyright (c) 2026 PicoClaw contributors

package agent

import (
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/sipeed/picoclaw/pkg/config"
	"github.com/sipeed/picoclaw/pkg/logger"
	"github.com/sipeed/picoclaw/pkg/providers"
	"github.com/sipeed/picoclaw/pkg/tokenizer"
	"github.com/sipeed/picoclaw/pkg/utils"
)

// Query-recall for long-term memory.
//
// GetMemoryContext injects the whole memory store (MEMORY.md + recent daily
// notes) into the system prompt on every turn, so the per-turn token cost
// grows linearly with the size of the memory. This file implements the
// alternative used when the store outgrows a fixed budget: the memory is
// split into chunks, the chunks are ranked against the current user message
// with BM25, and only the best-fitting chunks are injected. Identity and
// bootstrap files are unaffected — they are separate prompt parts and stay
// always-injected.
//
// The index is rebuilt from the in-memory strings on each call. Memory files
// are small (tens of KB), so this is cheap and keeps the store stateless:
// no on-disk index to invalidate when MEMORY.md is edited.

const (
	// defaultMemoryRecallBudgetTokens caps the estimated tokens of memory
	// injected into the system prompt when query-recall is active.
	defaultMemoryRecallBudgetTokens = 1500

	// maxMemoryChunkTokens is the soft cap for a single recall chunk.
	// Keeping chunks well below the budget lets Recall combine several
	// chunks and lets the budget guarantee hold for a single chunk too.
	maxMemoryChunkTokens = 400

	// memoryRecallHeaderReserveTokens is held back from the chunk budget
	// so the formatted output (section headers, separators) also fits.
	memoryRecallHeaderReserveTokens = 32
)

// memoryRecallBudgetTokens returns the configured recall budget: the
// PICOCLAW_MEMORY_RECALL_BUDGET_TOKENS env var when it holds a positive
// integer, otherwise the default.
func memoryRecallBudgetTokens() int {
	if raw := strings.TrimSpace(os.Getenv(config.EnvMemoryRecallBudget)); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 {
			return n
		}
	}
	return defaultMemoryRecallBudgetTokens
}

// estimateMemoryTextTokens estimates tokens for a plain text string using
// the repo's shared estimator (2.5 chars/token heuristic), so recall budgets
// are measured the same way as the rest of the context budgeting.
func estimateMemoryTextTokens(s string) int {
	return tokenizer.EstimateMessageTokens(providers.Message{Content: s})
}

// memoryRecallQuery picks the query used for memory recall for a prompt
// request: the current user message when available, otherwise the most
// recent user message in the session history. The static system prompt is
// otherwise built (and cached) without knowledge of the current message,
// so history is the only fallback source. Returns "" when neither exists,
// in which case callers must fall back to full memory injection.
func memoryRecallQuery(req PromptBuildRequest) string {
	if q := strings.TrimSpace(req.CurrentMessage); q != "" {
		return q
	}
	for i := len(req.History) - 1; i >= 0; i-- {
		if req.History[i].Role == "user" {
			if q := strings.TrimSpace(req.History[i].Content); q != "" {
				return q
			}
		}
	}
	return ""
}

// memoryDocument is one memory source file fed into the recall index.
type memoryDocument struct {
	Source string // memorySourceLongTerm or memorySourceDaily
	Label  string // human-readable label for logging ("MEMORY.md", "2026-12-05")
	Text   string
}

const (
	memorySourceLongTerm = "long-term"
	memorySourceDaily    = "daily"
)

// memoryChunk is one recall unit: a heading plus a group of paragraphs
// (or a slice of an oversized paragraph) from a memory document.
type memoryChunk struct {
	Source  string
	Label   string
	Heading string
	Text    string
	Index   int // position in the original document order, across all documents
	Tokens  int // estimated prompt tokens of Text

	termFreq map[string]int
	length   int // tokenized length (after stopword removal)
}

// chunkMemoryDocument splits a memory document into recall chunks by
// markdown headings, then groups paragraphs within each section up to
// maxMemoryChunkTokens. The section heading is repeated at the top of
// every chunk of that section so chunks stay self-describing (and the
// heading words participate in ranking). startIndex seeds the global
// document-order index.
func chunkMemoryDocument(doc memoryDocument, startIndex int) []memoryChunk {
	type section struct {
		heading string
		body    strings.Builder
	}
	var sections []*section
	cur := &section{}
	sections = append(sections, cur)
	for _, line := range strings.Split(doc.Text, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "#") {
			cur = &section{heading: strings.TrimSpace(line)}
			sections = append(sections, cur)
			continue
		}
		cur.body.WriteString(line)
		cur.body.WriteString("\n")
	}

	var chunks []memoryChunk
	index := startIndex
	for _, sec := range sections {
		for _, text := range groupSectionParagraphs(sec.body.String(), sec.heading) {
			chunks = append(chunks, memoryChunk{
				Source:  doc.Source,
				Label:   doc.Label,
				Heading: sec.heading,
				Text:    text,
				Index:   index,
				Tokens:  estimateMemoryTextTokens(text),
			})
			index++
		}
	}
	return chunks
}

// groupSectionParagraphs groups the paragraphs of one section into chunk
// texts of at most ~maxMemoryChunkTokens, prefixing the section heading.
func groupSectionParagraphs(body, heading string) []string {
	var paras []string
	for _, p := range strings.Split(body, "\n\n") {
		if p = strings.TrimSpace(p); p != "" {
			paras = append(paras, p)
		}
	}
	if len(paras) == 0 {
		return nil
	}

	withHeading := func(text string) string {
		if heading == "" {
			return text
		}
		return heading + "\n\n" + text
	}

	var out []string
	var cur []string
	flush := func() {
		if len(cur) == 0 {
			return
		}
		out = append(out, withHeading(strings.Join(cur, "\n\n")))
		cur = nil
	}
	for _, p := range paras {
		if estimateMemoryTextTokens(withHeading(p)) > maxMemoryChunkTokens {
			flush()
			for _, piece := range splitOversizedText(p, maxMemoryChunkTokens) {
				out = append(out, withHeading(piece))
			}
			continue
		}
		trial := append(append([]string(nil), cur...), p)
		if len(cur) > 0 && estimateMemoryTextTokens(withHeading(strings.Join(trial, "\n\n"))) > maxMemoryChunkTokens {
			flush()
		}
		cur = append(cur, p)
	}
	flush()
	return out
}

// splitOversizedText splits a single oversized block into pieces of at
// most ~maxTokens, preferring sentence boundaries and falling back to
// hard rune splits for pathological unbroken text.
func splitOversizedText(text string, maxTokens int) []string {
	if estimateMemoryTextTokens(text) <= maxTokens {
		return []string{text}
	}
	var pieces []string
	var cur strings.Builder
	flush := func() {
		if s := strings.TrimSpace(cur.String()); s != "" {
			pieces = append(pieces, s)
		}
		cur.Reset()
	}
	for _, sent := range splitMemorySentences(text) {
		if estimateMemoryTextTokens(sent) > maxTokens {
			flush()
			runes := []rune(sent)
			step := maxTokens * 5 / 2 // inverse of the chars*2/5 token heuristic
			if step < 1 {
				step = 1
			}
			for i := 0; i < len(runes); i += step {
				end := min(i+step, len(runes))
				pieces = append(pieces, string(runes[i:end]))
			}
			continue
		}
		if cur.Len() > 0 && estimateMemoryTextTokens(cur.String()+" "+sent) > maxTokens {
			flush()
		}
		if cur.Len() > 0 {
			cur.WriteString(" ")
		}
		cur.WriteString(sent)
	}
	flush()
	return pieces
}

// splitMemorySentences splits text at sentence-ending punctuation
// ('.', '!', '?') followed by whitespace, and at newlines.
func splitMemorySentences(text string) []string {
	var out []string
	start := 0
	for i := 0; i < len(text); i++ {
		c := text[i]
		if c == '\n' {
			out = append(out, text[start:i])
			start = i + 1
			continue
		}
		if (c == '.' || c == '!' || c == '?') && i+1 < len(text) &&
			(text[i+1] == ' ' || text[i+1] == '\t') {
			out = append(out, text[start:i+1])
			start = i + 1
		}
	}
	out = append(out, text[start:])
	// Trim and drop empties.
	cleaned := out[:0]
	for _, s := range out {
		if s = strings.TrimSpace(s); s != "" {
			cleaned = append(cleaned, s)
		}
	}
	return cleaned
}

// memoryStopwords are function words removed before BM25 ranking, in
// English and Indonesian (the two languages memory files are written in).
var memoryStopwords = map[string]bool{
	// English
	"the": true, "a": true, "an": true, "and": true, "or": true, "of": true,
	"to": true, "in": true, "on": true, "at": true, "by": true, "for": true,
	"with": true, "as": true, "is": true, "are": true, "was": true,
	"were": true, "be": true, "been": true, "it": true, "its": true,
	"this": true, "that": true, "these": true, "those": true, "from": true,
	"i": true, "you": true, "he": true, "she": true, "we": true, "they": true,
	"me": true, "my": true, "your": true, "his": true, "her": true,
	"our": true, "their": true, "do": true, "does": true, "did": true,
	"have": true, "has": true, "had": true, "not": true, "no": true,
	"if": true, "then": true, "than": true, "so": true, "but": true,
	"what": true, "when": true, "where": true, "who": true, "how": true,
	"can": true, "could": true, "will": true, "would": true, "should": true,
	"all": true, "any": true, "about": true, "into": true, "over": true,
	"after": true, "before": true, "just": true, "too": true, "very": true,
	"now": true,
	// Indonesian
	"yang": true, "dan": true, "di": true, "ke": true, "dari": true,
	"untuk": true, "dengan": true, "adalah": true, "ini": true, "itu": true,
	"tidak": true, "saya": true, "aku": true, "kamu": true, "dia": true,
	"mereka": true, "kami": true, "kita": true, "pada": true, "dalam": true,
	"akan": true, "sudah": true, "belum": true, "juga": true, "atau": true,
	"karena": true, "saat": true, "ketika": true, "ada": true, "oleh": true,
	"sebagai": true, "dapat": true, "bisa": true, "lebih": true,
	"sangat": true, "hanya": true, "saja": true, "nya": true, "ya": true,
	"pun": true, "per": true, "antara": true, "tentang": true,
	"setelah": true, "sebelum": true, "lagi": true, "mau": true,
	"ingin": true, "harus": true, "kok": true, "sih": true, "dong": true,
	"deh": true, "lah": true, "apa": true, "siapa": true, "kapan": true,
	"dimana": true, "bagaimana": true, "kenapa": true, "berapa": true,
}

// tokenizeMemoryText lowercases text and extracts word tokens (letter /
// digit runs of at least 2 runes), dropping stopwords.
func tokenizeMemoryText(text string) []string {
	var tokens []string
	var cur []rune
	flush := func() {
		if len(cur) >= 2 {
			if w := string(cur); !memoryStopwords[w] {
				tokens = append(tokens, w)
			}
		}
		cur = cur[:0]
	}
	for _, r := range strings.ToLower(text) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			cur = append(cur, r)
		} else {
			flush()
		}
	}
	flush()
	return tokens
}

// memoryIndex is an in-memory BM25 index over memory chunks.
type memoryIndex struct {
	chunks      []memoryChunk
	docFreq     map[string]int
	avgLen      float64
	totalTokens int // sum of chunk Tokens (estimated prompt tokens)
}

func buildMemoryIndex(docs []memoryDocument) *memoryIndex {
	ix := &memoryIndex{docFreq: make(map[string]int)}
	index := 0
	for _, doc := range docs {
		chunks := chunkMemoryDocument(doc, index)
		ix.chunks = append(ix.chunks, chunks...)
		index += len(chunks)
	}
	totalLen := 0
	for i := range ix.chunks {
		ch := &ix.chunks[i]
		toks := tokenizeMemoryText(ch.Text)
		ch.length = len(toks)
		totalLen += ch.length
		ch.termFreq = make(map[string]int, len(toks))
		for _, t := range toks {
			ch.termFreq[t]++
		}
		for term := range ch.termFreq {
			ix.docFreq[term]++
		}
		ix.totalTokens += ch.Tokens
	}
	if len(ix.chunks) > 0 {
		ix.avgLen = float64(totalLen) / float64(len(ix.chunks))
	}
	return ix
}

// score returns the Okapi BM25 score of one chunk for the query terms.
func (ix *memoryIndex) score(queryTerms []string, ch *memoryChunk) float64 {
	const k1 = 1.5
	const b = 0.75
	if ix.avgLen == 0 {
		return 0
	}
	n := float64(len(ix.chunks))
	var score float64
	seen := make(map[string]bool, len(queryTerms))
	for _, term := range queryTerms {
		if seen[term] {
			continue
		}
		seen[term] = true
		tf := ch.termFreq[term]
		if tf == 0 {
			continue
		}
		df := float64(ix.docFreq[term])
		idf := math.Log(1 + (n-df+0.5)/(df+0.5))
		denom := float64(tf) + k1*(1-b+b*float64(ch.length)/ix.avgLen)
		score += idf * (float64(tf) * (k1 + 1)) / denom
	}
	return score
}

type scoredMemoryChunk struct {
	chunk memoryChunk
	score float64
}

// recallScored ranks chunks against the query and greedily selects the
// highest-scoring chunks that fit the token budget, then returns them in
// original document order (with scores kept for auditing/trimming).
func (ix *memoryIndex) recallScored(query string, budgetTokens int) []scoredMemoryChunk {
	terms := tokenizeMemoryText(query)
	if len(terms) == 0 || budgetTokens <= 0 {
		return nil
	}
	var scored []scoredMemoryChunk
	for _, ch := range ix.chunks {
		if s := ix.score(terms, &ch); s > 0 {
			scored = append(scored, scoredMemoryChunk{chunk: ch, score: s})
		}
	}
	sort.SliceStable(scored, func(i, j int) bool { return scored[i].score > scored[j].score })

	var picked []scoredMemoryChunk
	used := 0
	for _, sc := range scored {
		if used+sc.chunk.Tokens > budgetTokens {
			continue
		}
		picked = append(picked, sc)
		used += sc.chunk.Tokens
	}
	sort.SliceStable(picked, func(i, j int) bool { return picked[i].chunk.Index < picked[j].chunk.Index })
	return picked
}

// Recall returns the chunks relevant to query within budgetTokens,
// in original document order.
func (ix *memoryIndex) Recall(query string, budgetTokens int) []memoryChunk {
	picked := ix.recallScored(query, budgetTokens)
	chunks := make([]memoryChunk, 0, len(picked))
	for _, p := range picked {
		chunks = append(chunks, p.chunk)
	}
	return chunks
}

// formatRecalledMemoryContext renders picked chunks with the same section
// headers as GetMemoryContext, marked as recalled subsets.
func formatRecalledMemoryContext(picked []scoredMemoryChunk) string {
	var longTerm, notes []string
	for _, p := range picked {
		if p.chunk.Source == memorySourceLongTerm {
			longTerm = append(longTerm, p.chunk.Text)
		} else {
			notes = append(notes, p.chunk.Text)
		}
	}
	var sb strings.Builder
	if len(longTerm) > 0 {
		sb.WriteString("## Long-term Memory (recalled for this message)\n\n")
		sb.WriteString(strings.Join(longTerm, "\n\n"))
	}
	if len(notes) > 0 {
		if sb.Len() > 0 {
			sb.WriteString("\n\n---\n\n")
		}
		sb.WriteString("## Recent Daily Notes (recalled for this message)\n\n")
		sb.WriteString(strings.Join(notes, "\n\n"))
	}
	return sb.String()
}

// dailyNoteDocuments returns the daily notes of the last `days` days as
// separate documents (newest first), skipping missing/empty files.
func (ms *MemoryStore) dailyNoteDocuments(days int) []memoryDocument {
	var docs []memoryDocument
	for i := range days {
		date := time.Now().AddDate(0, 0, -i)
		dateStr := date.Format("20060102") // YYYYMMDD
		monthDir := dateStr[:6]            // YYYYMM
		filePath := filepath.Join(ms.memoryDir, monthDir, dateStr+".md")
		if data, err := os.ReadFile(filePath); err == nil && strings.TrimSpace(string(data)) != "" {
			docs = append(docs, memoryDocument{
				Source: memorySourceDaily,
				Label:  date.Format("2006-01-02"),
				Text:   string(data),
			})
		}
	}
	return docs
}

// MemoryRecallApplicable reports whether the full memory context exceeds
// the given token budget, i.e. whether query-recall would trim anything.
func (ms *MemoryStore) MemoryRecallApplicable(budgetTokens int) bool {
	if budgetTokens <= 0 {
		return false
	}
	full := ms.GetMemoryContext()
	return full != "" && estimateMemoryTextTokens(full) > budgetTokens
}

// GetMemoryContextForQuery returns the memory context for one turn. When
// the full context fits budgetTokens, or no chunk matches the query, the
// full GetMemoryContext output is returned unchanged with ok=false. When
// the store exceeds the budget and at least one chunk matches, only the
// recalled chunks are returned (formatted like GetMemoryContext) with
// ok=true, and the estimated injected tokens stay within budgetTokens.
func (ms *MemoryStore) GetMemoryContextForQuery(query string, budgetTokens int) (context string, recalled bool) {
	full := ms.GetMemoryContext()
	if full == "" || strings.TrimSpace(query) == "" || budgetTokens <= 0 {
		return full, false
	}
	fullTokens := estimateMemoryTextTokens(full)
	if fullTokens <= budgetTokens {
		return full, false
	}

	var docs []memoryDocument
	if lt := ms.ReadLongTerm(); strings.TrimSpace(lt) != "" {
		docs = append(docs, memoryDocument{Source: memorySourceLongTerm, Label: "MEMORY.md", Text: lt})
	}
	docs = append(docs, ms.dailyNoteDocuments(3)...)
	ix := buildMemoryIndex(docs)

	chunkBudget := budgetTokens - memoryRecallHeaderReserveTokens
	if chunkBudget < 1 {
		chunkBudget = budgetTokens
	}
	picked := ix.recallScored(query, chunkBudget)
	if len(picked) == 0 {
		// Nothing matched: sending no memory at all would be worse than
		// paying for the full context, so fall back to full injection.
		return full, false
	}
	out := formatRecalledMemoryContext(picked)
	// Guarantee the formatted output (headers included) fits the budget:
	// drop the weakest remaining chunks until it does.
	for estimateMemoryTextTokens(out) > budgetTokens && len(picked) > 1 {
		weakest := 0
		for i := range picked {
			if picked[i].score < picked[weakest].score {
				weakest = i
			}
		}
		picked = append(picked[:weakest], picked[weakest+1:]...)
		out = formatRecalledMemoryContext(picked)
	}

	headings := make([]string, 0, len(picked))
	for _, p := range picked {
		headings = append(headings, p.chunk.Label+":"+p.chunk.Heading)
	}
	logger.DebugCF("agent", "Memory recall applied", map[string]any{
		"query":           utils.Truncate(query, 120),
		"budget_tokens":   budgetTokens,
		"full_tokens":     fullTokens,
		"injected_tokens": estimateMemoryTextTokens(out),
		"chunks_total":    len(ix.chunks),
		"chunks_selected": len(picked),
		"selected":        strings.Join(headings, " | "),
	})
	return out, true
}
