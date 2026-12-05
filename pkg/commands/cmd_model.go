package commands

import (
	"context"
	"fmt"
	"strings"
)

// modelCommand is the friendly front-end to model switching: /model with
// no argument shows the configured models — as tappable buttons on
// channels that support them, as a text list otherwise — and
// /model <name> switches directly, like /switch model to <name>.
func modelCommand() Definition {
	return Definition{
		Name:        "model",
		Description: "Show or switch the model",
		Usage:       "/model [name]",
		Handler: func(_ context.Context, req Request, rt *Runtime) error {
			if rt == nil || rt.SwitchModel == nil || rt.ListModels == nil {
				return req.Reply(unavailableMsg)
			}
			if arg := nthToken(req.Text, 1); arg != "" {
				oldModel, err := rt.SwitchModel(arg)
				if err != nil {
					return req.Reply(err.Error())
				}
				return req.Reply(fmt.Sprintf("Switched model from %s to %s", oldModel, arg))
			}
			models := rt.ListModels()
			if len(models) == 0 {
				return req.Reply("No models configured.")
			}
			current := ""
			if rt.GetModelInfo != nil {
				current, _ = rt.GetModelInfo()
			}
			if req.ReplyButtons != nil {
				rows := make([][]Button, 0, len(models))
				for _, name := range models {
					label := name
					if name == current {
						label += " ✓"
					}
					rows = append(rows, []Button{
						{Label: label, Data: "cmd:/switch model to " + name},
					})
				}
				return req.ReplyButtons("Pilih model:", rows)
			}
			var b strings.Builder
			b.WriteString("Models:\n")
			for _, name := range models {
				marker := ""
				if name == current {
					marker = " (aktif)"
				}
				fmt.Fprintf(&b, "- %s%s\n", name, marker)
			}
			b.WriteString("Ganti pakai /switch model to <name>")
			return req.Reply(b.String())
		},
	}
}
