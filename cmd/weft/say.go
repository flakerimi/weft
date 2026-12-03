package main

import (
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"time"
)

// How weft speaks to the person running it, on a terminal: each slow step is
// named as it starts and timed when it ends, a quiet one shows a sign of
// life with the seconds passing, and the lines have colour. Anywhere else (a
// pipe, a file, a test) nothing is added: a script reads what it read
// before, with no step lines and no escape codes.
//
// Progress is written to standard error: it is not the command's output,
// which stays what it was on standard output.

// A style is how a piece of text is drawn on a terminal.
type style string

const (
	bold  style = "1"
	dim   style = "2"
	red   style = "31"
	green style = "32"
	cyan  style = "36"
)

// sayTerminal reports whether w is a terminal, where a person reads the
// steps; a test puts its own in its place.
var sayTerminal = func(w io.Writer) bool {
	for {
		switch u := w.(type) {
		case *lockedWriter:
			w = u.w
		case *prefixPainter:
			// What errorWriter wraps is a terminal, or it would not have wrapped it.
			return true
		case *os.File:
			return isTerminal(u)
		default:
			return false
		}
	}
}

// sayColour reports whether w is a terminal that takes escape codes: colour,
// and a line drawn again in place. NO_COLOR, set to anything, and TERM=dumb
// turn both off, as they do in other tools; the steps are then plain lines.
// A test puts its own in its place.
var sayColour = func(w io.Writer) bool {
	return sayTerminal(w) && os.Getenv("NO_COLOR") == "" && os.Getenv("TERM") != "dumb"
}

// sayNow is the clock steps are timed by; a test puts its own in its place.
var sayNow = time.Now

// paint is text in a style when w is a terminal that takes colour, and text
// as it is when not.
func paint(w io.Writer, s style, text string) string {
	if !sayColour(w) {
		return text
	}
	return "\x1b[" + string(s) + "m" + text + "\x1b[0m"
}

// took is how long a step ran, as a person reads it: 0.4s, 12s, 1m 05s.
func took(d time.Duration) string {
	switch {
	case d < 10*time.Second:
		return fmt.Sprintf("%.1fs", d.Seconds())
	case d < time.Minute:
		return fmt.Sprintf("%ds", int(d.Seconds()))
	}
	return fmt.Sprintf("%dm %02ds", int(d.Minutes()), int(d.Seconds())%60)
}

// spinFrames are what turns while a quiet step runs.
var spinFrames = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}

// step runs one named step of a command and, on a terminal, says so on
// stderr: "→ label…" as it starts, "✓ label (4.2s)" when it is done,
// "✗ label (4.2s)" when it failed, whose error it returns for the command to
// put in its sentence. run is given the streams its tool writes to.
//
// A quiet step is one whose tool prints nothing while it works (go build,
// vue-tsc): its line turns and counts the seconds until it ends, so a long
// one never looks stuck, and what the tool did print, its errors, is held
// and written under the step's last line, whole. A step that prints as it
// goes (pnpm install) is given the terminal itself, so its tool draws as it
// does when run by hand, between the two lines.
//
// On a terminal that takes no escape codes (NO_COLOR, TERM=dumb) every step
// is those two lines, plain. Off a terminal it runs the step with the
// streams as they are and says nothing.
func step(stdout, stderr io.Writer, label string, quiet bool, run func(stdout, stderr io.Writer) error) error {
	if !sayTerminal(stderr) {
		return run(stdout, stderr)
	}
	start := sayNow()
	done := func(err error) {
		mark, colour := "✓", green
		if err != nil {
			mark, colour = "✗", red
		}
		fmt.Fprintf(stderr, "%s %s %s\n", paint(stderr, colour, mark), label, paint(stderr, dim, "("+took(sayNow().Sub(start))+")"))
	}
	// Without escape codes no line can turn: a quiet step is two plain lines
	// too, and its tool writes between them.
	if !quiet || !sayColour(stderr) {
		fmt.Fprintf(stderr, "%s %s…\n", paint(stderr, cyan, "→"), label)
		err := run(raw(stdout), raw(stderr))
		done(err)
		return err
	}
	var kept held
	stop := spin(stderr, label, start)
	err := run(kept.stream(false), kept.stream(true))
	stop()
	done(err)
	kept.replay(stdout, stderr)
	return err
}

// held is what a quiet step's tool wrote, on either stream, in the order it
// was written.
type held struct {
	mu    sync.Mutex
	parts []heldPart
}

type heldPart struct {
	toErr bool
	b     []byte
}

// stream is a writer that keeps what is written, for standard output or
// standard error.
func (h *held) stream(toErr bool) io.Writer { return heldStream{h, toErr} }

type heldStream struct {
	h     *held
	toErr bool
}

func (s heldStream) Write(b []byte) (int, error) {
	s.h.mu.Lock()
	defer s.h.mu.Unlock()
	if n := len(s.h.parts); n > 0 && s.h.parts[n-1].toErr == s.toErr {
		s.h.parts[n-1].b = append(s.h.parts[n-1].b, b...)
	} else {
		s.h.parts = append(s.h.parts, heldPart{s.toErr, append([]byte(nil), b...)})
	}
	return len(b), nil
}

// replay writes what was held to the streams it was meant for.
func (h *held) replay(stdout, stderr io.Writer) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, p := range h.parts {
		if p.toErr {
			raw(stderr).Write(p.b)
		} else {
			raw(stdout).Write(p.b)
		}
	}
}

// raw is the terminal under w when w is the writer that colours a command's
// errors (including when weft dev wraps it in a lock), and w itself otherwise:
// a tool is given the terminal, so it knows it writes to one, and its lines
// are not read for a "weft <command>:".
func raw(w io.Writer) io.Writer {
	switch u := w.(type) {
	case *prefixPainter:
		return raw(u.w)
	case *lockedWriter:
		inner := raw(u.w)
		if _, ok := inner.(*os.File); ok {
			return inner
		}
		if inner == u.w {
			return u
		}
		return &sharedLockedWriter{mu: &u.mu, w: inner}
	}
	return w
}

// sharedLockedWriter guards inner with an existing lockedWriter's mutex, so a
// tool writing to raw(stderr) in tests does not race with weft dev writing to
// stderr itself.
type sharedLockedWriter struct {
	mu *sync.Mutex
	w  io.Writer
}

func (l *sharedLockedWriter) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.w.Write(p)
}

// spin draws label with a turning mark and the seconds passed, on one line
// of w, until the function it returns is called, which clears the line.
func spin(w io.Writer, label string, start time.Time) (stop func()) {
	done := make(chan struct{})
	var wg sync.WaitGroup
	draw := func(i int) {
		fmt.Fprintf(w, "\r\x1b[K%s %s… %s", paint(w, cyan, spinFrames[i%len(spinFrames)]), label, paint(w, dim, took(sayNow().Sub(start))))
	}
	draw(0)
	wg.Add(1)
	go func() {
		defer wg.Done()
		tick := time.NewTicker(100 * time.Millisecond)
		defer tick.Stop()
		for i := 1; ; i++ {
			select {
			case <-done:
				return
			case <-tick.C:
				draw(i)
			}
		}
	}()
	return func() {
		close(done)
		wg.Wait()
		io.WriteString(w, "\r\x1b[K")
	}
}

// errorWriter colours what a command says went wrong, on a terminal: the
// "weft <command>:" a sentence begins with is drawn red, so the sentence is
// seen among a tool's output. Anywhere else it is w itself.
func errorWriter(w io.Writer) io.Writer {
	if !sayColour(w) {
		return w
	}
	return &prefixPainter{w: w}
}

// prefixPainter paints the "weft <command>:" at the start of a line.
type prefixPainter struct {
	w       io.Writer
	midLine bool
}

func (p *prefixPainter) Write(b []byte) (int, error) {
	var out strings.Builder
	for _, line := range strings.SplitAfter(string(b), "\n") {
		if line == "" {
			continue
		}
		if !p.midLine && (strings.HasPrefix(line, "weft ") || strings.HasPrefix(line, "weft:")) {
			// "weft:" or "weft <command>:", and nothing longer: a sentence that only begins with the word is left as it is.
			if i := strings.Index(line, ":"); i > 0 && strings.HasPrefix(line[i:], ": ") && strings.Count(line[:i], " ") <= 1 {
				line = "\x1b[" + string(red) + "m" + line[:i+1] + "\x1b[0m" + line[i+1:]
			}
		}
		p.midLine = !strings.HasSuffix(line, "\n")
		out.WriteString(line)
	}
	if _, err := io.WriteString(p.w, out.String()); err != nil {
		return 0, err
	}
	return len(b), nil
}
