package commands

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestRestart_Passthrough(t *testing.T) {
	rt := &Runtime{
		RestartGateway: func(ctx context.Context, channel, chatID string) (string, error) {
			if channel != "telegram" || chatID != "123" {
				t.Errorf("target = %q/%q, want telegram/123", channel, chatID)
			}
			return "Gateway direstart", nil
		},
	}
	ex := NewExecutor(NewRegistry(BuiltinDefinitions()), rt)

	var reply string
	res := ex.Execute(context.Background(), Request{
		Text:    "/restart",
		Channel: "telegram",
		ChatID:  "123",
		Reply: func(text string) error {
			reply = text
			return nil
		},
	})
	if res.Outcome != OutcomeHandled {
		t.Fatalf("outcome=%v, want=%v", res.Outcome, OutcomeHandled)
	}
	if reply != "Gateway direstart" {
		t.Fatalf("reply=%q", reply)
	}
}

func TestRestart_ErrorAndUnavailable(t *testing.T) {
	rt := &Runtime{
		RestartGateway: func(ctx context.Context, channel, chatID string) (string, error) {
			return "", errors.New("bukan gateway")
		},
	}
	ex := NewExecutor(NewRegistry(BuiltinDefinitions()), rt)

	var reply string
	ex.Execute(context.Background(), Request{
		Text: "/restart",
		Reply: func(text string) error {
			reply = text
			return nil
		},
	})
	if !strings.Contains(reply, "bukan gateway") {
		t.Fatalf("error reply=%q", reply)
	}

	ex2 := NewExecutor(NewRegistry(BuiltinDefinitions()), &Runtime{})
	reply = ""
	ex2.Execute(context.Background(), Request{
		Text: "/restart",
		Reply: func(text string) error {
			reply = text
			return nil
		},
	})
	if reply != unavailableMsg {
		t.Fatalf("unavailable reply=%q, want %q", reply, unavailableMsg)
	}
}
