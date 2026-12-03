package main

import (
	"bytes"
	"errors"
	"io"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"
)

// fakeClock makes each look at the clock d later than the last.
func fakeClock(t *testing.T, d time.Duration) {
	t.Helper()
	at := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
	old := sayNow
	sayNow = func() time.Time { at = at.Add(d); return at }
	t.Cleanup(func() { sayNow = old })
}

// asTerminal makes every writer a terminal that takes colour, or none.
func asTerminal(t *testing.T, on bool) {
	t.Helper()
	old, oldColour := sayTerminal, sayColour
	sayTerminal = func(io.Writer) bool { return on }
	sayColour = func(io.Writer) bool { return on }
	t.Cleanup(func() { sayTerminal, sayColour = old, oldColour })
}

// colourRule is sayColour as the command has it, before any test puts its
// own in its place.
var colourRule = sayColour

// NO_COLOR and TERM=dumb take the colour and the turning line away and leave
// the steps: on such a terminal each is two plain lines, with its tool's
// output between them as it comes, and no escape code anywhere.
func TestStepsWithoutColour(t *testing.T) {
	asTerminal(t, true)
	sayColour = colourRule // the rule itself, over writers that are terminals
	fakeClock(t, 2*time.Second)
	t.Setenv("NO_COLOR", "")
	t.Setenv("TERM", "xterm-256color")
	var out, errs bytes.Buffer
	if got := paint(&errs, green, "Created"); got != "\x1b[32mCreated\x1b[0m" {
		t.Fatalf("with neither variable set, paint gave %q", got)
	}
	for _, env := range [][2]string{{"NO_COLOR", "1"}, {"TERM", "dumb"}} {
		t.Run(env[0], func(t *testing.T) {
			t.Setenv(env[0], env[1])
			for _, quiet := range []bool{true, false} {
				errs.Reset()
				err := step(&out, &errs, "Building the Go", quiet, func(_, stderr io.Writer) error {
					io.WriteString(stderr, "main.go:3: undefined: x\n")
					return errors.New("exit status 1")
				})
				if got, want := errs.String(), "→ Building the Go…\nmain.go:3: undefined: x\n✗ Building the Go (2.0s)\n"; err == nil || got != want {
					t.Errorf("quiet %v:\n got %q\nwant %q", quiet, got, want)
				}
			}
			if got := paint(&errs, green, "Created"); got != "Created" {
				t.Errorf("paint gave %q", got)
			}
			if w := errorWriter(&errs); w != io.Writer(&errs) {
				t.Error("errors are still coloured")
			}
		})
	}
}

// Off a terminal a step runs with the streams as they are and adds nothing:
// a script, a pipe and a test read what they read before. Its error comes
// back as it is.
func TestStepOffATerminal(t *testing.T) {
	asTerminal(t, false)
	var out, errs bytes.Buffer
	err := step(&out, &errs, "Fetching the Go modules", true, func(stdout, stderr io.Writer) error {
		if stdout != io.Writer(&out) || stderr != io.Writer(&errs) {
			t.Error("off a terminal the step was given other streams")
		}
		io.WriteString(stdout, "one\n")
		io.WriteString(stderr, "two\n")
		return nil
	})
	if err != nil || out.String() != "one\n" || errs.String() != "two\n" {
		t.Fatalf("the step: err %v, stdout %q, stderr %q", err, out.String(), errs.String())
	}
	boom := errors.New("no network")
	if err := step(&out, &errs, "Installing the packages (pnpm install)", false, func(_, _ io.Writer) error { return boom }); err != boom {
		t.Errorf("a failed step returned %v", err)
	}
	if out.String() != "one\n" || errs.String() != "two\n" {
		t.Errorf("off a terminal a step wrote: stdout %q, stderr %q", out.String(), errs.String())
	}
}

// On a terminal a quiet step turns on one line with the seconds passing and
// ends as a green tick; what its tool wrote meanwhile is held, and written
// whole under the step's last line, each part to its own stream and in the
// order it came, so it is never drawn into the turning line.
func TestQuietStepOnATerminal(t *testing.T) {
	asTerminal(t, true)
	var out, errs bytes.Buffer
	err := step(&out, &errs, "Building the Go", true, func(stdout, stderr io.Writer) error {
		io.WriteString(stderr, "main.go:3: ")
		io.WriteString(stderr, "undefined: x\n")
		io.WriteString(stdout, "a line on stdout\n")
		time.Sleep(350 * time.Millisecond)
		if out.Len() != 0 || strings.Contains(errs.String(), "undefined") {
			t.Error("the tool's output was written while the step ran")
		}
		return errors.New("exit status 1")
	})
	if err == nil {
		t.Fatal("the step lost its error")
	}
	got := errs.String()
	if n := strings.Count(got, "\r\x1b[K"); n < 3 {
		t.Errorf("the line was drawn %d times in 350 ms, want it redrawn as time passes:\n%q", n, got)
	}
	end := regexp.MustCompile(`\r\x1b\[K\x1b\[31m✗\x1b\[0m Building the Go \x1b\[2m\(0\.[34]s\)\x1b\[0m\nmain\.go:3: undefined: x\n$`)
	if !strings.Contains(got, "Building the Go… ") || !end.MatchString(got) {
		t.Errorf("a quiet step that fails, on a terminal:\n%q", got)
	}
	if out.String() != "a line on stdout\n" {
		t.Errorf("stdout %q", out.String())
	}
}

// A step whose tool prints as it goes keeps to two lines, and its tool is
// given the terminal itself, not the writer that colours weft's own errors:
// it draws as it does when run by hand.
func TestLoudStepOnATerminal(t *testing.T) {
	asTerminal(t, true)
	fakeClock(t, time.Second)
	var out, term bytes.Buffer
	errs := errorWriter(&term)
	err := step(&out, errs, "Installing the packages (pnpm install)", false, func(stdout, stderr io.Writer) error {
		if stderr != io.Writer(&term) || stdout != io.Writer(&out) {
			t.Error("the tool was not given the terminal itself")
		}
		io.WriteString(stderr, "weft dev: a tool's own line, left as it is\n")
		return errors.New("x")
	})
	if err == nil {
		t.Fatal("the step lost its error")
	}
	if got, want := term.String(), "\x1b[36m→\x1b[0m Installing the packages (pnpm install)…\nweft dev: a tool's own line, left as it is\n\x1b[31m✗\x1b[0m Installing the packages (pnpm install) \x1b[2m(1.0s)\x1b[0m\n"; got != want {
		t.Errorf("a step that prints, failing:\n got %q\nwant %q", got, want)
	}
}

func TestTook(t *testing.T) {
	for d, want := range map[time.Duration]string{
		0:                       "0.0s",
		420 * time.Millisecond:  "0.4s",
		9940 * time.Millisecond: "9.9s",
		12 * time.Second:        "12s",
		59 * time.Second:        "59s",
		65 * time.Second:        "1m 05s",
		125 * time.Second:       "2m 05s",
	} {
		if got := took(d); got != want {
			t.Errorf("took(%v) = %q, want %q", d, got, want)
		}
	}
}

// paint draws colour only on a terminal; and what a command says went wrong
// has its "weft <command>:" in red there, a line at a time, however the
// line is written.
func TestPaintAndErrors(t *testing.T) {
	var out bytes.Buffer
	asTerminal(t, false)
	if got := paint(&out, green, "ok"); got != "ok" {
		t.Errorf("off a terminal: %q", got)
	}
	if w := errorWriter(&out); w != io.Writer(&out) {
		t.Error("off a terminal the errors' writer is not the writer itself")
	}
	asTerminal(t, true)
	if got := paint(&out, green, "ok"); got != "\x1b[32mok\x1b[0m" {
		t.Errorf("on a terminal: %q", got)
	}
	w := errorWriter(&out)
	io.WriteString(w, "weft create: myapp already exists and is not empty; choose another name or move it away.\n")
	io.WriteString(w, "weft: unknown command \"x\". Run \"weft help\".\n")
	io.WriteString(w, "npm warn something: weft create: not at the start\n")
	io.WriteString(w, "weft build: split ")
	io.WriteString(w, "weft dev: in the middle of a line\n")
	want := "\x1b[31mweft create:\x1b[0m myapp already exists and is not empty; choose another name or move it away.\n" +
		"\x1b[31mweft:\x1b[0m unknown command \"x\". Run \"weft help\".\n" +
		"npm warn something: weft create: not at the start\n" +
		"\x1b[31mweft build:\x1b[0m split weft dev: in the middle of a line\n"
	if got := out.String(); got != want {
		t.Errorf("errors on a terminal:\n got %q\nwant %q", got, want)
	}
}

// Wrapping a terminal writer (or errorWriter over one) in locked, as weft dev
// does, must keep it recognised as a terminal by sayTerminal and still unwrap
// through raw to the underlying *os.File so children see the terminal directly.
func TestLockedTerminalWriter(t *testing.T) {
	f, err := os.CreateTemp(t.TempDir(), "tty")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()

	wrapped := locked(&prefixPainter{w: f})
	if !sayTerminal(wrapped) {
		t.Error("sayTerminal(locked(&prefixPainter{w: f})) = false, want true")
	}
	if got := raw(wrapped); got != io.Writer(f) {
		t.Errorf("raw(locked(&prefixPainter{w: f})) = %T, want the underlying *os.File", got)
	}
	if got := raw(&lockedWriter{w: f}); got != io.Writer(f) {
		t.Errorf("raw(&lockedWriter{w: f}) = %T, want the underlying *os.File", got)
	}

	// Non-file writers still strip prefixPainter through raw without dropping the lock.
	var buf bytes.Buffer
	lockedBuf := locked(&prefixPainter{w: &buf})
	if !sayTerminal(lockedBuf) {
		t.Error("sayTerminal(locked(&prefixPainter{w: &buf})) = false, want true")
	}
	rawBuf := raw(lockedBuf)
	if _, err := io.WriteString(rawBuf, "weft dev: plain tool line\n"); err != nil {
		t.Fatal(err)
	}
	if got := buf.String(); got != "weft dev: plain tool line\n" {
		t.Errorf("raw(locked(&prefixPainter{&buf})) wrote %q, want uncoloured line", got)
	}
}
