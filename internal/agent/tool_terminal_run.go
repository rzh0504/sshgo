package agent

import (
	"context"

	"sshgo/internal/llm"
	"sshgo/internal/termctl"
)

// TerminalRunArgs is what run_in_terminal was called with.
type TerminalRunArgs struct {
	Command     string
	Description string
}

// ParseTerminalRunArgs reads a run_in_terminal call.
func ParseTerminalRunArgs(raw string) (TerminalRunArgs, error) {
	m, err := parseArguments(raw)
	if err != nil {
		return TerminalRunArgs{}, err
	}
	args := TerminalRunArgs{
		Command:     stringArg(m, "command"),
		Description: stringArg(m, "description", "explanation"),
	}
	if err := termctl.ValidateCommand(args.Command); err != nil {
		return TerminalRunArgs{}, err
	}
	return args, nil
}

func terminalRunTool() Tool {
	return Tool{
		Definition: llm.Tool{
			Type: "function",
			Function: llm.ToolFunction{
				Name: "run_in_terminal",
				Description: "Type one complete, single-line shell command into the user's visible interactive terminal and wait for it to finish. " + `
The user sees the command and its output there, and the shell keeps its state, such as the working directory and environment. Use it only when that matters or the user asked to see the command in the terminal; prefer run_shell_command otherwise. The shell must be at a prompt, and the command cannot answer an interactive prompt.`,
				Parameters: map[string]any{
					"type":                 "object",
					"additionalProperties": false,
					"required":             []string{"command", "description"},
					"properties": map[string]any{
						"command": map[string]any{
							"type":        "string",
							"description": "One complete, single-line shell command.",
						},
						"description": map[string]any{
							"type":        "string",
							"description": "A concise explanation of the command and any relevant risk.",
						},
					},
				},
			},
		},
		Prepare: func(raw string) (Prepared, error) {
			args, err := ParseTerminalRunArgs(raw)
			if err != nil {
				return Prepared{}, err
			}
			return Prepared{
				Summary:     args.Command,
				Description: args.Description,
				Command:     args.Command,
				Risk:        Classify(args.Command),
				Auto:        AutoNone,
				Run: func(ctx context.Context, env Env) (ToolResult, error) {
					if env.TerminalRun == nil {
						return ToolResult{Error: "This app cannot type in the terminal."}, nil
					}
					res, err := env.TerminalRun(ctx, args.Command)
					if err != nil && res.Error == "" {
						res.Error = err.Error()
					}
					res.Stdout, res.Stderr, res.Truncated = LimitOutput(res.Stdout, res.Stderr, MaxOutput)
					if res.Error != "" || res.ExitCode != 0 {
						res.Summary = "The command failed."
					} else {
						res.Summary = "The command finished."
					}
					return res, err
				},
				Format: FormatResult,
			}, nil
		},
	}
}
