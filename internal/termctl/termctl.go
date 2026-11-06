// Package termctl frames commands typed into an interactive terminal: a
// completion marker the shell prints, and the parsing of what the
// terminal received around it.
package termctl

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

// MaxCommand bounds the command one prompt may type into a terminal.
const MaxCommand = 16 << 10

// NewNonce makes the random part of a completion marker.
func NewNonce() (string, error) {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]), nil
}

// Marker is the start of the OSC sequence the completion line prints.
func Marker(nonce string) string {
	return "\x1b]1337;sshgo=" + nonce + ";exit="
}

// CompletionLine is the shell line that prints the completion marker and
// the exit status of the command before it. It is POSIX shell syntax.
func CompletionLine(nonce string) string {
	return fmt.Sprintf(`printf '\033]1337;sshgo=%s;exit=%%s\007' "$?"`, nonce)
}

// ValidateCommand checks a command that will be typed into a terminal: one
// line, printable, and not continued onto the completion line.
func ValidateCommand(command string) error {
	if strings.TrimSpace(command) == "" {
		return errors.New("the command is empty")
	}
	if len(command) > MaxCommand {
		return fmt.Errorf("the command is longer than %d bytes", MaxCommand)
	}
	if !utf8.ValidString(command) {
		return errors.New("the command is not valid UTF-8")
	}
	if strings.HasSuffix(command, "\\") {
		return errors.New("the command ends with a line continuation")
	}
	for _, r := range command {
		if r < 0x20 || r == 0x7f {
			return errors.New("the command has a control character")
		}
	}
	return nil
}

// Result is what a terminal run left: the output between the typed command
// and its completion marker.
type Result struct {
	Output   string
	ExitCode int
	Found    bool
}

// Parse reads what the terminal received after the command was typed. A
// missing marker is a run that has not finished, or whose completion line
// the shell did not run; its output is still returned, without an exit
// code. Prompt is the shell's prompt after the run, when it is known: the
// completion line's own prompt is removed from the output.
func Parse(data []byte, command, completionLine, nonce, prompt string) Result {
	raw := strings.ToValidUTF8(string(data), "\uFFFD")
	marker := Marker(nonce)
	at := strings.LastIndex(raw, marker)
	if at < 0 {
		return Result{Output: clean(raw, command, completionLine, ""), ExitCode: -1}
	}
	exit := -1
	rest := raw[at+len(marker):]
	if i := strings.IndexByte(rest, '\x07'); i >= 0 {
		if code, err := strconv.Atoi(strings.TrimSpace(rest[:i])); err == nil {
			exit = code
		}
	}
	return Result{
		Output:   clean(raw[:at], command, completionLine, prompt),
		ExitCode: exit,
		Found:    true,
	}
}

// clean cuts the command's echo and the completion line's echo, then strips
// the terminal's control sequences and the prompt before the completion
// line.
func clean(body, command, completionLine, prompt string) string {
	echoed := completionLine != "" && strings.Contains(body, completionLine)
	if echoed {
		if i := strings.LastIndex(body, completionLine); i >= 0 {
			body = body[:i]
		}
	}
	if echoed && command != "" {
		if i := strings.Index(body, command); i >= 0 {
			body = body[i+len(command):]
			body = strings.TrimPrefix(body, "\r")
			body = strings.TrimPrefix(body, "\n")
		}
	}
	out := Clean(body)
	if prompt = strings.TrimRight(Clean(prompt), " \t"); prompt != "" {
		out = strings.TrimRight(out, " \t")
		if strings.HasSuffix(out, prompt) {
			out = strings.TrimRight(out[:len(out)-len(prompt)], "\n")
		}
	}
	return out
}

// Output is the text a run added to the terminal, with the command's echo,
// the completion line and the prompt after it removed.
func Output(text, command, completionLine, prompt string) string {
	return clean(text, command, completionLine, prompt)
}

// Added is what after shows past what before showed, for a terminal whose
// text grows as a program writes. When scrolling or clearing changed the
// start, it keeps the longest common prefix and returns the rest.
func Added(before, after string) string {
	if strings.HasPrefix(after, before) {
		return after[len(before):]
	}
	n := min(len(before), len(after))
	i := 0
	for i < n && before[i] == after[i] {
		i++
	}
	return after[i:]
}

// LastLine is the last line of text, without its line ending.
func LastLine(text string) string {
	text = strings.TrimRight(text, "\r\n")
	if i := strings.LastIndexByte(text, '\n'); i >= 0 {
		return text[i+1:]
	}
	return text
}

var ansiPattern = regexp.MustCompile(
	"\x1b\\][^\x07\x1b]*(?:\x07|\x1b\\\\)" + // OSC
		"|\x1b\\[[0-9;?]*[ -/]*[@-~]" + // CSI
		"|\x1b[()][A-Z0-9]") // character set selection

// Clean removes terminal control sequences and normalizes carriage
// returns, keeping the text a person would read.
func Clean(s string) string {
	s = ansiPattern.ReplaceAllString(s, "")
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	return strings.Trim(s, "\n")
}
