// PicoClaw - Ultra-lightweight personal AI agent
// License: MIT
//
// Copyright (c) 2026 PicoClaw contributors

package agent

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestTokenizeMemoryText(t *testing.T) {
	got := tokenizeMemoryText("Baterai Z Flip saya sudah diganti, dan the battery is NEW!")
	want := map[string]bool{"baterai": true, "flip": true, "diganti": true, "battery": true, "new": true}
	if len(got) != len(want) {
		t.Fatalf("tokens = %v, want keys of %v", got, want)
	}
	for _, tok := range got {
		if !want[tok] {
			t.Fatalf("unexpected token %q in %v", tok, got)
		}
	}
	// Stopwords from both languages and 1-rune tokens are dropped.
	if toks := tokenizeMemoryText("yang dan the a i di ke"); len(toks) != 0 {
		t.Fatalf("stopword-only text produced tokens: %v", toks)
	}
}

func TestChunkMemoryDocument(t *testing.T) {
	doc := memoryDocument{
		Source: memorySourceLongTerm,
		Label:  "MEMORY.md",
		Text: "# Catatan\n\n" +
			"## Smartfren\n\nPaket unlimited 5G harga 70 ribu per bulan.\n\nKuota FUP besar sekali.\n\n" +
			"## Baterai\n\nBaterai Z Flip pernah bengkak.\n",
	}
	chunks := chunkMemoryDocument(doc, 0)
	if len(chunks) < 2 {
		t.Fatalf("expected at least 2 chunks, got %d: %+v", len(chunks), chunks)
	}
	// Indexes are sequential in document order.
	for i, ch := range chunks {
		if ch.Index != i {
			t.Fatalf("chunk %d has Index %d", i, ch.Index)
		}
		if ch.Tokens > maxMemoryChunkTokens {
			t.Fatalf("chunk %d exceeds chunk cap: %d tokens", i, ch.Tokens)
		}
	}
	// The Smartfren section heading travels with its chunk.
	found := false
	for _, ch := range chunks {
		if strings.Contains(ch.Text, "Smartfren") && strings.Contains(ch.Text, "unlimited") {
			found = true
			if !strings.HasPrefix(ch.Text, "## Smartfren") {
				t.Fatalf("smartfren chunk missing heading prefix: %q", ch.Text)
			}
		}
	}
	if !found {
		t.Fatalf("no chunk contains the Smartfren paragraph: %+v", chunks)
	}
}

func TestChunkMemoryDocumentOversizedParagraph(t *testing.T) {
	long := strings.Repeat("Kalimat panjang tentang baterai dan layar dan engsel. ", 120)
	doc := memoryDocument{Source: memorySourceLongTerm, Label: "MEMORY.md", Text: "## Besar\n\n" + long}
	chunks := chunkMemoryDocument(doc, 0)
	if len(chunks) < 2 {
		t.Fatalf("oversized paragraph was not split: %d chunks", len(chunks))
	}
	for i, ch := range chunks {
		if ch.Tokens > maxMemoryChunkTokens+20 { // small tolerance for heading + estimator overhead
			t.Fatalf("chunk %d too big: %d tokens", i, ch.Tokens)
		}
	}
}

const recallTestMemory = `# Memory

## Smartfren
Paket Smartfren unlimited 5G harganya 70 ribu untuk 28 hari. FUP-nya 50 TB.
Login mySF pakai OTP, token tersimpan di Termux.

## Baterai Z Flip
Baterai atas Z Flip 4 bengkak setelah jatuh. Estimasi ganti baterai atas
Rp600-700 ribu di service center resmi, atau Rp850 ribu di Raja Repair.

## Komik Reader
Aplikasi komik-reader crash di reader sudah diperbaiki dan dipush sebagai
rilis v1.0.15, tapi belum diverifikasi di HP.

## Resep
Rendang dimasak delapan jam dengan santan kental. Soto ayam pakai kunyit
dan serai, disajikan dengan sambal rawit.

## Jadwal
Pengingat Kamis jam 09:00 lewat WhatsApp. Rapat mingguan setiap Senin pagi.
`

func TestMemoryRecallRanking(t *testing.T) {
	ix := buildMemoryIndex([]memoryDocument{
		{Source: memorySourceLongTerm, Label: "MEMORY.md", Text: recallTestMemory},
	})

	batt := ix.Recall("baterai Z Flip 4 kemarin estimasinya berapa?", 1500)
	if len(batt) == 0 {
		t.Fatal("battery query recalled nothing")
	}
	// Picks come back in document order, not score order; require the
	// battery chunk to be among them and the recipe chunk to be absent.
	foundBatt := false
	for _, ch := range batt {
		if strings.Contains(ch.Text, "bengkak") {
			foundBatt = true
		}
		if strings.Contains(ch.Text, "Rendang") {
			t.Fatalf("battery query recalled the recipe chunk: %q", ch.Text)
		}
	}
	if !foundBatt {
		t.Fatalf("battery query did not recall the battery chunk: %+v", batt)
	}

	sf := ix.Recall("paket smartfren unlimited harganya berapa", 1500)
	foundSF := false
	for _, ch := range sf {
		if strings.Contains(ch.Text, "unlimited 5G") {
			foundSF = true
		}
		if strings.Contains(ch.Text, "bengkak") {
			t.Fatalf("smartfren query recalled the battery chunk: %q", ch.Text)
		}
	}
	if !foundSF {
		t.Fatalf("smartfren query did not recall the smartfren chunk: %+v", sf)
	}

	// A query with no overlapping terms recalls nothing.
	if got := ix.Recall("blockchain quantum zebra", 1500); len(got) != 0 {
		t.Fatalf("unrelated query recalled %d chunks", len(got))
	}
}

func TestMemoryRecallBudgetAndOrder(t *testing.T) {
	var sb strings.Builder
	sb.WriteString("# Memory\n")
	for i := range 30 {
		fmt.Fprintf(&sb, "\n## Topik %02d\n\nCatatan nomor %d tentang baterai, layar, engsel, dan kamera. ", i, i)
		sb.WriteString(strings.Repeat("Detail tambahan yang cukup panjang untuk mengisi ruang. ", 6))
		sb.WriteString("\n")
	}
	ix := buildMemoryIndex([]memoryDocument{
		{Source: memorySourceLongTerm, Label: "MEMORY.md", Text: sb.String()},
	})
	if ix.totalTokens <= 800 {
		t.Fatalf("synthetic memory too small: %d tokens", ix.totalTokens)
	}
	picked := ix.Recall("baterai layar engsel kamera", 800)
	if len(picked) == 0 {
		t.Fatal("recall returned nothing")
	}
	used := 0
	lastIndex := -1
	for _, ch := range picked {
		used += ch.Tokens
		if ch.Index <= lastIndex {
			t.Fatalf("picked chunks out of document order: index %d after %d", ch.Index, lastIndex)
		}
		lastIndex = ch.Index
	}
	if used > 800 {
		t.Fatalf("recall exceeded budget: %d > 800 tokens", used)
	}
}

// writeRecallWorkspace builds a MemoryStore in a temp workspace with the
// given long-term memory and daily notes (dayOffset -> content).
func writeRecallWorkspace(t *testing.T, longTerm string, notes map[int]string) *MemoryStore {
	t.Helper()
	ws := t.TempDir()
	ms := NewMemoryStore(ws)
	if longTerm != "" {
		if err := ms.WriteLongTerm(longTerm); err != nil {
			t.Fatal(err)
		}
	}
	for offset, content := range notes {
		date := time.Now().AddDate(0, 0, -offset)
		dateStr := date.Format("20060102")
		dir := filepath.Join(ws, "memory", dateStr[:6])
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, dateStr+".md"), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return ms
}

func TestGetMemoryContextForQueryFallbacks(t *testing.T) {
	// Small memory: always full injection, recall never engages.
	ms := writeRecallWorkspace(t, recallTestMemory, nil)
	full := ms.GetMemoryContext()
	got, recalled := ms.GetMemoryContextForQuery("baterai z flip", 1500)
	if recalled || got != full {
		t.Fatalf("small memory: recalled=%v, output differs from full context", recalled)
	}

	// Empty query: full injection.
	got, recalled = ms.GetMemoryContextForQuery("", 10)
	if recalled || got != full {
		t.Fatalf("empty query: recalled=%v, output differs", recalled)
	}

	// Empty store: empty output.
	empty := writeRecallWorkspace(t, "", nil)
	if got, recalled := empty.GetMemoryContextForQuery("baterai", 1500); got != "" || recalled {
		t.Fatalf("empty store: got %q recalled=%v", got, recalled)
	}
}

func TestGetMemoryContextForQueryBigMemory(t *testing.T) {
	var sb strings.Builder
	sb.WriteString("# Memory\n\n")
	sb.WriteString("## Baterai Z Flip\n\nBaterai atas Z Flip 4 bengkak. Estimasi ganti Rp600-700 ribu di service center resmi Gubeng.\n")
	for i := range 40 {
		fmt.Fprintf(&sb, "\n## Catatan Lain %02d\n\n", i)
		sb.WriteString(strings.Repeat("Isi catatan umum tentang jadwal, belanja, kebun, dan cuaca yang tidak terkait baterai. ", 8))
		sb.WriteString("\n")
	}
	ms := writeRecallWorkspace(t, sb.String(), map[int]string{
		0: "# Hari ini\n\nBelanja kopi dan gula di pasar.\n",
	})
	if !ms.MemoryRecallApplicable(1500) {
		t.Fatal("synthetic memory should exceed the 1500-token budget")
	}
	got, recalled := ms.GetMemoryContextForQuery("estimasi ganti baterai z flip berapa", 1500)
	if !recalled {
		t.Fatal("expected recall to engage for oversized memory")
	}
	if !strings.Contains(got, "bengkak") {
		t.Fatalf("recalled context missing the battery chunk:\n%s", got)
	}
	if toks := estimateMemoryTextTokens(got); toks > 1500 {
		t.Fatalf("recalled context exceeds budget: %d > 1500 tokens", toks)
	}
	// Unrelated query on a big store falls back to full injection.
	_, recalled = ms.GetMemoryContextForQuery("blockchain quantum zebra", 1500)
	if recalled {
		t.Fatal("unrelated query should fall back to full injection")
	}
}

func TestMemoryRecallBudgetEnvOverride(t *testing.T) {
	t.Setenv("PICOCLAW_MEMORY_RECALL_BUDGET_TOKENS", "2500")
	if got := memoryRecallBudgetTokens(); got != 2500 {
		t.Fatalf("env override ignored: got %d", got)
	}
	t.Setenv("PICOCLAW_MEMORY_RECALL_BUDGET_TOKENS", "bogus")
	if got := memoryRecallBudgetTokens(); got != defaultMemoryRecallBudgetTokens {
		t.Fatalf("invalid env should fall back to default: got %d", got)
	}
}

// fatSyntheticMemory builds ~40 KB of long-term memory plus daily notes
// across mixed Indonesian/English topics, for the benchmark below.
func fatSyntheticMemory() (string, map[int]string) {
	topics := []struct {
		heading string
		body    string
	}{
		{"Smartfren", "Paket Smartfren unlimited 5G harganya 70 ribu untuk 28 hari dengan FUP 50 TB. Login mySF memakai OTP dan token tersimpan aman di Termux. Sinyal Smartfren di Surabaya cukup stabil untuk hotspot harian."},
		{"Baterai Z Flip", "Baterai atas Samsung Galaxy Z Flip 4 bengkak setelah jatuh dari ketinggian lima sentimeter. Estimasi ganti baterai atas Rp600-700 ribu di service center resmi, sedangkan ganti kedua baterai sekitar Rp1-1,1 juta. Layar dalam ada garis, diduga kabel fleksibel."},
		{"Komik Reader", "Aplikasi komik-reader mengalami crash saat membuka reader. Perbaikan sudah dipush sebagai rilis v1.0.15 tetapi belum diverifikasi di HP. Workflow emulator-smoke belum diunggah ke main sehingga belum ada cek crash otomatis."},
		{"Jadwal", "Pengingat dikirim lewat WhatsApp setiap Kamis jam 09:00. Check-in hotel Mega Anggrek tanggal 16 Desember dan check-out 18 Desember. Rapat mingguan jatuh pada Senin pagi jam sembilan."},
		{"Resep Masakan", "Rendang dimasak delapan jam dengan santan kental dan api kecil. Soto ayam memakai kunyit, serai, dan daun jeruk. Sambal rawit dibuat dari cabai segar, bawang putih, dan sedikit gula merah."},
		{"Garden Series", "The garden photo series uses a teal halter top with a golden retriever in the background. Captions were delivered as a package in markdown format. Poses include a close-up selfie and an over-shoulder look-back."},
		{"Server Fleet", "The muse2api fleet on four boxes was shut down on December 4. The Cloudflare tunnel and DNS records were kept so the fleet can be revived. Only one running box can hold a ready page at a time."},
		{"Travel Notes", "Flights to Surabaya are cheapest on weekday mornings. The hotel near Gubeng station is recommended for service center visits. Always keep the boarding pass screenshot offline."},
	}
	var sb strings.Builder
	sb.WriteString("# Long-term Memory\n")
	round := 0
	for sb.Len() < 40_000 {
		for _, tp := range topics {
			fmt.Fprintf(&sb, "\n## %s (catatan %d)\n\n%s Varian catatan nomor %d dengan detail tambahan yang berbeda dari sebelumnya.\n", tp.heading, round, tp.body, round)
		}
		round++
	}
	notes := map[int]string{
		0: "# Hari ini\n\nBeli kopi di pasar pagi. Sore nanti cek harga baterai cadangan dan kabel fleksibel di toko online.\n",
		1: "# Kemarin\n\nNyoba resep soto ayam baru, hasilnya enak. Besok lanjut edit caption seri taman.\n",
		2: "# Lusa\n\nServer box kedua sempat mati, lalu dinyalakan lagi. Catat token jangan sampai bocor ke chat.\n",
	}
	return sb.String(), notes
}

// TestMemoryRecallBenchmark measures injected memory tokens for full
// injection vs query-recall on a synthetic ~40 KB memory store and logs a
// small table (run with -v). It also asserts recall stays within budget
// and well below the full-injection cost.
func TestMemoryRecallBenchmark(t *testing.T) {
	longTerm, notes := fatSyntheticMemory()
	ms := writeRecallWorkspace(t, longTerm, notes)

	full := ms.GetMemoryContext()
	fullTokens := estimateMemoryTextTokens(full)
	t.Logf("synthetic memory: MEMORY.md=%d bytes, full context=%d chars / ~%d tokens",
		len(longTerm), len(full), fullTokens)
	if fullTokens <= defaultMemoryRecallBudgetTokens {
		t.Fatalf("synthetic memory should exceed the recall budget, got %d tokens", fullTokens)
	}

	queries := []string{
		"baterai Z Flip 4 kemarin estimasinya berapa?",
		"paket Smartfren unlimited harganya berapa?",
		"komik reader crash-nya sudah diperbaiki belum?",
	}
	t.Logf("%-50s %10s %10s %8s", "query", "full", "recall", "saving")
	for _, q := range queries {
		got, recalled := ms.GetMemoryContextForQuery(q, defaultMemoryRecallBudgetTokens)
		if !recalled {
			t.Fatalf("query %q: recall did not engage", q)
		}
		toks := estimateMemoryTextTokens(got)
		if toks > defaultMemoryRecallBudgetTokens {
			t.Fatalf("query %q: recalled context %d tokens exceeds budget %d", q, toks, defaultMemoryRecallBudgetTokens)
		}
		t.Logf("%-50s %10d %10d %7.1f%%", q, fullTokens, toks,
			100*(1-float64(toks)/float64(fullTokens)))
	}
}
