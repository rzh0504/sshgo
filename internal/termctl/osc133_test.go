package termctl

import "testing"

func TestParseOSC(t *testing.T) {
	command := "printf hi"
	data := command + "\r\n" +
		"\x1b]133;C\a" +
		"hi\r\n" +
		"\x1b]133;D;0\a"
	res := ParseOSC([]byte(data), command)
	if !res.Found || res.ExitCode != 0 || res.Output != "hi" {
		t.Fatalf("result = %+v", res)
	}
}

func TestParseOSCSTAndANSI(t *testing.T) {
	command := "ls --color"
	data := command + "\r\n" +
		"\x1b]133;C\x1b\\" +
		"\x1b[31mred\x1b[0m\r\n" +
		"\x1b]133;D;2\x1b\\"
	res := ParseOSC([]byte(data), command)
	if !res.Found || res.ExitCode != 2 || res.Output != "red" {
		t.Fatalf("result = %+v", res)
	}
}

func TestParseOSCWithoutOutputStart(t *testing.T) {
	command := "uname"
	data := command + "\r\nLinux\r\n\x1b]133;D;0\a"
	res := ParseOSC([]byte(data), command)
	if !res.Found || res.Output != "Linux" {
		t.Fatalf("result = %+v", res)
	}
}

func TestParseOSCWithoutEnd(t *testing.T) {
	res := ParseOSC([]byte("\x1b]133;C\ahello\r\n"), "echo hi")
	if res.Found || res.ExitCode != -1 {
		t.Fatalf("result = %+v", res)
	}
}

func TestParseOSC633(t *testing.T) {
	command := "pwd"
	data := command + "\r\n" +
		"\x1b]633;C\x1b\\" +
		"/srv\r\n" +
		"\x1b]633;D;0\x1b\\"
	res := ParseOSC([]byte(data), command)
	if !res.Found || res.ExitCode != 0 || res.Output != "/srv" {
		t.Fatalf("result = %+v", res)
	}
}

func TestContainsShellIntegrationMark(t *testing.T) {
	for _, text := range []string{
		"\x1b]133;A\x07",
		"\x1b]633;A\x1b\\",
		"\x1b]1337;ShellIntegrationVersion=14;zsh\x1b\\",
	} {
		if !ContainsShellIntegrationMark(text) {
			t.Fatalf("mark not found in %q", text)
		}
	}
	if ContainsShellIntegrationMark("\x1b]1337;CurrentDir=/tmp\x1b\\") {
		t.Fatal("a directory report was taken as a prompt mark")
	}
}
