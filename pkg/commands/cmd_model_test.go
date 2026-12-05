package commands

import (
	"context"
	"strings"
	"testing"
)

func modelTestRuntime() *Runtime {
	return &Runtime{
		SwitchModel: func(value string) (string, error) { return "old-model", nil },
		ListModels:  func() []string { return []string{"model-a", "model-b"} },
		GetModelInfo: func() (string, string) {
			return "model-b", "openai"
		},
	}
}

func TestModelPicker_Buttons(t *testing.T) {
	ex := NewExecutor(NewRegistry(BuiltinDefinitions()), modelTestRuntime())

	var reply string
	var rows [][]Button
	res := ex.Execute(context.Background(), Request{
		Text: "/model",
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
	if reply != "Pilih model:" {
		t.Fatalf("reply=%q", reply)
	}
	if len(rows) != 2 {
		t.Fatalf("rows=%d, want 2", len(rows))
	}
	if rows[0][0].Data != "cmd:/switch model to model-a" {
		t.Fatalf("row0 data=%q", rows[0][0].Data)
	}
	if rows[1][0].Label != "model-b ✓" {
		t.Fatalf("row1 label=%q, want current model marked", rows[1][0].Label)
	}
}

func TestModelPicker_TextFallback(t *testing.T) {
	ex := NewExecutor(NewRegistry(BuiltinDefinitions()), modelTestRuntime())

	var reply string
	res := ex.Execute(context.Background(), Request{
		Text: "/model",
		Reply: func(text string) error {
			reply = text
			return nil
		},
	})
	if res.Outcome != OutcomeHandled {
		t.Fatalf("outcome=%v, want=%v", res.Outcome, OutcomeHandled)
	}
	if !strings.Contains(reply, "- model-a") || !strings.Contains(reply, "- model-b (aktif)") {
		t.Fatalf("reply=%q, want text model list with active marker", reply)
	}
}

func TestModelDirectSwitch(t *testing.T) {
	ex := NewExecutor(NewRegistry(BuiltinDefinitions()), modelTestRuntime())

	var reply string
	res := ex.Execute(context.Background(), Request{
		Text: "/model model-a",
		Reply: func(text string) error {
			reply = text
			return nil
		},
	})
	if res.Outcome != OutcomeHandled {
		t.Fatalf("outcome=%v, want=%v", res.Outcome, OutcomeHandled)
	}
	if reply != "Switched model from old-model to model-a" {
		t.Fatalf("reply=%q", reply)
	}
}
