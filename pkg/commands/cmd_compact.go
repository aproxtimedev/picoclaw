package commands

import "context"

// compactCommand forces an immediate summarization of the current
// session's history (Hermes/Claude-style /compact) instead of waiting
// for the automatic summarization thresholds to trigger.
func compactCommand() Definition {
	return Definition{
		Name:        "compact",
		Aliases:     []string{"compress"},
		Description: "Summarize session history now",
		Usage:       "/compact",
		Handler: func(ctx context.Context, req Request, rt *Runtime) error {
			if rt == nil || rt.CompactSession == nil {
				return req.Reply(unavailableMsg)
			}
			msg, err := rt.CompactSession(ctx)
			if err != nil {
				return req.Reply(err.Error())
			}
			return req.Reply(msg)
		},
	}
}
