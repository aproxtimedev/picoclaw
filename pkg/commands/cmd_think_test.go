package commands

import (
	"context"
	"strings"
	"testing"
)

func TestThinkPicker_Buttons(t *testing.T) {
	rt := &Runtime{
		SetThinkingLevel:  func(value string) (string, error) { return "ok", nil },
		GetThinkingStatus: func() string { return "Thinking level: high" },
		GetThinkingLevel:  func() string { return "high" },
	}
	ex := NewExecutor(NewRegistry(BuiltinDefinitions()), rt)

	var reply string
	var rows [][]Button
	res := ex.Execute(context.Background(), Request{
		Text: "/think",
		Reply: func(text string) error {
			reply = text
			return nil
		},
		ReplyButtons: func(text string, r [][]Button) error {
			reply = text
			rows = r
			return nil
		},
	})
	if res.Outcome != OutcomeHandled {
		t.Fatalf("outcome=%v, want=%v", res.Outcome, OutcomeHandled)
	}
	if !strings.Contains(reply, "Thinking level: high") || !strings.Contains(reply, "Pilih level thinking:") {
		t.Fatalf("reply=%q, want status + picker prompt", reply)
	}
	if len(rows) != 3 {
		t.Fatalf("rows=%d, want 3", len(rows))
	}
	// The current level is marked, and payloads are re-dispatchable commands.
	foundHigh := false
	for _, row := range rows {
		for _, b := range row {
			if b.Data == "cmd:/think high" && b.Label == "high ✓" {
				foundHigh = true
			}
			if !strings.HasPrefix(b.Data, "cmd:/think ") {
				t.Fatalf("button data=%q, want cmd:/think prefix", b.Data)
			}
		}
	}
	if !foundHigh {
		t.Fatal("current level button (high ✓) not found")
	}
}

func TestThinkPicker_TextFallback(t *testing.T) {
	rt := &Runtime{
		SetThinkingLevel:  func(value string) (string, error) { return "ok", nil },
		GetThinkingStatus: func() string { return "Thinking level: low" },
	}
	ex := NewExecutor(NewRegistry(BuiltinDefinitions()), rt)

	var reply string
	res := ex.Execute(context.Background(), Request{
		Text: "/think",
		Reply: func(text string) error {
			reply = text
			return nil
		},
	})
	if res.Outcome != OutcomeHandled {
		t.Fatalf("outcome=%v, want=%v", res.Outcome, OutcomeHandled)
	}
	if reply != "Thinking level: low" {
		t.Fatalf("reply=%q, want plain status without buttons", reply)
	}
}

func TestThinkSet(t *testing.T) {
	var got string
	rt := &Runtime{
		SetThinkingLevel: func(value string) (string, error) {
			got = value
			return "Thinking level diganti ke high", nil
		},
	}
	ex := NewExecutor(NewRegistry(BuiltinDefinitions()), rt)

	var reply string
	res := ex.Execute(context.Background(), Request{
		Text: "/think HIGH",
		Reply: func(text string) error {
			reply = text
			return nil
		},
	})
	if res.Outcome != OutcomeHandled {
		t.Fatalf("outcome=%v, want=%v", res.Outcome, OutcomeHandled)
	}
	if got != "high" {
		t.Fatalf("SetThinkingLevel got %q, want lowercased high", got)
	}
	if reply != "Thinking level diganti ke high" {
		t.Fatalf("reply=%q", reply)
	}
}
