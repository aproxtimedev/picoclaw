package commands

import (
	"context"
	"strings"
)

// thinkCommand lets the user inspect and change the agent's thinking level
// at runtime, Hermes-style: /think shows the current level, /think <level>
// overrides it for subsequent turns, and /think reset clears the override
// so the model config default applies again.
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
				if rt.GetThinkingStatus != nil {
					return req.Reply(rt.GetThinkingStatus())
				}
				return req.Reply("Usage: /think [off|low|medium|high|xhigh|adaptive|reset]")
			}
			msg, err := rt.SetThinkingLevel(arg)
			if err != nil {
				return req.Reply(err.Error())
			}
			return req.Reply(msg)
		},
	}
}
