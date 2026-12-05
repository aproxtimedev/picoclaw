package telegram

import (
	"strings"
	"testing"

	"github.com/sipeed/picoclaw/pkg/bus"
)

func TestInlineKeyboardFromButtons(t *testing.T) {
	markup := inlineKeyboardFromButtons([][]bus.OutboundButton{
		{{Label: "Low", Data: "cmd:/think low"}, {Label: "High", Data: "cmd:/think high"}},
		{{Label: "Reset", Data: "cmd:/think reset"}},
	})
	if markup == nil {
		t.Fatal("markup is nil")
	}
	if len(markup.InlineKeyboard) != 2 {
		t.Fatalf("rows=%d, want 2", len(markup.InlineKeyboard))
	}
	if markup.InlineKeyboard[0][1].Text != "High" || markup.InlineKeyboard[0][1].CallbackData != "cmd:/think high" {
		t.Fatalf("unexpected button: %+v", markup.InlineKeyboard[0][1])
	}
}

func TestInlineKeyboardFromButtons_SkipsInvalid(t *testing.T) {
	longData := "cmd:/switch model to " + strings.Repeat("x", 64)
	markup := inlineKeyboardFromButtons([][]bus.OutboundButton{
		{{Label: "", Data: "cmd:/think low"}, {Label: "NoData", Data: ""}, {Label: "TooLong", Data: longData}},
		{{Label: "OK", Data: "cmd:/think low"}},
	})
	if markup == nil {
		t.Fatal("markup is nil")
	}
	if len(markup.InlineKeyboard) != 1 || markup.InlineKeyboard[0][0].Text != "OK" {
		t.Fatalf("unexpected keyboard: %+v", markup.InlineKeyboard)
	}
	if inlineKeyboardFromButtons(nil) != nil {
		t.Fatal("nil input should yield nil markup")
	}
	if inlineKeyboardFromButtons([][]bus.OutboundButton{{{Label: "", Data: ""}}}) != nil {
		t.Fatal("all-invalid input should yield nil markup")
	}
}

func TestLastChunkButtons(t *testing.T) {
	buttons := [][]bus.OutboundButton{{{Label: "Low", Data: "cmd:/think low"}}}
	if got := lastChunkButtons(buttons, nil); len(got) != 1 {
		t.Fatalf("drained queue: got %v, want buttons", got)
	}
	if got := lastChunkButtons(buttons, []string{"remaining"}); got != nil {
		t.Fatalf("pending queue: got %v, want nil", got)
	}
}
