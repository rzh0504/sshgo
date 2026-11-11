package agent

import (
	"context"
	"errors"
	"strings"

	"sshgo/internal/llm"
)

// ShellArgs is what run_shell_command was called with.
type ShellArgs struct {
	Command     string
	Description string
	SafeToRun   bool
	Destructive bool
}

// ParseShellArgs reads a run_shell_command call. A model that spells a
// boolean as a string or a number still gets what it meant.
func ParseShellArgs(raw string) (ShellArgs, error) {
	m, err := parseArguments(raw)
	if err != nil {
		return ShellArgs{}, err
	}
	args := ShellArgs{
		Command:     stringArg(m, "command"),
		Description: stringArg(m, "description", "explanation"),
		SafeToRun:   boolArg(m, "safe_to_run", "safeToRun"),
		Destructive: boolArg(m, "destructive"),
	}
	if strings.TrimSpace(args.Command) == "" {
		return ShellArgs{}, errors.New("the call has no command")
	}
	return args, nil
}

// ShellTool is the shell command tool, as the model sees it.
func ShellTool(interactive bool) llm.Tool {
	description := "Run one complete, non-interactive shell command in an isolated SSH session for this host. The user's terminal is not touched, and changes to the shell's working directory or environment do not persist. The user sees the command and its output in the chat."
	if interactive {
		description = "Type one complete, non-interactive shell command into the user's visible terminal and wait for it to finish. The user sees the command and its output there, and the shell keeps its state. The terminal is locked while the command runs, and it can be interrupted with Control+C. The shell must be at a prompt, and the command cannot answer an interactive prompt."
	}
	return llm.Tool{
		Type: "function",
		Function: llm.ToolFunction{
			Name:        "run_shell_command",
			Description: description,
			Parameters: map[string]any{
				"type":                 "object",
				"additionalProperties": false,
				"required":             []string{"command", "description", "safe_to_run", "destructive"},
				"properties": map[string]any{
					"command": map[string]any{
						"type":        "string",
						"description": "A complete, non-interactive shell command.",
					},
					"description": map[string]any{
						"type":        "string",
						"description": "A concise explanation of the command and any relevant risk.",
					},
					"safe_to_run": map[string]any{
						"type":        "boolean",
						"description": "True only for clearly read-only, idempotent, non-destructive commands.",
					},
					"destructive": map[string]any{
						"type":        "boolean",
						"description": "True when the command could lose data or take a service down. Use it for what a list cannot see: a path that matters, a script whose name says nothing.",
					},
				},
			},
		},
	}
}

func shellTool(interactive bool) Tool {
	return Tool{
		Definition: ShellTool(interactive),
		Prepare: func(raw string) (Prepared, error) {
			args, err := ParseShellArgs(raw)
			if err != nil {
				return Prepared{}, err
			}
			risk := Classify(args.Command)
			if args.Destructive {
				risk = RiskDestructive
			}
			auto := AutoReadCommand
			if interactive {
				auto = AutoNone
			}
			return Prepared{
				Summary:     args.Command,
				Description: args.Description,
				Command:     args.Command,
				Risk:        risk,
				Auto:        auto,
				ModelSafe:   args.SafeToRun,
				AlwaysAsk:   interactive,
				Run: func(ctx context.Context, env Env) (ToolResult, error) {
					if env.Shell == nil {
						return ToolResult{Error: "This app cannot run commands."}, nil
					}
					res, err := env.Shell(ctx, args.Command)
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
