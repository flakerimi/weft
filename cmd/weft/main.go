// Command weft creates, runs, builds and checks Weft applications.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"runtime"
	"sort"
	"strings"
)

type command struct {
	summary string
	run     func(args []string, stdout, stderr io.Writer) int
}

var commands = map[string]command{
	"build":    {"build the pages, then the app's binary (-o <file>)", buildCmd},
	"catalog":  {"list the components, print one (weft catalog <Name>) or search (--find)", catalogCmd},
	"check":    {"run Weft's lint rules, the type check and go vet (--json, weft check <path>...)", checkCmd},
	"create":   {"make an app (weft create <name>)", createCmd},
	"db":       {"show how the database differs from the app's records", dbCmd},
	"dev":      {"run the app, restarting Go when a .go file or .env changes (--port n)", devCmd},
	"gen":      {"write web/.weft-types/api.ts, the typed API client and form rules, from the app's Go", genCmd},
	"mcp":      {"serve the catalogue and check to an agent over MCP, on standard input and output", mcpCmd},
	"routes":   {"list the app's routes: method, path, module, name and permission", routesCmd},
	"scaffold": {"write a resource: its model, routes, test and pages (weft scaffold <name> <field[:type]>...)", scaffoldCmd},
	"unpack":   {"make sure .weft/ is unpacked and current, without installing", unpackCmd},
	"version":  {"print the Weft version", versionCmd},
	"update":   {"update weft to the latest release (--check, --version X)", updateCmd},
	"upgrade":  {"move the app to this weft's Weft version (--no-install)", upgradeCmd},
}

func main() {
	// On Windows an update sets the binary it replaced aside as weft.exe.old,
	// which cannot be removed while it runs; the next run removes it.
	if runtime.GOOS == "windows" {
		if exe, err := os.Executable(); err == nil {
			removeSetAside(exe)
		}
	}
	// On a terminal, what goes wrong has its "weft <command>:" in red.
	os.Exit(run(os.Args[1:], os.Stdout, errorWriter(os.Stderr)))
}

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] == "help" || args[0] == "-h" || args[0] == "--help" {
		help(stdout)
		return 0
	}
	cmd, ok := commands[args[0]]
	if !ok {
		fmt.Fprintf(stderr, "weft: unknown command %q. Run \"weft help\".\n", args[0])
		return 2
	}
	// A wait for another weft command's unpack is said under this one's name.
	was := lockSays
	lockSays.command, lockSays.to = args[0], stderr
	defer func() { lockSays = was }()
	return cmd.run(args[1:], stdout, stderr)
}

// help says what weft is, where a person starts, and each command in a line.
func help(w io.Writer) {
	b := func(s string) string { return paint(w, bold, s) }
	fmt.Fprintln(w, b("weft")+" — one UI system for Go and Vue applications")
	fmt.Fprintf(w, "\n%s\n  %s      make an app (weft create --help lists its templates)\n  %s   run it while you work\n", b("Start:"), paint(w, cyan, "weft create myapp"), paint(w, cyan, "cd myapp && weft dev"))
	fmt.Fprintf(w, "\n%s weft <command>\n\n%s\n", b("Usage:"), b("Commands:"))
	names := make([]string, 0, len(commands))
	for n := range commands {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		fmt.Fprintf(w, "  %-10s %s\n", n, commands[n].summary)
	}
	fmt.Fprintln(w, "\nRun weft <command> --help for a command's usage.")
}

// flagsFailed answers what a command's fl.Parse returned. -h or --help asks
// for the usage, which is printed on stdout with exit 0; any other error is
// wrong usage, said in one sentence on stderr with exit 2. It returns false
// when there was no error, and the command goes on.
func flagsFailed(err error, command, usage string, stdout, stderr io.Writer) (int, bool) {
	switch {
	case err == nil:
		return 0, false
	case errors.Is(err, flag.ErrHelp):
		fmt.Fprintln(stdout, strings.ToUpper(usage[:1])+usage[1:])
		return 0, true
	default:
		fmt.Fprintf(stderr, "weft %s: %v; %s\n", command, err, usage)
		return 2, true
	}
}
