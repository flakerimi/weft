package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"
)

// mcpPackageDir is this package's folder, found before any test changes folder.
var mcpPackageDir, _ = filepath.Abs(".")

// mcpAnswer is one line weft mcp wrote, read back.
type mcpAnswer struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  map[string]any  `json:"result"`
	Error   *struct {
		Code    int            `json:"code"`
		Message string         `json:"message"`
		Data    map[string]any `json:"data"`
	} `json:"error"`
}

// mcpRun gives weft mcp the lines as its standard input, and returns its
// answers. Every line it wrote must be one JSON-RPC message, with a result
// or an error and never both: anything else on standard output fails.
func mcpRun(t *testing.T, s *mcpServer, lines ...string) []mcpAnswer {
	t.Helper()
	var out bytes.Buffer
	if s == nil {
		s = &mcpServer{check: check}
	}
	s.out = &out
	if err := s.serve(strings.NewReader(strings.Join(lines, "\n") + "\n")); err != nil {
		t.Fatal(err)
	}
	return mcpAnswers(t, out.String())
}

func mcpAnswers(t *testing.T, out string) []mcpAnswer {
	t.Helper()
	var answers []mcpAnswer
	if out == "" {
		return nil
	}
	if !strings.HasSuffix(out, "\n") {
		t.Fatalf("standard output does not end with a newline: %q", out)
	}
	for _, line := range strings.Split(strings.TrimSuffix(out, "\n"), "\n") {
		var a mcpAnswer
		if err := json.Unmarshal([]byte(line), &a); err != nil || a.JSONRPC != "2.0" || (a.Result == nil) == (a.Error == nil) || len(a.ID) == 0 {
			t.Fatalf("a line of standard output is not one JSON-RPC answer: %q (%v)", line, err)
		}
		answers = append(answers, a)
	}
	return answers
}

// modern is a request of revision 2026-07-28: its _meta names the version and the client's capabilities.
func modern(id int, method, params string) string {
	meta := `"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28","io.modelcontextprotocol/clientCapabilities":{}}`
	if params != "" {
		meta = params + "," + meta
	}
	return `{"jsonrpc":"2.0","id":` + jsonString(strings.Repeat("r", 1)+string(rune('0'+id))) + `,"method":"` + method + `","params":{` + meta + `}}`
}

func resultText(t *testing.T, a mcpAnswer) (text string, isError bool) {
	t.Helper()
	if a.Error != nil {
		t.Fatalf("an error, not a result: %d %s", a.Error.Code, a.Error.Message)
	}
	content, _ := a.Result["content"].([]any)
	if len(content) != 1 {
		t.Fatalf("content is %v, want one text", a.Result["content"])
	}
	item, _ := content[0].(map[string]any)
	if item["type"] != "text" {
		t.Fatalf("content[0] is %v", item)
	}
	isError, _ = a.Result["isError"].(bool)
	return item["text"].(string), isError
}

// The revision of 2026-07-28: no handshake; each request says its version.
func TestMCPModern(t *testing.T) {
	outsideApp(t) // the repository's catalogue, as this weft's
	answers := mcpRun(t, nil,
		modern(1, "server/discover", ""),
		modern(2, "tools/list", ""),
		modern(3, "tools/call", `"name":"catalog_get","arguments":{"name":"Button"}`),
		modern(4, "tools/call", `"name":"catalog_list","arguments":{"find":"date range"}`),
		modern(5, "tools/call", `"name":"catalog_list"`),
		modern(6, "ping", ""),
	)
	if len(answers) != 6 {
		t.Fatalf("%d answers, want 6", len(answers))
	}
	for i, a := range answers {
		if string(a.ID) != `"r`+string(rune('1'+i))+`"` {
			t.Errorf("answer %d has id %s: answers come in the order asked", i, a.ID)
		}
		if a.Error != nil {
			t.Fatalf("answer %d: %d %s", i, a.Error.Code, a.Error.Message)
		}
		if a.Result["resultType"] != "complete" {
			t.Errorf("answer %d has resultType %v", i, a.Result["resultType"])
		}
		meta, _ := a.Result["_meta"].(map[string]any)
		info, _ := meta["io.modelcontextprotocol/serverInfo"].(map[string]any)
		if info["name"] != "weft" || info["version"] == "" {
			t.Errorf("answer %d has serverInfo %v", i, info)
		}
	}
	d := answers[0].Result
	// Every revision it answers, newest first: the one served request by
	// request, then the ones answered to an initialize.
	if v, _ := d["supportedVersions"].([]any); !reflect.DeepEqual(v, []any{"2026-07-28", "2025-11-25", "2025-06-18", "2025-03-26"}) {
		t.Errorf("supportedVersions %v", d["supportedVersions"])
	}
	if caps, _ := d["capabilities"].(map[string]any); caps["tools"] == nil || len(caps) != 1 {
		t.Errorf("capabilities %v, want tools alone", d["capabilities"])
	}
	if s, _ := d["instructions"].(string); !strings.Contains(s, "catalog_list") {
		t.Errorf("instructions %q", d["instructions"])
	}

	tools, _ := answers[1].Result["tools"].([]any)
	var names []string
	for _, raw := range tools {
		tool := raw.(map[string]any)
		names = append(names, tool["name"].(string))
		schema, _ := tool["inputSchema"].(map[string]any)
		if schema["type"] != "object" || schema["additionalProperties"] != false || tool["description"] == "" || tool["title"] == "" {
			t.Errorf("tool %v", tool)
		}
	}
	if strings.Join(names, ",") != "catalog_list,catalog_get,check" {
		t.Errorf("tools %v", names)
	}

	// The catalogue's tools answer what weft catalog prints.
	code, wantButton, _ := runCmd("catalog", "Button")
	if text, isError := resultText(t, answers[2]); code != 0 || isError || text != wantButton || !strings.HasPrefix(text, "# Button\n") {
		t.Errorf("catalog_get Button: weft catalog exit %d, isError %v, %d bytes against %d:\n%.300s", code, isError, len(text), len(wantButton), text)
	}
	_, wantFind, _ := runCmd("catalog", "--find", "date", "range")
	if text, isError := resultText(t, answers[3]); isError || text != wantFind || !strings.Contains(text, "DateRangePicker") {
		t.Errorf("catalog_list find:\n%s", text)
	}
	_, wantAll, _ := runCmd("catalog")
	if text, isError := resultText(t, answers[4]); isError || text != wantAll {
		t.Errorf("catalog_list:\n%s", text)
	}
}

// A request that does not say its version, or says one not served, and one
// without the client's capabilities.
func TestMCPVersions(t *testing.T) {
	answers := mcpRun(t, nil,
		`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list","params":{"_meta":{"io.modelcontextprotocol/protocolVersion":"1900-01-01","io.modelcontextprotocol/clientCapabilities":{}}}}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/list","params":{"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28"}}}`,
		`{"jsonrpc":"2.0","id":4,"method":"server/discover","params":{"_meta":{"io.modelcontextprotocol/protocolVersion":"2030-01-01","io.modelcontextprotocol/clientCapabilities":{}}}}`,
	)
	if len(answers) != 4 {
		t.Fatalf("%d answers", len(answers))
	}
	if e := answers[0].Error; e == nil || e.Code != -32602 || !strings.Contains(e.Message, "io.modelcontextprotocol/protocolVersion") {
		t.Errorf("no version: %+v", e)
	}
	for _, i := range []int{1, 3} {
		e := answers[i].Error
		if e == nil || e.Code != -32022 || e.Message != "Unsupported protocol version" {
			t.Fatalf("answer %d: %+v", i, e)
		}
		if supported, _ := e.Data["supported"].([]any); !reflect.DeepEqual(supported, []any{"2026-07-28", "2025-11-25", "2025-06-18", "2025-03-26"}) || e.Data["requested"] == "" {
			t.Errorf("answer %d: data %v", i, e.Data)
		}
	}
	if e := answers[2].Error; e == nil || e.Code != -32602 || !strings.Contains(e.Message, "io.modelcontextprotocol/clientCapabilities") {
		t.Errorf("no capabilities: %+v", e)
	}
}

// The handshake of the revisions before: initialize, then requests with no _meta.
func TestMCPHandshake(t *testing.T) {
	outsideApp(t) // the repository's catalogue, as this weft's
	answers := mcpRun(t, nil,
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"test","version":"1"}}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"catalog_get","arguments":{"name":"Nothing"}}}`,
		`{"jsonrpc":"2.0","id":4,"method":"ping"}`,
		// A modern request is still served as one, in the same process.
		modern(5, "ping", ""),
	)
	if len(answers) != 5 {
		t.Fatalf("%d answers, want 5: the notification gets none", len(answers))
	}
	init := answers[0].Result
	if init["protocolVersion"] != "2025-06-18" || init["resultType"] != nil {
		t.Errorf("initialize: %v", init)
	}
	if info, _ := init["serverInfo"].(map[string]any); info["name"] != "weft" {
		t.Errorf("serverInfo %v", init["serverInfo"])
	}
	if caps, _ := init["capabilities"].(map[string]any); caps["tools"] == nil {
		t.Errorf("capabilities %v", init["capabilities"])
	}
	if tools, _ := answers[1].Result["tools"].([]any); len(tools) != 3 || answers[1].Result["resultType"] != nil {
		t.Errorf("tools/list after the handshake: %v", answers[1].Result)
	}
	// An unknown component is the tool's error, with weft catalog's sentence, for the model to act on.
	if text, isError := resultText(t, answers[2]); !isError || !strings.HasPrefix(text, `weft catalog: no component named "Nothing"; `) {
		t.Errorf("catalog_get Nothing: isError %v, %q", isError, text)
	}
	if answers[3].Error != nil || len(answers[3].Result) != 0 {
		t.Errorf("ping: %+v", answers[3])
	}
	if answers[4].Result["resultType"] != "complete" {
		t.Errorf("a modern ping after the handshake: %v", answers[4].Result)
	}

	// A version it has not is answered with the newest it has; initialize with none is refused.
	answers = mcpRun(t, nil,
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2024-11-05"}}`,
		`{"jsonrpc":"2.0","id":2,"method":"initialize","params":{}}`,
	)
	if answers[0].Result["protocolVersion"] != "2025-11-25" {
		t.Errorf("initialize with an older version: %v", answers[0].Result)
	}
	if e := answers[1].Error; e == nil || e.Code != -32602 || !strings.Contains(e.Message, "2026-07-28") {
		t.Errorf("initialize with no version: %+v", e)
	}
}

// What is not a request: each gets a JSON-RPC error or no answer, the server
// goes on, and nothing but messages is written.
func TestMCPHostileInput(t *testing.T) {
	outsideApp(t) // the repository's catalogue, as this weft's
	long := `{"jsonrpc":"2.0","id":9,"method":"ping","params":{"pad":"` + strings.Repeat("x", 1<<20) + `"}}`
	answers := mcpRun(t, nil,
		`not json`,
		`[1,2,3]`,
		`"a string"`,
		``,
		`   `,
		`{"jsonrpc":"2.0","method":"tools/list"}`, // no id: a notification it does not know, no answer
		`{"jsonrpc":"2.0","id":null,"method":"ping"}`,
		`{"jsonrpc":"2.0","id":{"a":1},"method":"ping"}`,
		`{"jsonrpc":"1.0","id":7,"method":"ping"}`,
		`{"jsonrpc":"2.0","id":8}`,
		`{"jsonrpc":"2.0","id":10,"result":{}}`, // a response, which a client must not send
		long,
		modern(1, "nothing/here", ""),
		modern(2, "tools/call", `"arguments":{}`),
		modern(3, "tools/call", `"name":"no_such_tool"`),
		modern(4, "tools/call", `"name":"catalog_get","arguments":"Button"`),
		modern(5, "tools/call", `"name":"catalog_get","arguments":{"name":7}`),
		modern(6, "tools/call", `"name":"catalog_get","arguments":{"name":"Button","extra":true}`),
		modern(7, "tools/call", `"name":"catalog_get","arguments":{"name":"--json"}`),
		modern(8, "tools/call", `"name":"catalog_get","arguments":{"name":"Button Input"}`),
		"\xef\xbb\xbf"+modern(9, "ping", ""),
		modern(0, "ping", "")+"\r",
	)
	// What is not a request is refused as it is read, and a request when its
	// turn comes, so the two kinds are not in one order: each is counted.
	got := map[string]int{}
	byID := map[string]mcpAnswer{}
	for _, a := range answers {
		code := 0
		if a.Error != nil {
			code = a.Error.Code
		}
		got[fmt.Sprintf("%s %d", a.ID, code)]++
		byID[string(a.ID)] = a
	}
	want := map[string]int{
		"null -32700": 3, // not JSON, the long line, and the line that begins with a byte order mark
		"null -32600": 4, // an array, a string, an id that is null, an id that is an object
		"7 -32600":    1,
		"8 -32600":    1,
		`"r1" -32601`: 1,
		`"r2" -32602`: 1,
		`"r3" -32602`: 1,
		`"r4" -32602`: 1,
		`"r5" 0`:      1,
		`"r6" 0`:      1,
		`"r7" 0`:      1,
		`"r8" 0`:      1,
		`"r0" 0`:      1,
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("answers by id and code\n got %v\nwant %v", got, want)
	}
	// Arguments that do not fit are the tool's error, said so the model can fix them.
	for _, id := range []string{`"r5"`, `"r6"`, `"r7"`, `"r8"`} {
		if text, isError := resultText(t, byID[id]); !isError || text == "" || strings.Contains(text, "\n") {
			t.Errorf("answer %s: isError %v, %q", id, isError, text)
		}
	}
	if text, _ := resultText(t, byID[`"r7"`]); text != `catalog_get: name is one component's name, such as Button; "--json" is not.` {
		t.Errorf("a flag as a name: %q", text)
	}
	if a := byID[`"r0"`]; a.Error != nil || a.Result["resultType"] != "complete" {
		t.Error("a request whose line ends CRLF was not answered as one")
	}

	// catalog_list's find words are searched as words, never parsed as CLI flags.
	flagAnswers := mcpRun(t, nil,
		modern(1, "tools/call", `"name":"catalog_list","arguments":{"find":"--help"}`),
		modern(2, "tools/call", `"name":"catalog_list","arguments":{"find":"--json button"}`),
		modern(3, "tools/call", `"name":"catalog_list","arguments":{"find":"-foo"}`),
	)
	for i, wantFind := range []string{"--help", "--json button", "-foo"} {
		wantText := fmt.Sprintf("weft catalog: nothing matches %q; run weft catalog to list them.", wantFind)
		if text, isError := resultText(t, flagAnswers[i]); !isError || text != wantText {
			t.Errorf("catalog_list find %q: isError %v, %q, want %q", wantFind, isError, text, wantText)
		}
	}
}

// check as a tool: the report as data and as text; a refusal is the tool's
// error; outside an app it says so; and a check that runs on is stopped by
// notifications/cancelled, with no answer for it.
func TestMCPCheck(t *testing.T) {
	report := checkReport{Findings: []checkFinding{{"web/pages/index.vue", 6, 3, "weft/no-raw-control", "error", "<button> is a raw control; use Weft's Button (weft catalog Button)."}}, Skipped: []string{"go vet was skipped, since go is not on PATH; install Go 1.26 or later from https://go.dev/dl."}}
	var gotPaths []string
	s := &mcpServer{appDir: "/app", check: func(_ context.Context, appDir string, paths []string) (checkReport, error) {
		gotPaths = paths
		if len(paths) > 0 && paths[0] == ".." {
			return checkReport{}, checkRefused{".. is outside this app; give a path under " + appDir}
		}
		return report, nil
	}}
	answers := mcpRun(t, s,
		modern(1, "tools/call", `"name":"check","arguments":{"paths":["web/pages"]}`),
		modern(2, "tools/call", `"name":"check","arguments":{"paths":[".."]}`),
		modern(3, "tools/call", `"name":"check"`),
	)
	text, isError := resultText(t, answers[0])
	if isError || text != report.text()+"weft check: go vet was skipped, since go is not on PATH; install Go 1.26 or later from https://go.dev/dl.\n" {
		t.Errorf("check: isError %v\n%s", isError, text)
	}
	data, _ := json.Marshal(answers[0].Result["structuredContent"])
	var back checkReport
	if err := json.Unmarshal(data, &back); err != nil || len(back.Findings) != 1 || back.Findings[0] != report.Findings[0] {
		t.Errorf("structuredContent %s", data)
	}
	if text, isError := resultText(t, answers[1]); !isError || text != "weft check: .. is outside this app; give a path under /app." {
		t.Errorf("a path outside: isError %v, %q", isError, text)
	}
	if _, isError := resultText(t, answers[2]); isError || gotPaths != nil {
		t.Errorf("no arguments: isError %v, paths %v", isError, gotPaths)
	}

	// Outside an app.
	answers = mcpRun(t, &mcpServer{check: check}, modern(1, "tools/call", `"name":"check"`))
	if text, isError := resultText(t, answers[0]); !isError || text != "weft check: "+errNoApp {
		t.Errorf("outside an app: isError %v, %q", isError, text)
	}

	// Cancelled: the check is stopped and gets no answer; the next request is answered.
	started, stopped := make(chan struct{}), make(chan struct{})
	slow := &mcpServer{appDir: "/app", check: func(ctx context.Context, _ string, _ []string) (checkReport, error) {
		close(started)
		<-ctx.Done()
		close(stopped)
		return checkReport{}, ctx.Err()
	}}
	in, feed := io.Pipe()
	var out bytes.Buffer
	slow.out = &out
	served := make(chan error, 1)
	go func() { served <- slow.serve(in) }()
	io.WriteString(feed, modern(1, "tools/call", `"name":"check"`)+"\n")
	<-started
	io.WriteString(feed, `{"jsonrpc":"2.0","method":"notifications/cancelled","params":{"requestId":"r1","reason":"the user stopped it"}}`+"\n")
	select {
	case <-stopped:
	case <-time.After(5 * time.Second):
		t.Fatal("notifications/cancelled did not stop the check")
	}
	io.WriteString(feed, modern(2, "ping", "")+"\n")
	feed.Close()
	if err := <-served; err != nil {
		t.Fatal(err)
	}
	if got := mcpAnswers(t, out.String()); len(got) != 1 || string(got[0].ID) != `"r2"` {
		t.Errorf("after a cancel: %s", out.String())
	}

	// Duplicate in-flight id: finishing the first must not cancel the second.
	startedDup, releaseDup := make(chan struct{}), make(chan struct{})
	dupSrv := &mcpServer{appDir: "/app", check: func(ctx context.Context, _ string, _ []string) (checkReport, error) {
		close(startedDup)
		select {
		case <-releaseDup:
			return checkReport{Findings: []checkFinding{}, Skipped: []string{}}, nil
		case <-ctx.Done():
			return checkReport{}, ctx.Err()
		}
	}}
	in, feed = io.Pipe()
	out.Reset()
	dupSrv.out = &out
	served = make(chan error, 1)
	go func() { served <- dupSrv.serve(in) }()
	io.WriteString(feed, modern(1, "tools/call", `"name":"check"`)+"\n")
	<-startedDup
	io.WriteString(feed, modern(1, "ping", "")+"\n")
	close(releaseDup)
	feed.Close()
	if err := <-served; err != nil {
		t.Fatal(err)
	}
	if got := mcpAnswers(t, out.String()); len(got) != 2 {
		t.Errorf("duplicate id: got %d answers, want 2:\n%s", len(got), out.String())
	}

	// More than 64 pipelined requests behind a slow check must not block cancellation.
	startedFlood, stoppedFlood := make(chan struct{}), make(chan struct{})
	floodSrv := &mcpServer{appDir: "/app", check: func(ctx context.Context, _ string, _ []string) (checkReport, error) {
		close(startedFlood)
		<-ctx.Done()
		close(stoppedFlood)
		return checkReport{}, ctx.Err()
	}}
	in, feed = io.Pipe()
	out.Reset()
	floodSrv.out = &out
	served = make(chan error, 1)
	go func() { served <- floodSrv.serve(in) }()
	io.WriteString(feed, `{"jsonrpc":"2.0","id":"slow","method":"tools/call","params":{"name":"check","_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28","io.modelcontextprotocol/clientCapabilities":{}}}}`+"\n")
	<-startedFlood
	for i := 0; i < 80; i++ {
		fmt.Fprintf(feed, `{"jsonrpc":"2.0","id":%d,"method":"ping","params":{"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28","io.modelcontextprotocol/clientCapabilities":{}}}}`+"\n", i+1)
	}
	io.WriteString(feed, `{"jsonrpc":"2.0","method":"notifications/cancelled","params":{"requestId":"slow"}}`+"\n")
	select {
	case <-stoppedFlood:
	case <-time.After(5 * time.Second):
		t.Fatal("notifications/cancelled blocked behind pipelined requests")
	}
	feed.Close()
	if err := <-served; err != nil {
		t.Fatal(err)
	}
	if got := mcpAnswers(t, out.String()); len(got) != 80 {
		t.Errorf("pipelined after cancel: got %d answers, want 80", len(got))
	}
}

// Standard input at its end: what was asked is answered, a check that runs
// on is stopped, and the server returns.
func TestMCPEndOfInput(t *testing.T) {
	stopped := make(chan struct{})
	slow := &mcpServer{appDir: "/app", check: func(ctx context.Context, _ string, _ []string) (checkReport, error) {
		<-ctx.Done()
		close(stopped)
		return checkReport{}, ctx.Err()
	}}
	start := time.Now()
	answers := mcpRun(t, slow, modern(1, "ping", ""), modern(2, "tools/call", `"name":"check"`), modern(3, "ping", ""))
	if took := time.Since(start); took > 10*time.Second {
		t.Errorf("it took %v to stop after standard input ended", took)
	}
	select {
	case <-stopped:
	default:
		t.Error("the check ran on")
	}
	// The ping before the check was answered; the check, stopped, was not.
	if len(answers) == 0 || string(answers[0].ID) != `"r1"` {
		t.Errorf("answers %+v", answers)
	}
	for _, a := range answers {
		if string(a.ID) == `"r2"` {
			t.Error("the stopped check was answered")
		}
	}
}

// The binary, as a client starts it: the handshake, the tools, one call, and
// an exit when standard input closes.
func TestMCPBinary(t *testing.T) {
	if testing.Short() {
		t.Skip("builds weft")
	}
	outsideApp(t) // the repository's catalogue, as this weft's
	bin := filepath.Join(t.TempDir(), "weft"+exeSuffix(runtime.GOOS))
	build := exec.Command("go", "build", "-o", bin, ".")
	build.Dir = mcpPackageDir
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}
	cmd := exec.Command(bin, "mcp")
	cmd.Dir = t.TempDir()
	cmd.Env = append(os.Environ(), "WEFT_BUNDLE="+os.Getenv("WEFT_BUNDLE"))
	cmd.Stdin = strings.NewReader(strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-11-25","capabilities":{},"clientInfo":{"name":"test","version":"1"}}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"catalog_get","arguments":{"name":"Button"}}}`,
	}, "\r\n") + "\r\n")
	var out, errOut bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errOut
	done := make(chan error, 1)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("weft mcp: %v\n%s", err, errOut.String())
		}
	case <-time.After(20 * time.Second):
		cmd.Process.Kill()
		t.Fatal("weft mcp did not exit when standard input ended")
	}
	answers := mcpAnswers(t, out.String())
	if len(answers) != 3 {
		t.Fatalf("%d answers:\n%s", len(answers), out.String())
	}
	if text, isError := resultText(t, answers[2]); isError || !strings.HasPrefix(text, "# Button\n") {
		t.Errorf("catalog_get Button from the binary: %q", text)
	}
}

func TestMCPCommand(t *testing.T) {
	code, out, _ := runCmd("mcp", "--help")
	if code != 0 || out != "Usage is weft mcp, started by an MCP client, which writes requests to its standard input.\n" {
		t.Errorf("--help: exit %d, %q", code, out)
	}
	code, out, errs := runCmd("mcp", "serve")
	if code != 2 || out != "" || errs != "weft mcp: \"serve\" is not taken; usage is weft mcp, started by an MCP client, which writes requests to its standard input.\n" {
		t.Errorf("an argument: exit %d, stdout %q, stderr %q", code, out, errs)
	}
}
