package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/TonyHeadband/obsight-mcp/internal/config"
	"github.com/TonyHeadband/obsight-mcp/internal/excalidraw"
	"github.com/TonyHeadband/obsight-mcp/internal/note"
	"github.com/TonyHeadband/obsight-mcp/internal/search"
	"github.com/TonyHeadband/obsight-mcp/internal/vault"
)

type bearer struct{ token string }

func (b bearer) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	if b.token != "" {
		r.Header.Set("Authorization", "Bearer "+b.token)
	}
	return http.DefaultTransport.RoundTrip(r)
}

type env struct {
	root string
	url  string
}

func setup(t *testing.T, tweaks ...func(*config.Config)) env {
	t.Helper()
	root := t.TempDir()
	v, err := vault.New(root, nil)
	if err != nil {
		t.Fatal(err)
	}
	cfg := &config.Config{
		Agents:         map[string]string{"tok-hermes": "hermes", "tok-claude": "claude-code"},
		FolderDefaults: map[string]note.Kind{"Private": note.KindNone, "Memory": note.KindMemory},
	}
	for _, tw := range tweaks {
		tw(cfg)
	}
	now := func() time.Time { return time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC) }
	ts := httptest.NewServer(New(cfg, v, search.New(v, nil, "k", "m", nil), now))
	t.Cleanup(ts.Close)
	return env{root: root, url: ts.URL}
}

func (e env) connect(t *testing.T, token string) *mcp.ClientSession {
	t.Helper()
	c := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "0"}, nil)
	cs, err := c.Connect(context.Background(), &mcp.StreamableClientTransport{
		Endpoint:   e.url + "/mcp",
		HTTPClient: &http.Client{Transport: bearer{token}},
	}, nil)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(func() { cs.Close() })
	return cs
}

func call(t *testing.T, cs *mcp.ClientSession, name string, args map[string]any) *mcp.CallToolResult {
	t.Helper()
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatalf("%s: protocol error: %v", name, err)
	}
	return res
}

// callRaw sends the arguments as written, so a test can choose the order of
// an object's keys: a map is marshalled sorted.
func callRaw(t *testing.T, cs *mcp.ClientSession, name string, args json.RawMessage) *mcp.CallToolResult {
	t.Helper()
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatalf("%s: protocol error: %v", name, err)
	}
	return res
}

func text(r *mcp.CallToolResult) string {
	var b strings.Builder
	for _, c := range r.Content {
		if tc, ok := c.(*mcp.TextContent); ok {
			b.WriteString(tc.Text)
		}
	}
	return b.String()
}

func structured(t *testing.T, r *mcp.CallToolResult) map[string]any {
	t.Helper()
	if r.IsError {
		t.Fatalf("unexpected tool error: %s", text(r))
	}
	m, ok := r.StructuredContent.(map[string]any)
	if !ok {
		t.Fatalf("no structured content: %#v", r.StructuredContent)
	}
	return m
}

func status(t *testing.T, url, auth string) int {
	t.Helper()
	req, _ := http.NewRequest(http.MethodPost, url, strings.NewReader("{}"))
	if auth != "" {
		req.Header.Set("Authorization", auth)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	buf := make([]byte, 16)
	if n, _ := resp.Body.Read(buf); n > 0 && resp.StatusCode == http.StatusUnauthorized {
		t.Errorf("401 body should be empty, got %q", buf[:n])
	}
	return resp.StatusCode
}

func TestNoTokenUnauthorized(t *testing.T) {
	e := setup(t)
	if got := status(t, e.url+"/mcp", ""); got != 401 {
		t.Fatalf("status = %d", got)
	}
}

func TestUnknownTokenUnauthorized(t *testing.T) {
	e := setup(t)
	for _, h := range []string{"Bearer nope", "Bearer ", "Basic tok-hermes", "tok-hermes"} {
		if got := status(t, e.url+"/mcp", h); got != 401 {
			t.Fatalf("%q: status = %d", h, got)
		}
	}
}

func TestHealthzOpen(t *testing.T) {
	e := setup(t)
	resp, err := http.Get(e.url + "/healthz")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("status = %d", resp.StatusCode)
	}
}

func TestToolList(t *testing.T) {
	cs := setup(t).connect(t, "tok-hermes")
	res, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, tl := range res.Tools {
		got = append(got, tl.Name)
	}
	sort.Strings(got)
	want := []string{"check_drawing", "create_drawing", "create_note", "list_conflicts", "list_notes", "move_note", "read_note", "search", "update_drawing", "update_note"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("tools = %v, want %v", got, want)
	}
}

func TestCreateSetsAuthorFromToken(t *testing.T) {
	e := setup(t)
	cs := e.connect(t, "tok-hermes")
	res := call(t, cs, "create_note", map[string]any{"title": "Idea", "body": "text", "folder": "Inbox"})
	m := structured(t, res)
	if m["path"] != "Inbox/idea.md" {
		t.Fatalf("path = %v", m["path"])
	}
	raw, err := os.ReadFile(filepath.Join(e.root, "Inbox", "idea.md"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "author: hermes\n") || !strings.Contains(string(raw), "source: mcp\n") {
		t.Fatalf("front matter wrong:\n%s", raw)
	}

	tools, _ := cs.ListTools(context.Background(), nil)
	for _, tl := range tools.Tools {
		b, _ := tl.InputSchema.(map[string]any)["properties"].(map[string]any)
		if _, has := b["author"]; has && tl.Name != "search" {
			t.Errorf("tool %s accepts an author input", tl.Name)
		}
	}
	res = call(t, cs, "create_note", map[string]any{"title": "x", "body": "y", "author": "claude-code", "folder": "Inbox"})
	if !res.IsError || !strings.Contains(text(res), "author") {
		t.Fatalf("author input should be rejected: %v %q", res.IsError, text(res))
	}
}

func TestUpdateHumanNoteRefused(t *testing.T) {
	e := setup(t)
	if err := os.WriteFile(filepath.Join(e.root, "mine.md"), []byte("# mine\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cs := e.connect(t, "tok-hermes")
	r := call(t, cs, "read_note", map[string]any{"path": "mine.md"})
	m := structured(t, r)
	if m["author"] != "human" {
		t.Fatalf("author = %v", m["author"])
	}
	res := call(t, cs, "update_note", map[string]any{"path": "mine.md", "expected_hash": m["hash"], "body": "x"})
	if !res.IsError || !strings.Contains(text(res), "belongs to a person (author: human)") || !strings.Contains(text(res), "sets its author to an agent name") {
		t.Fatalf("got %v %q", res.IsError, text(res))
	}
}

func TestStaleUpdateRefused(t *testing.T) {
	e := setup(t)
	cs := e.connect(t, "tok-hermes")
	structured(t, call(t, cs, "create_note", map[string]any{"title": "Idea", "body": "text", "folder": "Inbox"}))
	res := call(t, cs, "update_note", map[string]any{"path": "Inbox/idea.md", "expected_hash": "deadbeef", "body": "x"})
	if !res.IsError || text(res) != "note changed since you read it; call read_note and try again" {
		t.Fatalf("got %v %q", res.IsError, text(res))
	}
}

func TestAgentsShareAgentNotes(t *testing.T) {
	e := setup(t)
	h := e.connect(t, "tok-hermes")
	c := e.connect(t, "tok-claude")
	hash := structured(t, call(t, h, "create_note", map[string]any{"title": "Idea", "body": "text", "folder": "Inbox"}))["hash"]
	structured(t, call(t, c, "update_note", map[string]any{"path": "Inbox/idea.md", "expected_hash": hash, "body": "x"}))
	if author := structured(t, call(t, c, "read_note", map[string]any{"path": "Inbox/idea.md"}))["author"]; author != "hermes" {
		t.Fatalf("author = %v", author)
	}
}

func TestErrorsAreToolResults(t *testing.T) {
	e := setup(t)
	cs := e.connect(t, "tok-hermes")
	structured(t, call(t, cs, "create_note", map[string]any{"title": "Idea", "body": "t", "folder": "Inbox"}))
	cases := []struct {
		tool string
		args map[string]any
		want string
	}{
		{"create_note", map[string]any{"title": "Idea", "body": "t", "folder": "Inbox"}, "pass a different title, folder or path"},
		{"create_note", map[string]any{"title": "a", "body": "t"}, "choose the folder this note belongs to"},
		{"create_note", map[string]any{"title": "a", "body": "t", "path": "Inbox/idea.md"}, "a note already exists at Inbox/idea.md"},
		{"create_note", map[string]any{"title": "a", "body": "t", "path": "../x.md"}, "path not allowed: ../x.md"},
		{"create_note", map[string]any{"title": "a", "body": "t", "path": ".obsidian/x.md"}, "path not allowed: .obsidian/x.md"},
		{"read_note", map[string]any{"path": "nope.md"}, "no note at nope.md"},
		{"list_notes", map[string]any{"folder": "Nope"}, "no folder at Nope; check the path"},
		{"search", map[string]any{"query": "  "}, "query is empty"},
		{"update_note", map[string]any{"path": "nope.md", "expected_hash": "x", "body": "b"}, "no note at nope.md"},
	}
	for _, c := range cases {
		res := call(t, cs, c.tool, c.args)
		if !res.IsError || !strings.Contains(text(res), c.want) {
			t.Errorf("%s %v: got %v %q, want %q", c.tool, c.args, res.IsError, text(res), c.want)
		}
	}
}

func TestMoveListSearchConflicts(t *testing.T) {
	e := setup(t)
	cs := e.connect(t, "tok-hermes")
	hash := structured(t, call(t, cs, "create_note", map[string]any{"title": "Idea", "body": "pineapple", "tags": []string{"fruit"}, "folder": "Inbox"}))["hash"]
	structured(t, call(t, cs, "move_note", map[string]any{"from": "Inbox/idea.md", "to": "Area/idea.md", "expected_hash": hash}))
	notes := structured(t, call(t, cs, "list_notes", map[string]any{}))["notes"].([]any)
	if len(notes) != 1 || notes[0].(map[string]any)["path"] != "Area/idea.md" || notes[0].(map[string]any)["author"] != "hermes" {
		t.Fatalf("notes = %v", notes)
	}
	hits := structured(t, call(t, cs, "search", map[string]any{"query": "pineapple", "limit": 500}))["hits"].([]any)
	if len(hits) != 1 {
		t.Fatalf("hits = %v", hits)
	}
	if err := os.WriteFile(filepath.Join(e.root, "Area", "idea.sync-conflict-20260101-000000-ABC.md"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	cf := structured(t, call(t, cs, "list_conflicts", map[string]any{}))["conflicts"].([]any)
	if len(cf) != 1 || cf[0].(map[string]any)["note_for"] != "Area/idea.md" {
		t.Fatalf("conflicts = %v", cf)
	}
	res := call(t, cs, "move_note", map[string]any{"from": "Area/idea.md", "to": "../out.md", "expected_hash": hash})
	if !res.IsError {
		t.Fatal("expected error")
	}
}

func TestSessionNotUsableWithOtherToken(t *testing.T) {
	e := setup(t)
	post := func(token, session, body string) *http.Response {
		req, _ := http.NewRequest(http.MethodPost, e.url+"/mcp", strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		if session != "" {
			req.Header.Set("Mcp-Session-Id", session)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { resp.Body.Close() })
		return resp
	}
	init := post("tok-hermes", "", `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"t","version":"0"}}}`)
	sid := init.Header.Get("Mcp-Session-Id")
	if init.StatusCode != 200 || sid == "" {
		t.Fatalf("initialize: status %d, session %q", init.StatusCode, sid)
	}
	post("tok-hermes", sid, `{"jsonrpc":"2.0","method":"notifications/initialized"}`)

	call := `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"create_note","arguments":{"title":"Stolen","body":"x","folder":"Inbox"}}}`
	resp := post("tok-claude", sid, call)
	if resp.StatusCode/100 == 2 {
		t.Fatalf("session accepted with another agent's token: status %d", resp.StatusCode)
	}
	if _, err := os.Stat(filepath.Join(e.root, "Inbox", "stolen.md")); err == nil {
		t.Fatal("note was created through a foreign session")
	}
	// Sanity: the owner's own session still works.
	if resp := post("tok-hermes", sid, call); resp.StatusCode != 200 {
		t.Fatalf("owner call failed: %d", resp.StatusCode)
	}
}

func TestRecoverToolTurnsPanicIntoToolError(t *testing.T) {
	h := recoverTool("boom", func(context.Context, *mcp.CallToolRequest, struct{}) (*mcp.CallToolResult, struct{}, error) {
		panic("kaboom")
	})
	_, _, err := h(context.Background(), nil, struct{}{})
	if err == nil || err.Error() != internalError {
		t.Fatalf("err = %v", err)
	}
}

func indexed(c *config.Config) { c.Hindsight = &config.HindsightConfig{URL: "http://h"} }

func TestServerInstructions(t *testing.T) {
	cs := setup(t, indexed).connect(t, "tok-hermes")
	ins := cs.InitializeResult().Instructions
	for _, want := range []string{
		`You write as "hermes"`, "read_note", "expected_hash", "cannot delete", "only when its author is an agent", "properties", "Date or DateTime property",
		"Without a folder or path the call fails", "Memory/ → memory", "Private/ → none", "search",
		"lends a note by setting its author to an agent name", "tell the owner to set the author back",
		"Agents on this server: claude-code, hermes",
		"create_drawing", "Positions are optional", "send only what changes",
		"strokes and images the user drew are kept", "issues", "fix every error",
	} {
		if !strings.Contains(ins, want) {
			t.Errorf("instructions missing %q:\n%s", want, ins)
		}
	}
	if strings.Index(ins, "Memory/") > strings.Index(ins, "Private/") {
		t.Errorf("folder defaults should be sorted:\n%s", ins)
	}
}

func TestCreateInFolder(t *testing.T) {
	cs := setup(t).connect(t, "tok-hermes")
	m := structured(t, call(t, cs, "create_note", map[string]any{"title": "Big Idea", "body": "x", "folder": "Ideas/"}))
	if m["path"] != "Ideas/big-idea.md" {
		t.Fatalf("path = %v", m["path"])
	}
}

func TestCreatePathAndFolderRejected(t *testing.T) {
	cs := setup(t).connect(t, "tok-hermes")
	r := call(t, cs, "create_note", map[string]any{"title": "T", "body": "x", "folder": "Ideas", "path": "Other/t.md"})
	if !r.IsError || !strings.Contains(text(r), "either path or folder") {
		t.Fatalf("want an either-path-or-folder error, got %v %q", r.IsError, text(r))
	}
}

func TestToolDescriptionsCarryRules(t *testing.T) {
	cs := setup(t).connect(t, "tok-hermes")
	res, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	desc := map[string]string{}
	for _, tl := range res.Tools {
		desc[tl.Name] = tl.Description
	}
	checks := map[string][]string{
		"search":         {"before answering"},
		"read_note":      {"hash", "drawing"},
		"create_note":    {"folder", "never overwrites", "properties"},
		"update_note":    {"read_note", "expected_hash", "an agent wrote", "properties"},
		"move_note":      {"read_note", "expected_hash", "an agent wrote"},
		"create_drawing": {"folder", "never overwrites", "positions"},
		"update_drawing": {"read_note", "expected_hash", "send only what changes"},
		"check_drawing":  {"errors", "warnings"},
	}
	for tool, wants := range checks {
		for _, w := range wants {
			if !strings.Contains(strings.ToLower(desc[tool]), strings.ToLower(w)) {
				t.Errorf("%s description missing %q: %q", tool, w, desc[tool])
			}
		}
	}
}

func TestServerInstructionsTextOnly(t *testing.T) {
	noDefaults := func(c *config.Config) { c.FolderDefaults = nil }
	cs := setup(t, noDefaults).connect(t, "tok-hermes")
	ins := cs.InitializeResult().Instructions
	for _, want := range []string{"plain text", "not indexed"} {
		if !strings.Contains(ins, want) {
			t.Errorf("text-only instructions missing %q:\n%s", want, ins)
		}
	}
	for _, bad := range []string{"extracted", "Folder defaults"} {
		if strings.Contains(ins, bad) {
			t.Errorf("text-only instructions should not mention %q:\n%s", bad, ins)
		}
	}
	res, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tl := range res.Tools {
		if tl.Name == "search" && strings.Contains(tl.Description, `"in": "memory"`) {
			t.Errorf("text-only search description suggests memory: %q", tl.Description)
		}
	}
}

func TestNoneIsNotCalledPrivate(t *testing.T) {
	cs := setup(t, indexed).connect(t, "tok-hermes")
	ins := cs.InitializeResult().Instructions
	if !strings.Contains(ins, "can still list and read") {
		t.Errorf("instructions should say none notes stay readable:\n%s", ins)
	}
}

func TestCreateFolderSlashes(t *testing.T) {
	cs := setup(t).connect(t, "tok-hermes")
	m := structured(t, call(t, cs, "create_note", map[string]any{"title": "A", "body": "x", "folder": " Ideas/ "}))
	if m["path"] != "Ideas/a.md" {
		t.Fatalf("path = %v", m["path"])
	}
	r := call(t, cs, "create_note", map[string]any{"title": "B", "body": "x", "folder": "/abs"})
	if !r.IsError || !strings.Contains(text(r), "not allowed") {
		t.Fatalf("leading slash should be refused like path: %v %q", r.IsError, text(r))
	}
}

func TestCreateWithoutFolderRefused(t *testing.T) {
	e := setup(t)
	cs := e.connect(t, "tok-hermes")
	for _, args := range []map[string]any{
		{"title": "Idea", "body": "text"},
		{"title": "Idea", "body": "text", "folder": "   "},
	} {
		res := call(t, cs, "create_note", args)
		if !res.IsError || !strings.Contains(text(res), "choose the folder this note belongs to, or an exact path; ask the user when you cannot tell") {
			t.Errorf("%v: got %v %q", args, res.IsError, text(res))
		}
	}
	if entries, _ := os.ReadDir(e.root); len(entries) != 0 {
		t.Errorf("files written: %v", entries)
	}
}

func drawingArgs() map[string]any {
	return map[string]any{"title": "Flow", "folder": "Excalidraw", "direction": "down", "elements": []any{
		map[string]any{"id": "start", "type": "ellipse", "text": "Start"},
		map[string]any{"id": "work", "type": "rectangle", "text": "Do the work"},
		map[string]any{"type": "arrow", "from": "start", "to": "work", "text": "go"},
	}}
}

func TestCreateDrawing(t *testing.T) {
	e := setup(t)
	m := structured(t, call(t, e.connect(t, "tok-hermes"), "create_drawing", drawingArgs()))
	if m["path"] != "Excalidraw/flow.excalidraw.md" || m["embed"] != "![[flow.excalidraw]]" || m["hash"] == "" {
		t.Fatalf("%v", m)
	}
	if issues, ok := m["issues"].([]any); !ok || len(issues) != 0 {
		t.Fatalf("a clean drawing returns an empty list of issues: %v", m["issues"])
	}
	raw, _ := os.ReadFile(filepath.Join(e.root, "Excalidraw", "flow.excalidraw.md"))
	if !strings.Contains(string(raw), "author: hermes\n") || !strings.Contains(string(raw), "excalidraw-plugin: parsed\n") {
		t.Fatalf("file:\n%s", raw)
	}
}

func TestCheckDrawing(t *testing.T) {
	e := setup(t)
	cs := e.connect(t, "tok-hermes")
	structured(t, call(t, cs, "create_drawing", drawingArgs()))
	m := structured(t, call(t, cs, "check_drawing", map[string]any{"path": "Excalidraw/flow.excalidraw.md"}))
	if issues, ok := m["issues"].([]any); !ok || len(issues) != 0 {
		t.Fatalf("%v", m)
	}
}

func TestDrawingRoundTrip(t *testing.T) {
	e := setup(t)
	cs := e.connect(t, "tok-hermes")
	created := structured(t, call(t, cs, "create_drawing", drawingArgs()))
	path := created["path"].(string)
	r := structured(t, call(t, cs, "read_note", map[string]any{"path": path}))
	var scene struct {
		Elements []map[string]any `json:"elements"`
	}
	if err := json.Unmarshal([]byte(r["content"].(string)), &scene); err != nil || len(scene.Elements) != 3 {
		t.Fatalf("read_note content: %v %q", err, r["content"])
	}
	var start map[string]any
	for _, el := range scene.Elements {
		if el["text"] == "Start" {
			start = el
		}
	}
	if start == nil {
		t.Fatalf("no Start element in %s", r["content"])
	}
	res := call(t, cs, "update_drawing", map[string]any{"path": path, "expected_hash": r["hash"], "elements": []any{
		map[string]any{"id": start["id"], "type": "ellipse", "text": "Begin"}}})
	if res.IsError {
		t.Fatalf("update_drawing: %q", text(res))
	}
	r = structured(t, call(t, cs, "read_note", map[string]any{"path": path}))
	if !strings.Contains(r["content"].(string), `"text":"Begin"`) {
		t.Errorf("after update: %s", r["content"])
	}
	res = call(t, cs, "update_drawing", map[string]any{"path": path, "expected_hash": created["hash"], "elements": []any{}})
	if !res.IsError || text(res) != "drawing changed since you read it; call read_note and try again" {
		t.Fatalf("stale hash: %v %q", res.IsError, text(res))
	}
}

func TestReadNoteOnPluginSavedDrawing(t *testing.T) {
	e := setup(t)
	x, y := 0.0, 0.0
	env, err := excalidraw.Build([]excalidraw.Element{{Type: "rectangle", Text: "Box", X: &x, Y: &y}}, excalidraw.Options{}, excalidraw.NewEnvelope(nil), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := excalidraw.New([]byte("author: claude-code\nexcalidraw-plugin: parsed\ntags: [excalidraw]\n"), env)
	if err := os.MkdirAll(filepath.Join(e.root, "Excalidraw"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(e.root, "Excalidraw", "saved.excalidraw.md"), raw, 0o644); err != nil {
		t.Fatal(err)
	}
	r := structured(t, call(t, e.connect(t, "tok-hermes"), "read_note", map[string]any{"path": "Excalidraw/saved.excalidraw.md"}))
	if r["author"] != "claude-code" || !strings.Contains(r["content"].(string), `"type":"rectangle"`) {
		t.Fatalf("%v", r)
	}
}

func TestDrawingRefusals(t *testing.T) {
	e := setup(t)
	cs := e.connect(t, "tok-hermes")
	os.WriteFile(filepath.Join(e.root, "empty.excalidraw.md"), []byte("---\nauthor: hermes\n---\n\n"), 0o644)
	cases := []struct {
		name, tool string
		args       map[string]any
		want       string
	}{
		{"create_note on a drawing", "create_note", map[string]any{"path": "x.excalidraw.md", "title": "T", "body": "junk"}, "this is a drawing; use create_drawing or update_drawing"},
		{"update_note on a drawing", "update_note", map[string]any{"path": "empty.excalidraw.md", "expected_hash": "x", "body": "junk"}, "this is a drawing; use create_drawing or update_drawing"},
		{"path not a drawing", "create_drawing", map[string]any{"path": "x.md", "elements": []any{}}, "a drawing's path ends in .excalidraw.md and a note's does not"},
		{"path ends in .excalidraw", "create_drawing", map[string]any{"path": "x.excalidraw"}, "only Markdown notes and .excalidraw.md drawings are supported; use a path ending in .md or .excalidraw.md"},
		{"no folder or path", "create_drawing", map[string]any{"title": "T"}, "choose the folder this drawing belongs to, or an exact path; ask the user when you cannot tell"},
		{"bad type", "create_drawing", map[string]any{"folder": "Excalidraw", "elements": []any{map[string]any{"type": "blob"}}}, `unknown type "blob"`},
		{"no section", "read_note", map[string]any{"path": "empty.excalidraw.md"}, "no Excalidraw drawing section"},
		{"update_drawing missing", "update_drawing", map[string]any{"path": "nope.excalidraw.md", "expected_hash": "x", "elements": []any{}}, "no drawing at nope.excalidraw.md; check the path"},
		{"check_drawing missing", "check_drawing", map[string]any{"path": "nope.excalidraw.md"}, "no drawing at nope.excalidraw.md; check the path"},
		{"read_note missing", "read_note", map[string]any{"path": "nope.excalidraw.md"}, "no drawing at nope.excalidraw.md; check the path"},
	}
	for _, c := range cases {
		res := call(t, cs, c.tool, c.args)
		if !res.IsError || !strings.Contains(text(res), c.want) || strings.Contains(text(res), "internal error") {
			t.Errorf("%s: got %v %q", c.name, res.IsError, text(res))
		}
	}
	if entries, _ := os.ReadDir(e.root); len(entries) != 1 { // only empty.excalidraw.md
		t.Errorf("files written: %v", entries)
	}
}

func TestListNotesKind(t *testing.T) {
	e := setup(t)
	cs := e.connect(t, "tok-hermes")
	structured(t, call(t, cs, "create_drawing", drawingArgs()))
	m := structured(t, call(t, cs, "list_notes", map[string]any{"folder": "Excalidraw"}))
	if n := m["notes"].([]any)[0].(map[string]any); n["kind"] != "drawing" || n["title"] != "flow" {
		t.Fatalf("%v", n)
	}
}

func TestUpdatePersonDrawingRefused(t *testing.T) {
	e := setup(t)
	x, y := 0.0, 0.0
	env, err := excalidraw.Build([]excalidraw.Element{{Type: "rectangle", Text: "Box", X: &x, Y: &y}}, excalidraw.Options{}, excalidraw.NewEnvelope(nil), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := excalidraw.New([]byte("author: alice\nexcalidraw-plugin: parsed\ntags: [excalidraw]\n"), env)
	if err := os.MkdirAll(filepath.Join(e.root, "Excalidraw"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(e.root, "Excalidraw", "hers.excalidraw.md"), raw, 0o644); err != nil {
		t.Fatal(err)
	}
	res := call(t, e.connect(t, "tok-hermes"), "update_drawing", map[string]any{"path": "Excalidraw/hers.excalidraw.md", "expected_hash": note.Hash(raw), "elements": []any{}})
	if !res.IsError || !strings.Contains(text(res), "this drawing belongs to a person (author: alice)") || !strings.Contains(text(res), "sets its author to an agent name") {
		t.Fatalf("got %v %q", res.IsError, text(res))
	}
}

func TestCreateDrawingExists(t *testing.T) {
	cs := setup(t).connect(t, "tok-hermes")
	args := map[string]any{"path": "Excalidraw/flow.excalidraw.md", "elements": drawingArgs()["elements"]}
	structured(t, call(t, cs, "create_drawing", args))
	res := call(t, cs, "create_drawing", args)
	if !res.IsError || !strings.Contains(text(res), "a drawing already exists at Excalidraw/flow.excalidraw.md") {
		t.Fatalf("got %v %q", res.IsError, text(res))
	}
}

func TestPropertiesAdvertisedAsObject(t *testing.T) {
	cs := setup(t).connect(t, "tok-hermes")
	tools, _ := cs.ListTools(context.Background(), nil)
	for _, tl := range tools.Tools {
		if tl.Name != "create_note" && tl.Name != "update_note" {
			continue
		}
		p := tl.InputSchema.(map[string]any)["properties"].(map[string]any)["properties"].(map[string]any)
		if p["type"] != "object" {
			t.Errorf("%s: properties schema = %v", tl.Name, p)
		}
	}
}

// The Properties panel lists keys in the file's order, so the server keeps the
// order the caller wrote rather than a map's.
func TestCreateNoteWithPropertiesKeepsCallerOrder(t *testing.T) {
	e := setup(t)
	cs := e.connect(t, "tok-hermes")
	args := json.RawMessage(`{"title":"Edge","body":"b","folder":"Inbox","tags":["t"],"properties":{"type":"service","exposure":"public-edge","urls":["a","b"],"port":8080,"tls":true,"version":"1.2","due":"2026-03-01"}}`)
	structured(t, callRaw(t, cs, "create_note", args))
	raw, _ := os.ReadFile(filepath.Join(e.root, "Inbox", "edge.md"))
	want := "tags:\n  - t\ntype: service\nexposure: public-edge\nurls:\n  - a\n  - b\nport: 8080\ntls: true\nversion: \"1.2\"\ndue: 2026-03-01\n---\n# Edge\n\nb\n"
	if !strings.HasSuffix(string(raw), want) {
		t.Fatalf("got %q", raw)
	}
}

func TestUpdateNoteProperties(t *testing.T) {
	e := setup(t)
	cs := e.connect(t, "tok-hermes")
	path := filepath.Join(e.root, "n.md")
	if err := os.WriteFile(path, []byte("---\nauthor: hermes\ncreated: x\nupdated: x\ntags: []\ntype: old\nkeep: 1\n---\nb\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Omitted: untouched.
	h := structured(t, call(t, cs, "read_note", map[string]any{"path": "n.md"}))["hash"].(string)
	structured(t, call(t, cs, "update_note", map[string]any{"path": "n.md", "expected_hash": h, "body": "b"}))
	if raw, _ := os.ReadFile(path); !strings.Contains(string(raw), "type: old\nkeep: 1\n") {
		t.Fatalf("omitted:\n%s", raw)
	}
	// Replace: unnamed keys go.
	h = structured(t, call(t, cs, "read_note", map[string]any{"path": "n.md"}))["hash"].(string)
	structured(t, call(t, cs, "update_note", map[string]any{"path": "n.md", "expected_hash": h, "body": "b", "properties": map[string]any{"type": "service"}}))
	if raw, _ := os.ReadFile(path); !strings.Contains(string(raw), "type: service\n") || strings.Contains(string(raw), "keep") {
		t.Fatalf("replace:\n%s", raw)
	}
	// Empty: cleared.
	h = structured(t, call(t, cs, "read_note", map[string]any{"path": "n.md"}))["hash"].(string)
	structured(t, call(t, cs, "update_note", map[string]any{"path": "n.md", "expected_hash": h, "body": "b", "properties": map[string]any{}}))
	if raw, _ := os.ReadFile(path); strings.Contains(string(raw), "type") {
		t.Fatalf("clear:\n%s", raw)
	}
	// Append: merged.
	h = structured(t, call(t, cs, "read_note", map[string]any{"path": "n.md"}))["hash"].(string)
	structured(t, call(t, cs, "update_note", map[string]any{"path": "n.md", "expected_hash": h, "body": "more", "append": true, "properties": map[string]any{"tls": true}}))
	if raw, _ := os.ReadFile(path); !strings.Contains(string(raw), "tls: true\n") || !strings.HasSuffix(string(raw), "---\nb\nmore") {
		t.Fatalf("merge:\n%s", raw)
	}
}

func TestPropertyRefusalsAreToolErrors(t *testing.T) {
	e := setup(t)
	cs := e.connect(t, "tok-hermes")
	cases := []struct {
		args map[string]any
		want string
	}{
		{map[string]any{"properties": map[string]any{"tags": "x"}}, `properties cannot set "tags": the server owns author, created, updated, source, tags and hindsight (tags go in the tags argument)`},
		{map[string]any{"properties": map[string]any{"o": map[string]any{"k": 1}}}, `properties cannot set "o": a property is a string, a number, a boolean or a list of strings, not an object`},
		{map[string]any{"properties": map[string]any{"l": []any{"a", 1}}}, `properties cannot set "l": a list of strings, not a list with a number`},
		{map[string]any{"properties": map[string]any{"n": nil}}, `properties cannot set "n": a property is a string, a number, a boolean or a list of strings, not null`},
	}
	for _, c := range cases {
		args := map[string]any{"title": "T", "body": "b", "folder": "Inbox"}
		for k, v := range c.args {
			args[k] = v
		}
		res := call(t, cs, "create_note", args)
		if !res.IsError || !strings.Contains(text(res), c.want) || strings.Contains(text(res), "internal error") {
			t.Errorf("%v: got %v %q", c.args, res.IsError, text(res))
		}
	}
	if entries, _ := os.ReadDir(e.root); len(entries) != 0 {
		t.Errorf("files written: %v", entries)
	}
}

func TestPropertyRefusalOnUpdateWritesNothing(t *testing.T) {
	e := setup(t)
	cs := e.connect(t, "tok-hermes")
	path := filepath.Join(e.root, "n.md")
	if err := os.WriteFile(path, []byte("---\nauthor: hermes\ntags: []\n---\nb\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	h := structured(t, call(t, cs, "read_note", map[string]any{"path": "n.md"}))["hash"].(string)
	res := call(t, cs, "update_note", map[string]any{"path": "n.md", "expected_hash": h, "body": "x", "properties": map[string]any{"author": "me"}})
	if !res.IsError || !strings.Contains(text(res), `properties cannot set "author"`) {
		t.Fatalf("got %v %q", res.IsError, text(res))
	}
	if raw, _ := os.ReadFile(path); string(raw) != "---\nauthor: hermes\ntags: []\n---\nb\n" {
		t.Fatalf("changed:\n%s", raw)
	}
}

func TestPropertyOrderFallsBackToSorted(t *testing.T) {
	got := toProperties(map[string]any{"b": 1.0, "a": 2.0}, nil)
	if len(got) != 2 || got[0].Key != "a" || got[1].Key != "b" {
		t.Fatalf("got %v", got)
	}
	// An order that names a key the object does not have is not the object's.
	if got := toProperties(map[string]any{"a": 2.0}, []string{"b"}); len(got) != 1 || got[0].Key != "a" || got[0].Value != 2.0 {
		t.Fatalf("got %v", got)
	}
	order := propertyOrder(json.RawMessage(`{"path":"n","properties":{"z":1,"a":{"x":1},"b":[1,2]}}`))
	if len(order) != 3 || order[0] != "z" || order[1] != "a" || order[2] != "b" {
		t.Fatalf("order = %v", order)
	}
	if order := propertyOrder(json.RawMessage(`{"body":"properties","tags":["properties"]}`)); order != nil {
		t.Fatalf("a value named properties: %v", order)
	}
	if order := propertyOrder(json.RawMessage(`{"properties":{}}`)); len(order) != 0 {
		t.Fatalf("empty: %v", order)
	}
}

// Hosts approve a read-only tool on their own and warn before a destructive
// one, so the hints have to be true: a write tool marked read-only would be
// silently approved. Every tool is pinned, and one added without an entry
// here fails the test.
func TestToolAnnotations(t *testing.T) {
	want := map[string][4]bool{ // readOnly, destructive, idempotent, openWorld
		"search":         {true, false, true, false},
		"read_note":      {true, false, true, false},
		"list_notes":     {true, false, true, false},
		"check_drawing":  {true, false, true, false},
		"list_conflicts": {true, false, true, false},
		"create_note":    {false, false, true, false},
		"create_drawing": {false, false, true, false},
		"update_note":    {false, true, true, false},
		"update_drawing": {false, true, true, false},
		"move_note":      {false, false, true, false},
	}
	titles := map[string]string{
		"search": "Search notes", "read_note": "Read a note", "list_notes": "List notes",
		"check_drawing": "Check a drawing", "list_conflicts": "List sync conflicts",
		"create_note": "Create a note", "create_drawing": "Create a drawing",
		"update_note": "Update a note", "update_drawing": "Update a drawing", "move_note": "Move or rename a note",
	}
	res, err := setup(t).connect(t, "tok-hermes").ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, tl := range res.Tools {
		h, ok := want[tl.Name]
		if !ok {
			t.Errorf("%s has no entry in the table; annotate it and pin its hints", tl.Name)
			continue
		}
		seen[tl.Name] = true
		a := tl.Annotations
		if a == nil || a.DestructiveHint == nil || a.OpenWorldHint == nil {
			t.Errorf("%s: annotations incomplete on the wire: %+v", tl.Name, a)
			continue
		}
		if got := [4]bool{a.ReadOnlyHint, *a.DestructiveHint, a.IdempotentHint, *a.OpenWorldHint}; got != h {
			t.Errorf("%s: hints %v, want %v", tl.Name, got, h)
		}
		if a.Title != titles[tl.Name] {
			t.Errorf("%s: title %q, want %q", tl.Name, a.Title, titles[tl.Name])
		}
	}
	for name := range want {
		if !seen[name] {
			t.Errorf("%s is in the table but not served", name)
		}
	}
}
