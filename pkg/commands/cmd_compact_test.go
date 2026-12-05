package commands

import (
	"context"
	"errors"
	"testing"
)

func TestCompact_ReportPassthrough(t *testing.T) {
	rt := &Runtime{
		CompactSession: func(ctx context.Context) (string, error) {
			return "Riwayat diringkas: 20 → 5 pesan", nil
		},
	}
	ex := NewExecutor(NewRegistry(BuiltinDefinitions()), rt)

	for _, text := range []string{"/compact", "/compress"} {
		var reply string
		res := ex.Execute(context.Background(), Request{
			Text: text,
			Reply: func(text string) error {
				reply = text
				return nil
			},
		})
		if res.Outcome != OutcomeHandled {
			t.Fatalf("%s: outcome=%v, want=%v", text, res.Outcome, OutcomeHandled)
		}
		if reply != "Riwayat diringkas: 20 → 5 pesan" {
			t.Fatalf("%s: reply=%q", text, reply)
		}
	}
}

func TestCompact_ErrorAndUnavailable(t *testing.T) {
	rt := &Runtime{
		CompactSession: func(ctx context.Context) (string, error) {
			return "", errors.New("boom")
		},
	}
	ex := NewExecutor(NewRegistry(BuiltinDefinitions()), rt)

	var reply string
	res := ex.Execute(context.Background(), Request{
		Text: "/compact",
		Reply: func(text string) error {
			reply = text
			return nil
		},
	})
	if res.Outcome != OutcomeHandled || reply != "boom" {
		t.Fatalf("outcome=%v reply=%q, want handled + error text", res.Outcome, reply)
	}

	ex2 := NewExecutor(NewRegistry(BuiltinDefinitions()), &Runtime{})
	reply = ""
	res = ex2.Execute(context.Background(), Request{
		Text: "/compact",
		Reply: func(text string) error {
			reply = text
			return nil
		},
	})
	if res.Outcome != OutcomeHandled || reply != unavailableMsg {
		t.Fatalf("outcome=%v reply=%q, want handled + unavailable", res.Outcome, reply)
	}
}
