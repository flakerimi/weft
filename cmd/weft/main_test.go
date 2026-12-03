package main

import (
	"bytes"
	"regexp"
	"strings"
	"testing"
)

func runCmd(args ...string) (int, string, string) {
	var out, errb bytes.Buffer
	code := run(args, &out, &errb)
	return code, out.String(), errb.String()
}

func TestVersion(t *testing.T) {
	code, out, _ := runCmd("version")
	if code != 0 {
		t.Fatalf("exit %d", code)
	}
	re := regexp.MustCompile(`^weft 0\.0\.0-dev \((darwin|linux|windows)/(amd64|arm64)\)\n$`)
	if !re.MatchString(out) {
		t.Fatalf("stdout %q", out)
	}
}

func TestVersionUsage(t *testing.T) {
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"version", "--nope"}, "weft version: flag provided but not defined: -nope; usage is weft version.\n"},
		{[]string{"version", "extra"}, "weft version: \"extra\" is not a flag; usage is weft version.\n"},
	} {
		code, out, errs := runCmd(c.args...)
		if code != 2 || out != "" || errs != c.want {
			t.Errorf("weft %v: exit %d, stdout %q, stderr %q, want exit 2, %q", c.args, code, out, errs, c.want)
		}
	}
}

func TestUnknownCommand(t *testing.T) {
	code, _, errs := runCmd("nope")
	if code != 2 {
		t.Fatalf("exit %d", code)
	}
	want := "weft: unknown command \"nope\". Run \"weft help\".\n"
	if errs != want {
		t.Fatalf("stderr %q, want %q", errs, want)
	}
}

// weft alone, and weft help, say where to start before the list of
// commands: the two lines that make an app and run it, and that a command
// explains itself with --help. Every command is listed, and nothing is
// coloured off a terminal.
func TestHelp(t *testing.T) {
	for _, args := range [][]string{{}, {"help"}, {"--help"}, {"-h"}} {
		code, out, errs := runCmd(args...)
		if code != 0 || errs != "" || !strings.HasPrefix(out, "weft — one UI system for Go and Vue applications\n\nStart:\n  weft create myapp      make an app (weft create --help lists its templates)\n  cd myapp && weft dev   run it while you work\n\nUsage: weft <command>\n\nCommands:\n") {
			t.Fatalf("args %v: exit %d, stdout %q, stderr %q", args, code, out, errs)
		}
		if !strings.HasSuffix(out, "\nRun weft <command> --help for a command's usage.\n") || strings.Contains(out, "\x1b") {
			t.Errorf("args %v: the help does not end by saying how to ask a command, or is coloured: %q", args, out)
		}
		for name, c := range commands {
			if !strings.Contains(out, "\n  "+name+" ") || !strings.Contains(out, c.summary+"\n") {
				t.Errorf("args %v: the help does not list %s with its summary", args, name)
			}
		}
	}
}

// -h and --help ask for a command's usage: it is printed on stdout, with
// exit 0, not reported as a wrong flag. weft create's is longer
// (TestCreateHelp).
func TestCommandHelp(t *testing.T) {
	t.Chdir(t.TempDir())
	for _, c := range []struct{ command, usage string }{
		{"build", "Usage is weft build [-o <file>].\n"},
		{"dev", "Usage is weft dev [--port n].\n"},
		{"gen", "Usage is weft gen.\n"},
		{"routes", "Usage is weft routes.\n"},
		{"upgrade", "Usage is weft upgrade [--no-install].\n"},
		{"version", "Usage is weft version.\n"},
		{"catalog", "Usage is weft catalog [<Name>...] [--examples] [--json], or weft catalog --find <word> [<word>...].\n"},
	} {
		for _, flag := range []string{"-h", "--help"} {
			code, out, errs := runCmd(c.command, flag)
			if code != 0 || out != c.usage || errs != "" {
				t.Errorf("weft %s %s: exit %d, stdout %q, stderr %q, want only %q", c.command, flag, code, out, errs, c.usage)
			}
		}
	}
}
