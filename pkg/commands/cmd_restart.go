package commands

import "context"

// restartCommand restarts the gateway process in place (Hermes-style
// /restart): the process re-executes its own binary with the same
// arguments, picking up a rebuilt binary and a fresh config without
// dropping back to a shell. Only meaningful while running as the
// gateway; the agent-side callback refuses in one-shot CLI mode.
func restartCommand() Definition {
	return Definition{
		Name:        "restart",
		Description: "Restart the gateway process in place",
		Usage:       "/restart",
		Handler: func(ctx context.Context, req Request, rt *Runtime) error {
			if rt == nil || rt.RestartGateway == nil {
				return req.Reply(unavailableMsg)
			}
			msg, err := rt.RestartGateway(ctx, req.Channel, req.ChatID)
			if err != nil {
				return req.Reply(err.Error())
			}
			return req.Reply(msg)
		},
	}
}
