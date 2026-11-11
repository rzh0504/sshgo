package termctl

import (
	"strconv"
	"strings"
)

var (
	commandEndMarks  = []string{"\x1b]133;D", "\x1b]633;D"}
	outputStartMarks = []string{"\x1b]133;C", "\x1b]633;C"}
)

const (
	shellIntegration133  = "\x1b]133;A"
	shellIntegration633  = "\x1b]633;A"
	shellIntegration1337 = "\x1b]1337;ShellIntegrationVersion="
)

// ShellIntegrationCarry is how much of the previous read must be kept to
// find an integration marker split across reads.
const ShellIntegrationCarry = len(shellIntegration1337) - 1

// ContainsShellIntegrationMark reports whether text carries a prompt
// mark from OSC 133, OSC 633 or iTerm2's OSC 1337 integration.
func ContainsShellIntegrationMark(text string) bool {
	for _, mark := range []string{shellIntegration133, shellIntegration633, shellIntegration1337} {
		if strings.Contains(text, mark) {
			return true
		}
	}
	return false
}

// ParseOSC reads a command's output between the output start and command
// end of OSC 133 or OSC 633, and its exit status. It returns Found=false
// when the command end was not in the data.
func ParseOSC(data []byte, command string) Result {
	raw := strings.ToValidUTF8(string(data), "\uFFFD")
	d, endMark := lastMark(raw, commandEndMarks)
	if d < 0 {
		return Result{ExitCode: -1}
	}
	exit := -1
	rest := raw[d+len(endMark):]
	rest = strings.TrimPrefix(rest, ";")
	if end := strings.IndexAny(rest, "\x07\x1b"); end >= 0 {
		rest = rest[:end]
	}
	if code, err := strconv.Atoi(strings.TrimSpace(strings.SplitN(rest, ";", 2)[0])); err == nil {
		exit = code
	}
	body := raw[:d]
	output := ""
	if c, startMark := lastMark(body, outputStartMarks); c >= 0 {
		output = Clean(body[oscEnd(body, c+len(startMark)):])
	} else {
		output = cleanCommandEcho(body, command)
	}
	return Result{Output: output, ExitCode: exit, Found: true}
}

// lastMark finds the last of the marks in s.
func lastMark(s string, marks []string) (int, string) {
	at, found := -1, ""
	for _, mark := range marks {
		if i := strings.LastIndex(s, mark); i > at {
			at, found = i, mark
		}
	}
	return at, found
}

// oscEnd is where an OSC sequence ends: after its BEL or ST terminator.
func oscEnd(s string, from int) int {
	for i := from; i < len(s); i++ {
		switch {
		case s[i] == 0x07:
			return i + 1
		case s[i] == 0x1b && i+1 < len(s) && s[i+1] == '\\':
			return i + 2
		}
	}
	return len(s)
}

func cleanCommandEcho(body, command string) string {
	if command != "" {
		if i := strings.Index(body, command); i >= 0 {
			body = body[i+len(command):]
			body = strings.TrimPrefix(body, "\r")
			body = strings.TrimPrefix(body, "\n")
		}
	}
	return Clean(body)
}
