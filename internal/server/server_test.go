package server

import (
	"context"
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
	want := []string{"create_note", "list_conflicts", "list_notes", "move_note", "read_note", "search", "update_note"}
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
	if !res.IsError || !strings.Contains(text(res), "read_note") {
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
		`You write as "hermes"`, "read_note", "expected_hash", "cannot delete", "only when its author is an agent",
		"Without a folder or path the call fails", "Memory/ → memory", "Private/ → none", "search",
		"lends a note by setting its author to an agent name", "tell the owner to set the author back",
		"Agents on this server: claude-code, hermes",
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
		"search":      {"before answering"},
		"read_note":   {"hash"},
		"create_note": {"folder", "never overwrites"},
		"update_note": {"read_note", "expected_hash", "an agent wrote"},
		"move_note":   {"read_note", "expected_hash", "an agent wrote"},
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
