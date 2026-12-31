// Package server exposes the vault to agents over MCP. An agent's identity
// comes only from its Bearer token; tool inputs never carry an author.
package server

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"path"
	"runtime/debug"
	"sort"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/TonyHeadband/obsight-mcp/internal/config"
	"github.com/TonyHeadband/obsight-mcp/internal/excalidraw"
	"github.com/TonyHeadband/obsight-mcp/internal/note"
	"github.com/TonyHeadband/obsight-mcp/internal/search"
	"github.com/TonyHeadband/obsight-mcp/internal/vault"
)

const (
	maxLimit      = 50
	defaultSource = "mcp"
	internalError = "internal error; see server logs"
	// Idle sessions are closed after this long; the SDK default is never.
	sessionTimeout = 30 * time.Minute
)

// Version is reported to MCP clients; main sets it from the build.
var Version = "dev"

type credential struct {
	digest [sha256.Size]byte
	author string
}

type app struct {
	v      *vault.Vault
	s      *search.Searcher
	now    func() time.Time
	author string
}

// New returns the HTTP handler for /mcp and /healthz.
func New(cfg *config.Config, v *vault.Vault, s *search.Searcher, now func() time.Time) http.Handler {
	names := agentNames(cfg.Agents)
	v.AgentNames = names
	var creds []credential
	// One MCP server and session table per author, so a session id issued to
	// one agent is meaningless to another.
	handlers := map[string]http.Handler{}
	for token, author := range cfg.Agents {
		creds = append(creds, credential{digest: sha256.Sum256([]byte(token)), author: author})
		if _, ok := handlers[author]; ok {
			continue
		}
		srv := newMCPServer(&app{v: v, s: s, now: now, author: author}, instructions(author, names, cfg.FolderDefaults, cfg.Hindsight != nil), cfg.Hindsight != nil)
		handlers[author] = mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return srv }, &mcp.StreamableHTTPOptions{SessionTimeout: sessionTimeout})
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = w.Write([]byte("ok"))
	})
	mux.HandleFunc("/mcp", func(w http.ResponseWriter, r *http.Request) {
		author, ok := authenticate(creds, r.Header.Get("Authorization"))
		if !ok {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		handlers[author].ServeHTTP(w, r)
	})
	return mux
}

// authenticate compares against every configured token so timing does not
// reveal which one matched or how much of it was right.
func authenticate(creds []credential, header string) (string, bool) {
	const prefix = "Bearer "
	if len(header) < len(prefix) || !strings.EqualFold(header[:len(prefix)], prefix) {
		return "", false
	}
	got := sha256.Sum256([]byte(strings.TrimSpace(header[len(prefix):])))
	author, found := "", 0
	for _, c := range creds {
		if subtle.ConstantTimeCompare(got[:], c.digest[:]) == 1 {
			author, found = c.author, 1
		}
	}
	return author, found == 1
}

// agentNames lists the author names the config gives its agents.
func agentNames(agents map[string]string) map[string]bool {
	names := make(map[string]bool, len(agents))
	for _, name := range agents {
		names[name] = true
	}
	return names
}

type searchIn struct {
	Query  string   `json:"query" jsonschema:"what to look for"`
	In     string   `json:"in,omitempty" jsonschema:"knowledge, memory or both (default both)"`
	Tags   []string `json:"tags,omitempty" jsonschema:"only notes carrying all of these tags"`
	Author string   `json:"author,omitempty" jsonschema:"only notes written by this author"`
	Limit  int      `json:"limit,omitempty" jsonschema:"maximum hits per kind (default 10, at most 50)"`
}

type hitOut struct {
	Kind string   `json:"kind"`
	Path string   `json:"path"`
	Text string   `json:"text"`
	Tags []string `json:"tags"`
}

type searchOut struct {
	Hits []hitOut `json:"hits"`
}

type readIn struct {
	Path string `json:"path" jsonschema:"vault-relative path of the note"`
}

type readOut struct {
	Path    string `json:"path"`
	Content string `json:"content" jsonschema:"the full raw text of the note, front matter included"`
	Hash    string `json:"hash" jsonschema:"pass this as expected_hash when updating or moving"`
	Author  string `json:"author" jsonschema:"who wrote the note; human when it has no author"`
}

type listIn struct {
	Folder string `json:"folder,omitempty" jsonschema:"vault-relative folder; empty lists the whole vault"`
}

type entryOut struct {
	Path    string `json:"path"`
	Title   string `json:"title"`
	Author  string `json:"author"`
	Kind    string `json:"kind" jsonschema:"note or drawing"`
	Updated string `json:"updated" jsonschema:"RFC 3339 modification time"`
}

type listOut struct {
	Notes []entryOut `json:"notes"`
}

type createIn struct {
	Title      string         `json:"title" jsonschema:"note title; becomes the first heading"`
	Body       string         `json:"body" jsonschema:"Markdown body"`
	Folder     string         `json:"folder,omitempty" jsonschema:"vault-relative folder for the note, e.g. Projects/Garden; the file name is a slug of the title. Required unless path is given"`
	Path       string         `json:"path,omitempty" jsonschema:"exact vault-relative .md path, e.g. Projects/garden-plan.md. Required unless folder is given"`
	Tags       []string       `json:"tags,omitempty"`
	Hindsight  string         `json:"hindsight,omitempty" jsonschema:"knowledge, memory or none; defaults by folder"`
	Source     string         `json:"source,omitempty" jsonschema:"where the content came from (default mcp)"`
	Properties map[string]any `json:"properties,omitempty" jsonschema:"front matter properties for Obsidian's Properties panel, Bases and Dataview, e.g. {\"type\":\"service\",\"due\":\"2026-03-01\"}; each value is a string, a number, a boolean or a list of strings, and a string in date form (2026-01-02, or with a time) is a date property. Prefer them to inline key:: value fields in the body"`
}

type createOut struct {
	Path string `json:"path"`
	Hash string `json:"hash"`
}

type updateIn struct {
	Path         string         `json:"path"`
	ExpectedHash string         `json:"expected_hash" jsonschema:"the hash from read_note"`
	Body         string         `json:"body" jsonschema:"new body, or text to add when append is true"`
	Append       bool           `json:"append,omitempty" jsonschema:"add the body after the existing text instead of replacing it"`
	Properties   map[string]any `json:"properties,omitempty" jsonschema:"the note's front matter properties, each a string, a number, a boolean or a list of strings (a string in date form is a date property): omitted leaves them as they are, an empty object clears them, without append they replace the note's, with append they merge into them"`
}

type updateOut struct {
	Hash string `json:"hash"`
}

type moveIn struct {
	From         string `json:"from"`
	To           string `json:"to"`
	ExpectedHash string `json:"expected_hash" jsonschema:"the hash from read_note"`
}

type moveOut struct {
	Path string `json:"path"`
}

type createDrawingIn struct {
	Folder    string               `json:"folder,omitempty" jsonschema:"vault-relative folder for the drawing, e.g. Excalidraw; the file name is a slug of the title with .excalidraw.md as its ending. Required unless path is given"`
	Path      string               `json:"path,omitempty" jsonschema:"exact vault-relative .excalidraw.md path, e.g. Excalidraw/flow.excalidraw.md. Required unless folder is given"`
	Title     string               `json:"title,omitempty" jsonschema:"drawing title; the file name is a slug of it"`
	Direction string               `json:"direction,omitempty" jsonschema:"layout direction for new elements without a position: right (default) or down"`
	Elements  []excalidraw.Element `json:"elements,omitempty" jsonschema:"the elements of the drawing"`
	Tags      []string             `json:"tags,omitempty" jsonschema:"extra tags beside excalidraw"`
	Hindsight string               `json:"hindsight,omitempty" jsonschema:"knowledge, memory or none; defaults by folder"`
	Source    string               `json:"source,omitempty" jsonschema:"where the content came from (default mcp)"`
}

type drawingOut struct {
	Path   string             `json:"path"`
	Hash   string             `json:"hash"`
	Embed  string             `json:"embed" jsonschema:"the ![[name.excalidraw]] link that shows the drawing in a note"`
	Issues []excalidraw.Issue `json:"issues" jsonschema:"layout issues of the scene written; fix every error"`
}

type updateDrawingIn struct {
	Path         string               `json:"path" jsonschema:"vault-relative path of the drawing"`
	ExpectedHash string               `json:"expected_hash" jsonschema:"the hash from read_note"`
	// Elements is required: in replace mode an omitted list would wipe every
	// vocabulary element of the drawing; an explicit [] is the deliberate act,
	// and an append with no elements is not a call (check_drawing is).
	Elements  []excalidraw.Element `json:"elements" jsonschema:"the elements to keep and to change: the id of a stored element changes it, any other id adds one; send back every element you want to keep unless append is true"`
	Direction string               `json:"direction,omitempty" jsonschema:"layout direction for new elements without a position: right (default) or down"`
	Append    bool                 `json:"append,omitempty" jsonschema:"keep the stored elements you do not send instead of removing them"`
}

// drawingUpdateOut is update_drawing's output: updateOut with the issues of
// the scene written.
type drawingUpdateOut struct {
	updateOut
	Issues []excalidraw.Issue `json:"issues" jsonschema:"layout issues of the scene written; fix every error"`
}

type drawingIn struct {
	Path string `json:"path" jsonschema:"vault-relative path of the drawing"`
}

type issuesOut struct {
	Issues []excalidraw.Issue `json:"issues" jsonschema:"layout issues of the drawing; fix every error"`
}

type conflictOut struct {
	Path    string `json:"path"`
	NoteFor string `json:"note_for" jsonschema:"the note this conflict copy belongs to"`
}

type conflictsOut struct {
	Conflicts []conflictOut `json:"conflicts"`
}

// hints is a tool's annotations: what a host reads to approve a read-only
// tool on its own and to warn before a destructive one, so they have to be
// true. Every call is idempotent: nothing overwrites, and a stale hash refuses
// a repeat, so a retry never applies a change twice. Every tool acts on the
// vault alone, so no tool is open-world. DestructiveHint and OpenWorldHint are
// pointers with omitempty in the SDK, and OpenAI's directory wants all four
// hints as booleans, so they are set here rather than left to each tool.
func hints(title string, readOnly, destructive bool) *mcp.ToolAnnotations {
	closed := false
	return &mcp.ToolAnnotations{
		Title: title, ReadOnlyHint: readOnly, DestructiveHint: &destructive, IdempotentHint: true, OpenWorldHint: &closed,
	}
}

func newMCPServer(a *app, instructions string, indexed bool) *mcp.Server {
	searchDesc := "Search the notes as plain text (this vault is not indexed). " +
		"Use it before answering questions about the user's ideas, plans, projects or notes, and cite the paths you used. " +
		`Example: {"query": "garden irrigation plan"}.`
	if indexed {
		searchDesc = "Search the vault by meaning. " +
			"Use it before answering questions about the user's ideas, plans, projects or notes, and cite the paths you used. " +
			`Example: {"query": "garden irrigation plan"}; add "in": "memory" for extracted facts only.`
	}
	srv := mcp.NewServer(&mcp.Implementation{Name: "obsight-mcp", Version: Version}, &mcp.ServerOptions{Instructions: instructions})
	mcp.AddTool(srv, &mcp.Tool{Name: "search", Annotations: hints("Search notes", true, false), Description: searchDesc}, recoverTool("search", a.search))
	mcp.AddTool(srv, &mcp.Tool{Name: "read_note", Annotations: hints("Read a note", true, false), Description: "Read a note's full text, its author, and the hash you must pass as expected_hash to update_note or move_note. " +
		"For a drawing, content is its elements. " +
		`Example: {"path": "Projects/garden-plan.md"}.`}, recoverTool("read", a.read))
	mcp.AddTool(srv, &mcp.Tool{Name: "list_notes", Annotations: hints("List notes", true, false), Description: "List notes (path, title, author, updated), optionally under one folder, sub-folders included. " +
		`Example: {"folder": "Projects"}.`}, recoverTool("list", a.list))
	mcp.AddTool(srv, &mcp.Tool{Name: "create_note", Annotations: hints("Create a note", false, false), Description: "Create a new note written by you; the server sets author and timestamps. Pass folder or path; without either the call fails. " +
		"It never overwrites: if the path exists, pick another title or path. " +
		"Pass properties for structured fields (type, status, urls): Obsidian shows them in its Properties panel and Dataview and Bases can filter on them, where inline key:: value fields in the body stay plain text. A string in date form, like \"2026-03-01\", becomes a Date property. " +
		`Example: {"title": "Garden irrigation", "body": "Drip lines on a timer...", "folder": "Projects/Garden", "tags": ["garden"], "properties": {"type": "project", "status": "active"}}.`}, recoverTool("create", a.create))
	mcp.AddTool(srv, &mcp.Tool{Name: "update_note", Annotations: hints("Update a note", false, true), Description: "Replace the body of, or append to, a note. Edits only notes an agent wrote; " +
		"call read_note first and pass its hash as expected_hash. If the note changed since, read it again and retry. " +
		"properties sets the note's front matter fields: omitted leaves them as they are; without append they replace the note's properties, an empty object clearing them; with append they merge into them. " +
		`Example: {"path": "Projects/garden-plan.md", "expected_hash": "<hash from read_note>", "body": "More detail.", "append": true, "properties": {"status": "live"}}.`}, recoverTool("update", a.update))
	mcp.AddTool(srv, &mcp.Tool{Name: "move_note", Annotations: hints("Move or rename a note", false, false), Description: "Move or rename a note an agent wrote. Call read_note first and pass its hash as expected_hash; " +
		"never overwrites an existing note. " +
		`Example: {"from": "Projects/garden-plan.md", "to": "Archive/garden-plan.md", "expected_hash": "<hash>"}.`}, recoverTool("move", a.move))
	createDrawingDesc := "Create an Excalidraw drawing the user opens in Obsidian. " +
		"Elements: rectangles, ellipses, diamonds with text, text, arrows and lines. " +
		"Positions are optional: elements without x and y follow the arrows. " +
		"The name you give a text element is not the id read_note reports back: the plugin requires 8-character text ids. " +
		"Pass folder or path (ending in .excalidraw.md). Never overwrites. " +
		`Example: {"title": "Flow", "folder": "Excalidraw", "direction": "down", "elements": [{"id": "start", "type": "ellipse", "text": "Start"}, {"id": "work", "type": "rectangle", "text": "Do the work"}, {"type": "arrow", "from": "start", "to": "work", "text": "go"}]}.`
	mcp.AddTool(srv, &mcp.Tool{Name: "create_drawing", Annotations: hints("Create a drawing", false, false), Description: createDrawingDesc}, recoverTool("create_drawing", a.createDrawing))
	updateDrawingDesc := "Change a drawing an agent wrote. " +
		"Call read_note first and pass its hash as expected_hash. " +
		"Send only what changes: an element's id keeps everything you do not mention. " +
		"Without append, elements you do not send are removed. " +
		"In replace mode an arrow that names a stored element the request does not send back loses that end. " +
		`Example: {"path": "Excalidraw/flow.excalidraw.md", "expected_hash": "<hash from read_note>", "elements": [{"id": "work", "text": "Do the work today"}], "append": true}.`
	mcp.AddTool(srv, &mcp.Tool{Name: "update_drawing", Annotations: hints("Update a drawing", false, true), Description: updateDrawingDesc}, recoverTool("update_drawing", a.updateDrawing))
	checkDrawingDesc := "Report the layout issues of a drawing: errors (a label outside its shape, an arrow through a shape, a broken word) and warnings (detours, overlaps, a diagram too wide). " +
		"Fix every error before finishing a drawing. " +
		`Example: {"path": "Excalidraw/flow.excalidraw.md"}.`
	mcp.AddTool(srv, &mcp.Tool{Name: "check_drawing", Annotations: hints("Check a drawing", true, false), Description: checkDrawingDesc}, recoverTool("check_drawing", a.checkDrawing))
	mcp.AddTool(srv, &mcp.Tool{Name: "list_conflicts", Annotations: hints("List sync conflicts", true, false), Description: "List sync conflict copies (two devices edited a note at once) and the note each belongs to. " +
		"Tell the user about them; you cannot resolve them."}, recoverTool("conflicts", a.conflicts))
	return srv
}

// recoverTool keeps a panic in one tool from killing the whole server: the
// SDK does not recover handler panics.
func recoverTool[In, Out any](name string, h mcp.ToolHandlerFor[In, Out]) mcp.ToolHandlerFor[In, Out] {
	return func(ctx context.Context, req *mcp.CallToolRequest, in In) (res *mcp.CallToolResult, out Out, err error) {
		defer func() {
			if r := recover(); r != nil {
				slog.Error("tool panicked", "tool", name, "panic", r, "stack", string(debug.Stack()))
				res, err = nil, errors.New(internalError)
			}
		}()
		return h(ctx, req, in)
	}
}

// fail turns an error into a tool-level error result with a plain sentence.
func (a *app) fail(op, p string, err error) error {
	var invalid *excalidraw.ValidationError
	var prop *note.PropertyError
	switch {
	case errors.As(err, &invalid):
		return invalid
	case errors.As(err, &prop):
		return prop
	case errors.Is(err, excalidraw.ErrNoDrawing), errors.Is(err, excalidraw.ErrBrokenDrawing):
		return fmt.Errorf("%s: %w", p, err)
	case errors.Is(err, vault.ErrDrawingPath), errors.Is(err, vault.ErrDrawingName):
		return err
	case errors.Is(err, vault.ErrNotOwner):
		if isDrawingOp(op) {
			return fmt.Errorf("this drawing belongs to a person (author: %s); to let an agent edit it, the owner sets its author to an agent name and sets it back afterwards", a.authorOf(p))
		}
		return fmt.Errorf("this note belongs to a person (author: %s); to let an agent edit it, the owner sets its author to an agent name and sets it back afterwards", a.authorOf(p))
	case errors.Is(err, vault.ErrStale):
		if isDrawingOp(op) {
			return errors.New("drawing changed since you read it; call read_note and try again")
		}
		return errors.New("note changed since you read it; call read_note and try again")
	case errors.Is(err, vault.ErrExists):
		if isDrawingOp(op) {
			return fmt.Errorf("a drawing already exists at %s", p)
		}
		return fmt.Errorf("a note already exists at %s", p)
	case isDrawingOp(op) && errors.Is(err, vault.ErrNotMarkdown):
		return err
	case isPathErr(err):
		return fmt.Errorf("path not allowed: %s", p)
	case errors.Is(err, vault.ErrNoFolder):
		return fmt.Errorf("no folder at %s; check the path", p)
	case errors.Is(err, vault.ErrNotFound), errors.Is(err, fs.ErrNotExist):
		if isDrawingOp(op) {
			return fmt.Errorf("no drawing at %s; check the path", p)
		}
		return fmt.Errorf("no note at %s; check the path", p)
	case errors.Is(err, vault.ErrNoTarget):
		if isDrawingOp(op) {
			return errors.New("choose the folder this drawing belongs to, or an exact path; ask the user when you cannot tell")
		}
		return err
	}
	slog.Error("tool failed", "tool", op, "author", a.author, "err", err)
	return errors.New(internalError)
}

// isDrawingOp reports whether op is one of the drawing tools, whose refusals
// speak of a drawing where the notes' speak of a note.
func isDrawingOp(op string) bool {
	switch op {
	case "read_drawing", "create_drawing", "update_drawing", "check_drawing":
		return true
	}
	return false
}

func (a *app) authorOf(p string) string {
	if n, _, err := a.v.Read(p); err == nil {
		return authorName(n.Author())
	}
	return note.HumanAuthor
}

func authorName(s string) string {
	if s == "" {
		return note.HumanAuthor
	}
	return s
}

func (a *app) search(ctx context.Context, _ *mcp.CallToolRequest, in searchIn) (*mcp.CallToolResult, searchOut, error) {
	if strings.TrimSpace(in.Query) == "" {
		return nil, searchOut{}, errors.New("query is empty; provide the text to search for")
	}
	if in.In != "" && in.In != "knowledge" && in.In != "memory" && in.In != "both" {
		return nil, searchOut{}, fmt.Errorf("unknown search target %q; use knowledge, memory or both", in.In)
	}
	limit := min(in.Limit, maxLimit)
	hits, err := a.s.Search(ctx, search.Query{Text: in.Query, In: in.In, Tags: in.Tags, Author: in.Author, Limit: limit})
	if err != nil {
		slog.Error("search failed", "author", a.author, "err", err)
		// Unwrapped errors are the searcher's own plain sentences; wrapped ones carry backend detail.
		if errors.Unwrap(err) == nil {
			return nil, searchOut{}, err
		}
		return nil, searchOut{}, errors.New(internalError)
	}
	out := searchOut{Hits: make([]hitOut, 0, len(hits))}
	for _, h := range hits {
		tags := h.Tags
		if tags == nil {
			tags = []string{}
		}
		out.Hits = append(out.Hits, hitOut{Kind: h.Kind, Path: h.Path, Text: h.Text, Tags: tags})
	}
	return nil, out, nil
}

func (a *app) read(_ context.Context, _ *mcp.CallToolRequest, in readIn) (*mcp.CallToolResult, readOut, error) {
	if vault.IsDrawing(in.Path) {
		f, hash, err := a.v.ReadDrawing(in.Path)
		if err != nil {
			return nil, readOut{}, a.fail("read_drawing", in.Path, err)
		}
		els := excalidraw.Simplify(f.Envelope())
		if els == nil {
			els = []excalidraw.Element{}
		}
		content, err := json.Marshal(struct {
			Elements []excalidraw.Element `json:"elements"`
		}{els})
		if err != nil {
			return nil, readOut{}, a.fail("read_drawing", in.Path, err)
		}
		return nil, readOut{Path: in.Path, Content: string(content), Hash: hash, Author: authorName(f.Note().Author())}, nil
	}
	n, hash, err := a.v.Read(in.Path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, readOut{}, fmt.Errorf("no note at %s; check the path", in.Path)
		}
		return nil, readOut{}, a.fail("read_note", in.Path, err)
	}
	return nil, readOut{Path: in.Path, Content: string(n.Render()), Hash: hash, Author: authorName(n.Author())}, nil
}

func (a *app) list(_ context.Context, _ *mcp.CallToolRequest, in listIn) (*mcp.CallToolResult, listOut, error) {
	entries, err := a.v.List(in.Folder)
	if err != nil {
		return nil, listOut{}, a.fail("list_notes", in.Folder, err)
	}
	out := listOut{Notes: make([]entryOut, 0, len(entries))}
	for _, e := range entries {
		out.Notes = append(out.Notes, entryOut{Path: e.Path, Title: e.Title, Author: authorName(e.Author), Kind: e.Kind, Updated: e.Updated.UTC().Format(time.RFC3339)})
	}
	return nil, out, nil
}

func (a *app) create(_ context.Context, req *mcp.CallToolRequest, in createIn) (*mcp.CallToolResult, createOut, error) {
	kind := note.Kind(in.Hindsight)
	switch kind {
	case "", note.KindKnowledge, note.KindMemory, note.KindNone:
	default:
		return nil, createOut{}, fmt.Errorf("unknown hindsight value %q; use knowledge, memory or none", in.Hindsight)
	}
	source := in.Source
	if source == "" {
		source = defaultSource
	}
	if in.Path != "" && in.Folder != "" {
		return nil, createOut{}, errors.New("pass either path or folder, not both")
	}
	rel, hash, err := a.v.Create(a.author, vault.CreateInput{
		Path: in.Path, Folder: strings.TrimRight(strings.TrimSpace(in.Folder), "/"), Title: in.Title, Body: in.Body, Source: source, Tags: in.Tags, Hindsight: kind,
		Properties: toProperties(in.Properties, propertyOrder(arguments(req))),
	}, a.now())
	if err != nil {
		if errors.Is(err, vault.ErrExists) && in.Path == "" {
			return nil, createOut{}, errors.New("a note with that title already exists there; pass a different title, folder or path")
		}
		target := in.Path
		if target == "" {
			target = in.Folder
		}
		return nil, createOut{}, a.fail("create_note", target, err)
	}
	return nil, createOut{Path: rel, Hash: hash}, nil
}

func (a *app) createDrawing(_ context.Context, _ *mcp.CallToolRequest, in createDrawingIn) (*mcp.CallToolResult, drawingOut, error) {
	kind := note.Kind(in.Hindsight)
	switch kind {
	case "", note.KindKnowledge, note.KindMemory, note.KindNone:
	default:
		return nil, drawingOut{}, fmt.Errorf("unknown hindsight value %q; use knowledge, memory or none", in.Hindsight)
	}
	source := in.Source
	if source == "" {
		source = defaultSource
	}
	if in.Path != "" && in.Folder != "" {
		return nil, drawingOut{}, errors.New("pass either path or folder, not both")
	}
	p := in.Path
	if p == "" {
		p = in.Folder
	}
	env, err := excalidraw.Build(in.Elements, excalidraw.Options{Direction: in.Direction}, excalidraw.NewEnvelope(nil), a.now())
	if err != nil {
		return nil, drawingOut{}, a.fail("create_drawing", p, err)
	}
	rel, hash, err := a.v.CreateDrawing(a.author, vault.DrawingInput{
		Path: in.Path, Folder: strings.TrimRight(strings.TrimSpace(in.Folder), "/"), Title: in.Title, Source: source, Tags: in.Tags, Hindsight: kind, Env: env,
	}, a.now())
	if err != nil {
		if errors.Is(err, vault.ErrExists) && in.Path == "" {
			return nil, drawingOut{}, errors.New("a drawing with that title already exists there; pass a different title, folder or path")
		}
		return nil, drawingOut{}, a.fail("create_drawing", p, err)
	}
	return nil, drawingOut{Path: rel, Hash: hash, Embed: embedLink(rel), Issues: excalidraw.Check(env)}, nil
}

// embedLink is the ![[name.excalidraw]] link that shows the drawing in a note.
func embedLink(rel string) string {
	return "![[" + strings.TrimSuffix(path.Base(rel), ".excalidraw.md") + ".excalidraw]]"
}

func (a *app) update(_ context.Context, req *mcp.CallToolRequest, in updateIn) (*mcp.CallToolResult, updateOut, error) {
	hash, err := a.v.Update(a.author, in.Path, in.ExpectedHash, in.Body, in.Append, toProperties(in.Properties, propertyOrder(arguments(req))), a.now())
	if err != nil {
		return nil, updateOut{}, a.fail("update_note", in.Path, err)
	}
	return nil, updateOut{Hash: hash}, nil
}

// arguments is a call's raw arguments, or nil without a request.
func arguments(req *mcp.CallToolRequest) json.RawMessage {
	if req == nil || req.Params == nil {
		return nil
	}
	return req.Params.Arguments
}

func (a *app) updateDrawing(_ context.Context, _ *mcp.CallToolRequest, in updateDrawingIn) (*mcp.CallToolResult, drawingUpdateOut, error) {
	var scene excalidraw.Envelope
	hash, err := a.v.UpdateDrawing(a.author, in.Path, in.ExpectedHash, func(f excalidraw.File) (excalidraw.Envelope, error) {
		env, err := excalidraw.Build(in.Elements, excalidraw.Options{Direction: in.Direction, Append: in.Append}, f.Envelope(), a.now())
		if err != nil {
			return excalidraw.Envelope{}, err
		}
		scene = env
		return env, nil
	}, a.now())
	if err != nil {
		return nil, drawingUpdateOut{}, a.fail("update_drawing", in.Path, err)
	}
	return nil, drawingUpdateOut{updateOut: updateOut{Hash: hash}, Issues: excalidraw.Check(scene)}, nil
}

func (a *app) move(_ context.Context, _ *mcp.CallToolRequest, in moveIn) (*mcp.CallToolResult, moveOut, error) {
	if err := a.v.Move(a.author, in.From, in.To, in.ExpectedHash); err != nil {
		p := in.From
		_, srcErr := a.v.Resolve(in.From)
		if errors.Is(err, vault.ErrExists) || (srcErr == nil && isPathErr(err)) {
			p = in.To
		}
		return nil, moveOut{}, a.fail("move_note", p, err)
	}
	return nil, moveOut{Path: in.To}, nil
}

func (a *app) checkDrawing(_ context.Context, _ *mcp.CallToolRequest, in drawingIn) (*mcp.CallToolResult, issuesOut, error) {
	f, _, err := a.v.ReadDrawing(in.Path)
	if err != nil {
		return nil, issuesOut{}, a.fail("check_drawing", in.Path, err)
	}
	return nil, issuesOut{Issues: excalidraw.Check(f.Envelope())}, nil
}

func (a *app) conflicts(_ context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, conflictsOut, error) {
	cs, err := a.v.Conflicts()
	if err != nil {
		return nil, conflictsOut{}, a.fail("list_conflicts", "", err)
	}
	sort.Slice(cs, func(i, j int) bool { return cs[i].Path < cs[j].Path })
	out := conflictsOut{Conflicts: make([]conflictOut, 0, len(cs))}
	for _, c := range cs {
		out.Conflicts = append(out.Conflicts, conflictOut{Path: c.Path, NoteFor: c.NoteFor})
	}
	return nil, out, nil
}

func isPathErr(err error) bool {
	return errors.Is(err, vault.ErrOutside) || errors.Is(err, vault.ErrIgnored) || errors.Is(err, vault.ErrNotMarkdown)
}
