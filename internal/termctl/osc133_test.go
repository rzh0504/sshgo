package termctl

import "testing"

func TestParseOSC133(t *testing.T) {
	command := "printf hi"
	data := command + "\r\n" +
		"\x1b]133;C\a" +
		"hi\r\n" +
		"\x1b]133;D;0\a"
	res := ParseOSC133([]byte(data), command)
	if !res.Found || res.ExitCode != 0 || res.Output != "hi" {
		t.Fatalf("result = %+v", res)
	}
}

func TestParseOSC133STAndANSI(t *testing.T) {
	command := "ls --color"
	data := command + "\r\n" +
		"\x1b]133;C\x1b\\" +
		"\x1b[31mred\x1b[0m\r\n" +
		"\x1b]133;D;2\x1b\\"
	res := ParseOSC133([]byte(data), command)
	if !res.Found || res.ExitCode != 2 || res.Output != "red" {
		t.Fatalf("result = %+v", res)
	}
}

func TestParseOSC133WithoutOutputStart(t *testing.T) {
	command := "uname"
	data := command + "\r\nLinux\r\n\x1b]133;D;0\a"
	res := ParseOSC133([]byte(data), command)
	if !res.Found || res.Output != "Linux" {
		t.Fatalf("result = %+v", res)
	}
}

func TestParseOSC133WithoutEnd(t *testing.T) {
	res := ParseOSC133([]byte("\x1b]133;C\ahello\r\n"), "echo hi")
	if res.Found || res.ExitCode != -1 {
		t.Fatalf("result = %+v", res)
	}
}
