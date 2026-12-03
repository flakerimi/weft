package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/flakerimi/weft"
)

// weft mcp serves the component catalogue and weft check to an agent, over
// the Model Context Protocol on standard input and output: one JSON-RPC
// message a line, each way. It serves the revision of 2026-07-28, in which
// every request names its protocol version in _meta and none depends on
// another, and it answers the initialize handshake of the revisions before
// it, which most clients still open with. Its catalogue tools read the app's
// catalogue in .weft/catalog/components.json when inside an app, or the
// catalogue this weft carries. Its check tool runs what weft
// check runs, the app's own ESLint configuration, vue-tsc and go vet, as the
// user: it is for a project whose code the user trusts, and holding its
// paths inside the app is no sandbox.

const (
	// mcpModern is the revision served request by request.
	mcpModern = "2026-07-28"
	// mcpLegacy is the revision answered to an initialize that names none it has.
	mcpLegacy = "2025-11-25"
	// mcpMaxLine is the longest message read: a longer line is not one.
	mcpMaxLine = 1 << 20
	// mcpMaxQueue is the most requests held waiting for their turn at once.
	mcpMaxQueue = 4096
	// mcpDrain is how long requests already read may still be answered once standard input has ended.
	mcpDrain = 2 * time.Second

	metaVersion      = "io.modelcontextprotocol/protocolVersion"
	metaCapabilities = "io.modelcontextprotocol/clientCapabilities"
	metaServerInfo   = "io.modelcontextprotocol/serverInfo"
)

// mcpLegacyVersions are the handshake revisions an initialize may name.
var mcpLegacyVersions = []string{"2025-11-25", "2025-06-18", "2025-03-26"}

// mcpVersions are the revisions the server answers, newest first: the one
// served request by request, then the ones answered to an initialize. A
// client picks from this list, in server/discover and in the error for a
// version that is not served.
func mcpVersions() []string {
	return append([]string{mcpModern}, mcpLegacyVersions...)
}

const mcpInstructions = "Weft's component catalogue and checks. Before writing markup, call catalog_list to find the Weft component for it, then catalog_get for its props, events, slots and an example. After editing files under web/, call check and fix what it finds: each finding names what to use instead."

// JSON-RPC's error codes, and MCP's for a protocol version it does not serve.
const (
	rpcParseError     = -32700
	rpcInvalidRequest = -32600
	rpcNoMethod       = -32601
	rpcInvalidParams  = -32602
	rpcInternalError  = -32603
	rpcUnsupported    = -32022
)

type rpcMessage struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    any    `json:"data,omitempty"`
}

func (e *rpcError) Error() string { return e.Message }

// mcpTool is one tool: what tools/list says of it, and what a call does.
// call returns the text of the result, what it holds as data (or nil), and
// whether the result is an error the model can act on.
type mcpTool struct {
	Name        string         `json:"name"`
	Title       string         `json:"title"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
	call        func(ctx context.Context, s *mcpServer, args json.RawMessage) (text string, data any, isError bool)
}

func object(properties map[string]any, required ...string) map[string]any {
	schema := map[string]any{"type": "object", "properties": properties, "additionalProperties": false}
	if len(required) > 0 {
		schema["required"] = required
	}
	return schema
}

// mcpTools are the tools, in the order tools/list gives them.
var mcpTools = []mcpTool{
	{
		Name:        "catalog_list",
		Title:       "List Weft's components",
		Description: "Call before writing markup, to find the Weft component for it. Lists every component with its group and purpose, or only those whose name or text has every word of find.",
		InputSchema: object(map[string]any{
			"find": map[string]any{"type": "string", "description": "Words a component's name or text must all have, such as \"date range\"."},
		}),
		call: func(_ context.Context, s *mcpServer, args json.RawMessage) (string, any, bool) {
			var in struct {
				Find string `json:"find"`
			}
			if err := strictArgs(args, &in); err != nil {
				return err.Error(), nil, true
			}
			return catalogListText(s.appDir, in.Find)
		},
	},
	{
		Name:        "catalog_get",
		Title:       "Describe one Weft component",
		Description: "Call before using a component: its purpose, when to use it and when not, its props, events and slots, how it adapts, and an example.",
		InputSchema: object(map[string]any{
			"name":     map[string]any{"type": "string", "description": "The component's name, such as Button or DataTable."},
			"examples": map[string]any{"type": "boolean", "description": "Every example, not only the first."},
		}, "name"),
		call: func(_ context.Context, s *mcpServer, args json.RawMessage) (string, any, bool) {
			var in struct {
				Name     string `json:"name"`
				Examples bool   `json:"examples"`
			}
			if err := strictArgs(args, &in); err != nil {
				return err.Error(), nil, true
			}
			// One name, and never a flag: what begins with - is no component.
			if in.Name == "" || strings.HasPrefix(in.Name, "-") || len(strings.Fields(in.Name)) != 1 {
				return fmt.Sprintf("catalog_get: name is one component's name, such as Button; %q is not.", in.Name), nil, true
			}
			return catalogGetText(s.appDir, in.Name, in.Examples)
		},
	},
	{
		Name:        "check",
		Title:       "Check the app against Weft's rules",
		Description: "Call after editing the app. Runs Weft's lint rules over web/ (or only over paths), and with no paths the type check and go vet too. Each finding names the file, the line and what to use instead.",
		InputSchema: object(map[string]any{
			"paths": map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Files or folders inside the app, relative to it, such as web/pages/index.vue. None means the whole app."},
		}),
		call: func(ctx context.Context, s *mcpServer, args json.RawMessage) (string, any, bool) {
			var in struct {
				Paths []string `json:"paths"`
			}
			if err := strictArgs(args, &in); err != nil {
				return err.Error(), nil, true
			}
			if s.appDir == "" {
				return "weft check: " + errNoApp, nil, true
			}
			report, err := s.check(ctx, s.appDir, in.Paths)
			if err != nil {
				return "weft check: " + strings.TrimSuffix(err.Error(), ".") + ".", nil, true
			}
			text := report.text()
			for _, skipped := range report.Skipped {
				text += "weft check: " + skipped + "\n"
			}
			return text, report, false
		},
	},
}

// strictArgs decodes a tool's arguments, refusing a name the tool has not.
func strictArgs(args json.RawMessage, into any) error {
	if len(bytes.TrimSpace(args)) == 0 || string(bytes.TrimSpace(args)) == "null" {
		return nil
	}
	dec := json.NewDecoder(bytes.NewReader(args))
	dec.DisallowUnknownFields()
	if err := dec.Decode(into); err != nil {
		return fmt.Errorf("the arguments do not fit the tool's inputSchema (%v).", err)
	}
	return nil
}

// catalogListText is what weft catalog (or weft catalog --find) prints,
// reading the catalogue directly so search words are never parsed as flags.
func catalogListText(appDir, find string) (string, any, bool) {
	all, err := loadCatalogFrom(appDir)
	if err != nil {
		return "weft catalog: " + strings.TrimSuffix(err.Error(), ".") + ".", nil, true
	}
	var out bytes.Buffer
	if words := strings.Fields(find); len(words) > 0 {
		var picked []component
		for _, c := range all {
			if hasWords(c.catalogEntry, words) {
				picked = append(picked, c)
			}
		}
		if len(picked) == 0 {
			return fmt.Sprintf("weft catalog: nothing matches %q; run weft catalog to list them.", strings.Join(words, " ")), nil, true
		}
		width := nameWidth(all)
		for _, c := range picked {
			printLine(&out, width, c)
		}
		return out.String(), nil, false
	}
	printList(&out, all)
	return out.String(), nil, false
}

// catalogGetText is what weft catalog <Name> prints, or its one-sentence
// error with suggestions when no component has that name.
func catalogGetText(appDir, name string, examples bool) (string, any, bool) {
	all, err := loadCatalogFrom(appDir)
	if err != nil {
		return "weft catalog: " + strings.TrimSuffix(err.Error(), ".") + ".", nil, true
	}
	c := findComponent(all, name)
	if c == nil {
		msg := fmt.Sprintf("weft catalog: no component named %q; ", name)
		if near := closest(all, name); len(near) > 0 {
			msg += "did you mean " + strings.Join(near, ", ") + "?"
		} else {
			msg += "run weft catalog to list them."
		}
		return msg, nil, true
	}
	var out bytes.Buffer
	printEntry(&out, c.catalogEntry, examples)
	return out.String(), nil, false
}

type mcpJob struct {
	ctx    context.Context
	cancel context.CancelFunc
	msg    rpcMessage
}

// mcpServer is one run of weft mcp.
type mcpServer struct {
	appDir string
	// check is weft check's work; a test gives its own.
	check func(ctx context.Context, appDir string, paths []string) (checkReport, error)

	write sync.Mutex
	out   io.Writer

	mu sync.Mutex
	// legacy is set by an initialize: from then on a request need not carry _meta.
	legacy bool
	// running holds the in-flight jobs for each request id, so a duplicate id
	// never overwrites or cancels another request's context.
	running map[string][]*mcpJob
}

func mcpCmd(args []string, stdout, stderr io.Writer) int {
	if len(args) > 0 {
		if args[0] == "-h" || args[0] == "--help" {
			fmt.Fprintln(stdout, "Usage is weft mcp, started by an MCP client, which writes requests to its standard input.")
			return 0
		}
		fmt.Fprintf(stderr, "weft mcp: %q is not taken; usage is weft mcp, started by an MCP client, which writes requests to its standard input.\n", args[0])
		return 2
	}
	// In an app or not: the catalogue needs none, and check says so itself.
	appDir, _ := findApp(".")
	if err := serveMCP(os.Stdin, stdout, appDir); err != nil {
		return fail(stderr, "mcp", err)
	}
	return 0
}

// serveMCP answers the messages on in until it ends, writing only MCP
// messages to out, one a line.
func serveMCP(in io.Reader, out io.Writer, appDir string) error {
	s := &mcpServer{appDir: appDir, check: check, out: out}
	return s.serve(in)
}

func (s *mcpServer) serve(in io.Reader) error {
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	s.mu.Lock()
	s.running = map[string][]*mcpJob{}
	s.mu.Unlock()
	// Requests are answered one at a time, in the order they came; the reader
	// pushes onto a slice queue without blocking, so a cancellation is always
	// read even when many requests are queued behind a slow check.
	var (
		qmu    sync.Mutex
		qcond  = sync.NewCond(&qmu)
		queue  []*mcpJob
		closed bool
	)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			qmu.Lock()
			for len(queue) == 0 && !closed {
				qcond.Wait()
			}
			if len(queue) == 0 {
				qmu.Unlock()
				return
			}
			j := queue[0]
			queue[0] = nil
			queue = queue[1:]
			qmu.Unlock()
			s.answer(j)
		}
	}()
	r := bufio.NewReaderSize(in, 64<<10)
	var readErr error
	for {
		line, tooLong, err := readLine(r)
		if len(bytes.TrimSpace(line)) > 0 || tooLong {
			if msg, ok := s.accept(line, tooLong); ok {
				qmu.Lock()
				full := len(queue) >= mcpMaxQueue
				if !full {
					rctx, cancel := context.WithCancel(ctx)
					j := &mcpJob{ctx: rctx, cancel: cancel, msg: msg}
					s.mu.Lock()
					id := string(msg.ID)
					s.running[id] = append(s.running[id], j)
					s.mu.Unlock()
					queue = append(queue, j)
					qcond.Signal()
				}
				qmu.Unlock()
				if full {
					s.sendError(msg.ID, &rpcError{Code: rpcInternalError, Message: "Too many requests are queued; wait for earlier ones to finish."})
				}
			}
		}
		if err != nil {
			if !errors.Is(err, io.EOF) {
				readErr = err
			}
			break
		}
	}
	// Standard input ended. What was already asked is answered, for a client
	// that writes its requests and closes; but a check that runs on is
	// stopped after two seconds, so the server exits promptly.
	qmu.Lock()
	closed = true
	qcond.Broadcast()
	qmu.Unlock()
	select {
	case <-done:
	case <-time.After(mcpDrain):
		stop()
		<-done
	}
	return readErr
}

// readLine reads one line, without its end (LF or CRLF). A line longer than
// mcpMaxLine is read to its end and reported as too long, with no bytes.
func readLine(r *bufio.Reader) (line []byte, tooLong bool, err error) {
	for {
		part, err := r.ReadSlice('\n')
		if !tooLong {
			line = append(line, part...)
			if len(line) > mcpMaxLine {
				line, tooLong = nil, true
			}
		}
		if errors.Is(err, bufio.ErrBufferFull) {
			continue
		}
		return bytes.TrimRight(line, "\r\n"), tooLong, err
	}
}

// accept reads one line as a message. A request to answer is returned; a
// notification is acted on here, and what is not a message is answered with
// its error.
func (s *mcpServer) accept(line []byte, tooLong bool) (rpcMessage, bool) {
	var msg rpcMessage
	if tooLong {
		s.sendError(nil, &rpcError{Code: rpcParseError, Message: "The message is longer than 1 MiB."})
		return msg, false
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(line, &fields); err != nil {
		code, text := rpcParseError, "The line is not JSON."
		if json.Valid(line) {
			code, text = rpcInvalidRequest, "The message is not a JSON object."
		}
		s.sendError(nil, &rpcError{Code: code, Message: text})
		return msg, false
	}
	json.Unmarshal(line, &msg)
	id, hasID := fields["id"]
	// A response, which a client must not send, has no method: there is nothing to answer.
	if _, isResponse := fields["result"]; isResponse && msg.Method == "" {
		return msg, false
	}
	if _, isResponse := fields["error"]; isResponse && msg.Method == "" {
		return msg, false
	}
	if !hasID {
		if msg.Method == "notifications/cancelled" {
			var p struct {
				RequestID json.RawMessage `json:"requestId"`
			}
			json.Unmarshal(msg.Params, &p)
			s.mu.Lock()
			for _, j := range s.running[string(bytes.TrimSpace(p.RequestID))] {
				j.cancel()
			}
			s.mu.Unlock()
		}
		// Any other notification, notifications/initialized among them, needs no answer.
		return msg, false
	}
	id = bytes.TrimSpace(id)
	if msg.JSONRPC != "2.0" || msg.Method == "" || len(id) == 0 || (id[0] != '"' && !isNumber(id)) {
		if len(id) == 0 || (id[0] != '"' && !isNumber(id)) {
			id = nil
		}
		s.sendError(id, &rpcError{Code: rpcInvalidRequest, Message: `The message is not a JSON-RPC 2.0 request: it needs "jsonrpc": "2.0", a method, and an id that is a string or a number.`})
		return msg, false
	}
	msg.ID = id
	return msg, true
}

func isNumber(raw []byte) bool {
	// A number as JSON writes one: null and true decode into a Number too, and are not.
	var n json.Number
	return len(raw) > 0 && (raw[0] == '-' || (raw[0] >= '0' && raw[0] <= '9')) && json.Unmarshal(raw, &n) == nil
}

// answer runs one request and writes its answer, unless it was cancelled.
func (s *mcpServer) answer(j *mcpJob) {
	result, rerr := s.handle(j.ctx, j.msg)
	id := string(j.msg.ID)
	s.mu.Lock()
	list := s.running[id]
	for i, item := range list {
		if item == j {
			list = append(list[:i], list[i+1:]...)
			break
		}
	}
	if len(list) == 0 {
		delete(s.running, id)
	} else {
		s.running[id] = list
	}
	s.mu.Unlock()
	cancelled := j.ctx.Err() != nil
	j.cancel()
	// A cancelled request gets no further message.
	if cancelled {
		return
	}
	if rerr != nil {
		s.sendError(j.msg.ID, rerr)
		return
	}
	s.send(map[string]any{"jsonrpc": "2.0", "id": j.msg.ID, "result": result})
}

func (s *mcpServer) handle(ctx context.Context, msg rpcMessage) (map[string]any, *rpcError) {
	if msg.Method == "initialize" {
		return s.initialize(msg.Params)
	}
	modern, rerr := s.era(msg.Params)
	if rerr != nil {
		return nil, rerr
	}
	// A result of the modern revision says it is whole, and who answered.
	finish := func(result map[string]any) (map[string]any, *rpcError) {
		if modern {
			result["resultType"] = "complete"
			result["_meta"] = map[string]any{metaServerInfo: serverInfo()}
		}
		return result, nil
	}
	switch msg.Method {
	case "server/discover":
		return finish(map[string]any{
			"supportedVersions": mcpVersions(),
			"capabilities":      map[string]any{"tools": map[string]any{"listChanged": false}},
			"instructions":      mcpInstructions,
		})
	case "ping":
		return finish(map[string]any{})
	case "tools/list":
		return finish(map[string]any{"tools": mcpTools})
	case "tools/call":
		var p struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		}
		if err := json.Unmarshal(msg.Params, &p); err != nil || p.Name == "" {
			return nil, &rpcError{Code: rpcInvalidParams, Message: "tools/call needs params with the tool's name, a string."}
		}
		if args := bytes.TrimSpace(p.Arguments); len(args) > 0 && string(args) != "null" && args[0] != '{' {
			return nil, &rpcError{Code: rpcInvalidParams, Message: "tools/call's arguments are a JSON object."}
		}
		for _, tool := range mcpTools {
			if tool.Name != p.Name {
				continue
			}
			text, data, isError := tool.call(ctx, s, p.Arguments)
			result := map[string]any{"content": []map[string]any{{"type": "text", "text": text}}, "isError": isError}
			if data != nil {
				result["structuredContent"] = data
			}
			return finish(result)
		}
		return nil, &rpcError{Code: rpcInvalidParams, Message: "Unknown tool: " + p.Name}
	}
	return nil, &rpcError{Code: rpcNoMethod, Message: "Method not found: " + msg.Method}
}

// era says whether a request is of the modern revision, by its _meta. One
// with no protocol version is of the handshake's revision once initialize
// has come, and refused before it.
func (s *mcpServer) era(params json.RawMessage) (modern bool, rerr *rpcError) {
	var p struct {
		Meta map[string]json.RawMessage `json:"_meta"`
	}
	json.Unmarshal(params, &p)
	raw, has := p.Meta[metaVersion]
	if !has {
		s.mu.Lock()
		legacy := s.legacy
		s.mu.Unlock()
		if legacy {
			return false, nil
		}
		return false, &rpcError{Code: rpcInvalidParams, Message: "The request has no _meta." + metaVersion + "; send it (this server serves " + mcpModern + "), or open with initialize as revision " + mcpLegacy + " does."}
	}
	var version string
	if json.Unmarshal(raw, &version); version != mcpModern {
		return false, &rpcError{Code: rpcUnsupported, Message: "Unsupported protocol version", Data: map[string]any{"supported": mcpVersions(), "requested": version}}
	}
	if _, has := p.Meta[metaCapabilities]; !has {
		return false, &rpcError{Code: rpcInvalidParams, Message: "The request has no _meta." + metaCapabilities + "; send it, empty when the client has none."}
	}
	return true, nil
}

// initialize answers the handshake of the revisions before 2026-07-28.
func (s *mcpServer) initialize(params json.RawMessage) (map[string]any, *rpcError) {
	var p struct {
		ProtocolVersion string `json:"protocolVersion"`
	}
	if err := json.Unmarshal(params, &p); err != nil || p.ProtocolVersion == "" {
		return nil, &rpcError{Code: rpcInvalidParams, Message: "initialize needs params with protocolVersion; this server answers " + strings.Join(mcpLegacyVersions, ", ") + " by initialize, and serves " + mcpModern + " without it."}
	}
	version := mcpLegacy
	for _, v := range mcpLegacyVersions {
		if v == p.ProtocolVersion {
			version = v
		}
	}
	s.mu.Lock()
	s.legacy = true
	s.mu.Unlock()
	return map[string]any{
		"protocolVersion": version,
		"capabilities":    map[string]any{"tools": map[string]any{"listChanged": false}},
		"serverInfo":      serverInfo(),
		"instructions":    mcpInstructions,
	}, nil
}

func serverInfo() map[string]any {
	return map[string]any{"name": "weft", "title": "Weft", "version": weft.Version}
}

func (s *mcpServer) sendError(id json.RawMessage, rerr *rpcError) {
	if id == nil {
		id = json.RawMessage("null")
	}
	s.send(map[string]any{"jsonrpc": "2.0", "id": id, "error": rerr})
}

// send writes one message as one line: JSON has no newline in it unless
// asked to indent, and < and > stay as they are.
func (s *mcpServer) send(msg map[string]any) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(msg); err != nil {
		return
	}
	s.write.Lock()
	defer s.write.Unlock()
	s.out.Write(b.Bytes())
}
