package commands

import (
	"context"
	"strings"
)

// thinkLevels lists the selectable thinking levels in picker order.
var thinkLevels = []string{"off", "low", "medium", "high", "xhigh", "adaptive"}

// thinkCommand lets the user inspect and change the agent's thinking level
// at runtime, Hermes-style: /think shows the current level and — on channels
// with button support — a tappable level picker; /think <level> overrides
// the level for subsequent turns; /think reset clears the override so the
// model config default applies again.
func thinkCommand() Definition {
	return Definition{
		Name:        "think",
		Description: "Show or set the thinking level",
		Usage:       "/think [off|low|medium|high|xhigh|adaptive|reset]",
		Handler: func(_ context.Context, req Request, rt *Runtime) error {
			if rt == nil || rt.SetThinkingLevel == nil {
				return req.Reply(unavailableMsg)
			}
			arg := strings.ToLower(nthToken(req.Text, 1))
			if arg == "" {
				return replyThinkPicker(req, rt)
			}
			msg, err := rt.SetThinkingLevel(arg)
			if err != nil {
				return req.Reply(err.Error())
			}
			return req.Reply(msg)
		},
	}
}

// replyThinkPicker renders the current thinking level plus, when the
// channel supports it, a button for each level so the user can pick by
// tapping instead of typing. Button payloads are "cmd:/think <level>",
// which the channel turns back into a regular command message on tap.
func replyThinkPicker(req Request, rt *Runtime) error {
	status := ""
	if rt.GetThinkingStatus != nil {
		status = rt.GetThinkingStatus()
	}
	if req.ReplyButtons == nil {
		if status != "" {
			return req.Reply(status)
		}
		return req.Reply("Usage: /think [off|low|medium|high|xhigh|adaptive|reset]")
	}
	current := ""
	if rt.GetThinkingLevel != nil {
		current = rt.GetThinkingLevel()
	}
	label := func(level string) string {
		if level == current {
			return level + " ✓"
		}
		return level
	}
	rows := [][]Button{
		{
			{Label: label("off"), Data: "cmd:/think off"},
			{Label: label("low"), Data: "cmd:/think low"},
			{Label: label("medium"), Data: "cmd:/think medium"},
		},
		{
			{Label: label("high"), Data: "cmd:/think high"},
			{Label: label("xhigh"), Data: "cmd:/think xhigh"},
			{Label: label("adaptive"), Data: "cmd:/think adaptive"},
		},
		{
			{Label: "Reset ke default model", Data: "cmd:/think reset"},
		},
	}
	text := "Pilih level thinking:"
	if status != "" {
		text = status + "\n\n" + text
	}
	return req.ReplyButtons(text, rows)
}
