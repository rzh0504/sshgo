package termctl

import (
	"strings"
	"testing"
)

func TestParseTerminalRun(t *testing.T) {
	nonce := "abc123"
	command := `printf 'hi\n'`
	line := CompletionLine(nonce)
	data := command + "\r\n" +
		"hi\r\n" +
		line + "\r\n" +
		Marker(nonce) + "0\a" +
		"user@web:~$ "
	res := Parse([]byte(data), command, line, nonce, "")
	if !res.Found {
		t.Fatal("marker not found")
	}
	if res.Output != "hi" {
		t.Fatalf("output = %q", res.Output)
	}
	if res.ExitCode != 0 {
		t.Fatalf("exit = %d", res.ExitCode)
	}
}

func TestParseCleansANSIAndCR(t *testing.T) {
	nonce := "n1"
	command := "ls --color"
	line := CompletionLine(nonce)
	data := command + "\r\n" +
		"\x1b[31mred\x1b[0m\r\n" +
		"done\rdone\r\n" +
		line + "\r\n" +
		Marker(nonce) + "2\a"
	res := Parse([]byte(data), command, line, nonce, "")
	if res.Output != "red\ndone\ndone" {
		t.Fatalf("output = %q", res.Output)
	}
	if res.ExitCode != 2 {
		t.Fatalf("exit = %d", res.ExitCode)
	}
}

func TestParseWithoutMarker(t *testing.T) {
	nonce := "n2"
	command := "sleep 100"
	line := CompletionLine(nonce)
	data := command + "\r\npartial output\r\n" + line + "\r\n"
	res := Parse([]byte(data), command, line, nonce, "")
	if res.Found || res.ExitCode != -1 {
		t.Fatalf("result = %+v", res)
	}
	if res.Output != "partial output" {
		t.Fatalf("output = %q", res.Output)
	}
}

func TestParseWithoutEcho(t *testing.T) {
	nonce := "n5"
	command := "echo ls"
	line := CompletionLine(nonce)
	res := Parse([]byte("ls -la is what this prints\r\n"), command, line, nonce, "")
	if res.Output != "ls -la is what this prints" {
		t.Fatalf("output = %q", res.Output)
	}
}

func TestParseWithoutCommandEcho(t *testing.T) {
	nonce := "n3"
	command := "uname"
	line := CompletionLine(nonce)
	data := "Linux\r\n" + line + "\r\n" + Marker(nonce) + "0\a"
	res := Parse([]byte(data), command, line, nonce, "")
	if res.Output != "Linux" {
		t.Fatalf("output = %q", res.Output)
	}
}

func TestParseRemovesPrompt(t *testing.T) {
	nonce := "n4"
	command := "printf hi"
	line := CompletionLine(nonce)
	prompt := "user@web:~$"
	data := command + "\r\n" +
		"hi" + prompt + " " +
		line + "\r\n" +
		Marker(nonce) + "0\a" + prompt + " "
	res := Parse([]byte(data), command, line, nonce, prompt)
	if res.Output != "hi" {
		t.Fatalf("output = %q", res.Output)
	}
	if got := LastLine("one\ntwo\r\n"); got != "two" {
		t.Fatalf("last line = %q", got)
	}
}

func TestOutputFromTerminalText(t *testing.T) {
	nonce := "n6"
	line := CompletionLine(nonce)
	before := "root@web:~$"
	after := before + " ls -la\n" +
		"total 0\n" +
		"root@web:~$ " + line + "\n" +
		"root@web:~$"
	out := Output(Added(before, after), "ls -la", line, "root@web:~$")
	if out != "total 0" {
		t.Fatalf("output = %q", out)
	}
	if got := Added("before\n", "after\n"); got != "after\n" {
		t.Fatalf("added = %q", got)
	}
}

func TestValidateCommand(t *testing.T) {
	for _, command := range []string{"", "   ", "echo one\necho two", "echo \\", "echo \x00"} {
		if err := ValidateCommand(command); err == nil {
			t.Fatalf("ValidateCommand(%q) = nil", command)
		}
	}
	for _, command := range []string{"ls -la", "printf 'a b\\n'", "cd /tmp && make"} {
		if err := ValidateCommand(command); err != nil {
			t.Fatalf("ValidateCommand(%q) = %v", command, err)
		}
	}
}

func TestCompletionLineHasExitStatus(t *testing.T) {
	line := CompletionLine("abc")
	if !strings.Contains(line, "sshgo=abc;exit=%s") || !strings.Contains(line, `"$?"`) {
		t.Fatalf("completion line = %q", line)
	}
}
