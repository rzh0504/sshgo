package termctl

import (
	"strconv"
	"strings"
)

const (
	osc133OutputStart = "\x1b]133;C"
	osc133CommandEnd  = "\x1b]133;D"
)

// ParseOSC133 reads a command's output between the OSC 133 output start
// and command end, and its exit status. It returns Found=false when the
// command end was not in the data.
func ParseOSC133(data []byte, command string) Result {
	raw := strings.ToValidUTF8(string(data), "\uFFFD")
	d := strings.LastIndex(raw, osc133CommandEnd)
	if d < 0 {
		return Result{ExitCode: -1}
	}
	exit := -1
	rest := raw[d+len(osc133CommandEnd):]
	rest = strings.TrimPrefix(rest, ";")
	if end := strings.IndexAny(rest, "\x07\x1b"); end >= 0 {
		rest = rest[:end]
	}
	if code, err := strconv.Atoi(strings.TrimSpace(strings.SplitN(rest, ";", 2)[0])); err == nil {
		exit = code
	}
	body := raw[:d]
	output := ""
	if c := strings.LastIndex(body, osc133OutputStart); c >= 0 {
		output = Clean(body[oscEnd(body, c+len(osc133OutputStart)):])
	} else {
		output = cleanCommandEcho(body, command)
	}
	return Result{Output: output, ExitCode: exit, Found: true}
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
