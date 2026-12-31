---
title: Front matter properties implementation plan
status: building
date: 2026-12-31
tracker: OBS-1
spec: ../specs/2026-12-31-frontmatter-properties-design.md
---

# Front matter properties Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or
> superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Let an agent set front matter fields on notes it creates or may edit, through a
`properties` object on `create_note` and `update_note`, written once and byte-stably.

**Architecture:** The `note` package gains ordered properties: validation, removal and merge on its
front matter node tree, and `Marshal`, the encoder `Render` already uses, so create and update write
the same bytes. The `vault` package validates before writing and applies properties beside `updated`
under the ownership rule. The `server` adds the argument to both tools and reads the caller's key
order from the raw arguments, since a decoded map has none.

**Tech Stack:** Go 1.27, `go.yaml.in/yaml/v3`, `github.com/modelcontextprotocol/go-sdk/mcp`.

**Spec:** [docs/specs/2026-12-31-frontmatter-properties-design.md](../specs/2026-12-31-frontmatter-properties-design.md)

## Global Constraints

- On `main` in the checkout, as the owner asked. Push when done; the repo's history is linear.
- The reserved keys are exactly `author`, `created`, `updated`, `source`, `tags`, `hindsight`.
  `tags` goes in the `tags` argument.
- A value is a string, a number, a boolean or a list of strings. A refusal names the key and
  nothing is written.
- Omitted `properties` on `update_note` leaves the note's properties untouched. Without `append`
  the set is replaced; with `append` it is merged. `{}` clears.
- Lists at 2-space indent on create as on update. `read_note` is unchanged.
- No homelab-specific names, hosts or IPs in the repo.
- CI is `go vet ./...` and `go test -race ./...`.

## Review Focus

1. A property whose key looks like another type (`1`, `true`, `2026`): quoted as a key, and the
   same after an update. Pinned in Task 1 (`TestPropertyKeysThatLookLikeTypesStayQuoted`).
2. A trailing comment block in the front matter when the last property is removed or cleared: the
   comment stays at the end. Pinned in Task 1 (`TestDeleteKeepsFootCommentAtEnd`).
3. A caller whose key order the raw scan cannot read (malformed, or a key twice): the properties
   are still written, in a stable order. Pinned in Task 3 (`TestPropertyOrderFallsBackToSorted`).
4. A note Obsidian re-saved with a flow-style list (`urls: [a, b]`) and the agent sends the same
   list back: the first update writes it as a block list, and from then on it is stable. Pinned in
   Task 2 (`TestUpdateRewritesAFlowListOnce`).
5. A property on a person's note: refused by ownership before any property is looked at. Pinned in
   Task 2 (`TestPropertiesOnHumanNoteRefused`).

---

### Task 1: Ordered properties in the note package

**Files:**
- Create: `internal/note/properties.go`
- Modify: `internal/note/note.go`
- Test: `internal/note/properties_test.go`

**Interfaces:**
- Produces:
  - `type Property struct { Key string; Value any }` and `type Properties []Property`.
  - `type PropertyError struct { Key, Reason string }`; `Error()` is
    `properties cannot set %q: %s`.
  - `func Reserved(key string) bool`, true for the six reserved keys.
  - `func (p Properties) Validate() error`: a `*PropertyError` for a reserved or empty key, or a
    value that is not a string, float64, bool or a list of strings; else nil.
  - `func (n *Note) Delete(key string)`: removes key, a no-op when absent.
  - `func (n *Note) SetProperties(props Properties, merge bool)`: a key the note already has keeps
    its place and its comments and a new one goes last; without `merge`, every key that is neither
    reserved nor in `props` is removed first. A whole `float64` is written as an integer.
  - `func Marshal(v any) ([]byte, error)`: YAML at the indent `Render` uses; `Render` calls the
    same encoder.

  After review, Task 1 also carries `TestSetPropertiesReplaceKeepsCommentsOnSurvivingKeys`,
  `TestSetPropertiesWritesWholeNumbersAsIntegers` and `TestValidateRefusesAKeyWithAControlCharacter`:
  the first build deleted every property before re-adding the ones sent, which dropped a person's
  comment on a property, and yaml's `%g` turned `1048576` into `1.048576e+06`.

- [ ] **Step 1: Write the failing tests** in `properties_test.go`:

```go
func TestMarshalIndentsListsLikeRender(t *testing.T) {
	b, err := Marshal(struct{ Tags []string }{[]string{"a", "b"}})
	if err != nil || string(b) != "tags:\n  - a\n  - b\n" {
		t.Fatalf("%q %v", b, err)
	}
}

func TestSetPropertiesReplace(t *testing.T) {
	n := Parse([]byte("---\nauthor: hermes\ntags: []\ntype: old\nkeep: 1\n---\nbody\n"))
	n.SetProperties(Properties{{"type", "service"}, {"urls", []any{"a", "b"}}, {"port", float64(8080)}, {"tls", true}, {"version", "1.2"}}, false)
	want := "---\nauthor: hermes\ntags: []\ntype: service\nurls:\n  - a\n  - b\nport: 8080\ntls: true\nversion: \"1.2\"\n---\nbody\n"
	if got := string(n.Render()); got != want {
		t.Fatalf("got %q\nwant %q", got, want)
	}
}

func TestSetPropertiesMergeKeepsPositionAppendsNew(t *testing.T) {
	n := Parse([]byte("---\nauthor: hermes\ntype: old\n---\nbody\n"))
	n.SetProperties(Properties{{"exposure", "public-edge"}, {"type", "service"}}, true)
	want := "---\nauthor: hermes\ntype: service\nexposure: public-edge\n---\nbody\n"
	if got := string(n.Render()); got != want {
		t.Fatalf("got %q\nwant %q", got, want)
	}
}

func TestSetPropertiesClearKeepsReservedAndFootComment(t *testing.T) {
	n := Parse([]byte("---\nauthor: hermes\ntags: []\ntype: service\n# foot\n---\nbody\n"))
	n.SetProperties(Properties{}, false)
	want := "---\nauthor: hermes\ntags: []\n# foot\n---\nbody\n"
	if got := string(n.Render()); got != want {
		t.Fatalf("got %q\nwant %q", got, want)
	}
}

func TestPropertyKeysThatLookLikeTypesStayQuoted(t *testing.T) {
	n := Parse([]byte("---\nauthor: hermes\n---\n"))
	n.SetProperties(Properties{{"1", "x"}, {"true", "y"}, {"2026", "z"}}, false)
	out := string(n.Render())
	if !strings.Contains(out, "\"1\": x\n\"true\": \"y\"\n\"2026\": \"z\"\n") {
		t.Fatalf("got %q", out)
	}
	if again := string(Parse([]byte(out)).Render()); again != out {
		t.Fatalf("not a fixed point: %q", again)
	}
}

func TestDeleteKeepsFootCommentAtEnd(t *testing.T) {
	n := Parse([]byte("---\nauthor: hermes\ntags: []\ntype: service\n# foot\n---\nbody\n"))
	n.Delete("type")
	want := "---\nauthor: hermes\ntags: []\n# foot\n---\nbody\n"
	if got := string(n.Render()); got != want {
		t.Fatalf("got %q\nwant %q", got, want)
	}
}

func TestValidate(t *testing.T) {
	ok := Properties{{"type", "service"}, {"port", float64(8080)}, {"tls", true}, {"urls", []any{"a"}}, {"aliases", []string{"x"}}}
	if err := ok.Validate(); err != nil {
		t.Fatalf("valid properties refused: %v", err)
	}
	cases := []struct {
		p            Properties
		key, reason  string
	}{
		{Properties{{"tags", "x"}}, "tags", "the server owns"},
		{Properties{{"", "x"}}, "", "empty"},
		{Properties{{"o", map[string]any{"k": 1}}}, "o", "not an object"},
		{Properties{{"n", nil}}, "n", "not null"},
		{Properties{{"l", []any{"a", float64(1)}}}, "l", "list with a number"},
	}
	for _, c := range cases {
		var pe *PropertyError
		if err := c.p.Validate(); !errors.As(err, &pe) || pe.Key != c.key || !strings.Contains(pe.Reason, c.reason) {
			t.Errorf("%v: got %v", c.p, err)
		}
	}
}
```

- [ ] **Step 2: Run to see them fail**: `go test ./internal/note/` — undefined: `Marshal`,
  `Properties`, `PropertyError`, `Reserved`, `Delete`, `SetProperties`.

- [ ] **Step 3: Implement** in `properties.go` and `note.go`. `Render` keeps its behaviour and
  encodes through the function behind `Marshal`. `Validate` describes a bad value as `an object`,
  `null`, or `a list with a number` (a string, a boolean, an object, null). `Delete` carries a
  trailing comment block to the new last key, as `Set` does.

- [ ] **Step 4: Run**: `go test ./internal/note/` passes.

- [ ] **Step 5: Commit**: `note: ordered front matter properties, and one encoder for create and update`

### Task 2: Create and update with properties in the vault

**Files:**
- Modify: `internal/vault/write.go`
- Test: `internal/vault/write_test.go`

**Interfaces:**
- Consumes: Task 1.
- Produces: `CreateInput.Properties note.Properties`;
  `func (v *Vault) Update(author, rel, expectedHash, body string, appendOnly bool, props note.Properties, now time.Time) (string, error)`.

- [ ] **Step 1: Write the failing tests.** Change `TestNoteTagsStayBlockStyle` to expect
  `"\ntags:\n  - a\n  - b\n"`. Add, after the `Update` call sites gain the `props` argument:

```go
func TestCreateWithProperties(t *testing.T) {
	v := testVault(t)
	rel, _, err := v.Create("hermes", CreateInput{Path: "n.md", Body: "b", Tags: []string{"t"}, Properties: note.Properties{
		{"type", "service"}, {"exposure", "public-edge"}, {"urls", []any{"a", "b"}}, {"port", float64(8080)}, {"tls", true},
	}}, testNow)
	if err != nil {
		t.Fatal(err)
	}
	want := "---\nauthor: hermes\ncreated: 2026-12-08T10:30:00+01:00\nupdated: 2026-12-08T10:30:00+01:00\nsource: \"\"\ntags:\n  - t\ntype: service\nexposure: public-edge\nurls:\n  - a\n  - b\nport: 8080\ntls: true\n---\nb\n"
	if got := readFile(t, v, rel); got != want {
		t.Fatalf("got %q\nwant %q", got, want)
	}
}

func TestCreateThenUpdateIsByteStable(t *testing.T) {
	v := testVault(t)
	props := note.Properties{{"type", "service"}, {"urls", []any{"a", "b"}}, {"version", "1.2"}, {"text", "a\nb"}}
	rel, _, err := v.Create("hermes", CreateInput{Path: "n.md", Body: "b", Tags: []string{"t"}, Properties: props}, testNow)
	if err != nil {
		t.Fatal(err)
	}
	rel2, _, err := v.Create("hermes", CreateInput{Path: "m.md", Body: "b", Tags: []string{"t"}, Properties: props}, testNow)
	if err != nil {
		t.Fatal(err)
	}
	_, h, _ := v.Read(rel)
	_, h2, _ := v.Read(rel2)
	with, err := v.Update("hermes", rel, h, "b", false, props, testNow.Add(time.Second))
	if err != nil {
		t.Fatal(err)
	}
	without, err := v.Update("hermes", rel2, h2, "b", false, nil, testNow.Add(time.Second))
	if err != nil {
		t.Fatal(err)
	}
	if with != without || readFile(t, v, rel) != readFile(t, v, rel2) {
		t.Fatalf("with properties:\n%s\nwithout:\n%s", readFile(t, v, rel), readFile(t, v, rel2))
	}
}

func TestUpdateProperties(t *testing.T) {
	start := "---\nauthor: hermes\ntags: []\ntype: old\nkeep: 1\n---\nbody\n"
	// Omitted: untouched.
	v := testVault(t)
	write(t, v, "n.md", start)
	_, h, _ := v.Read("n.md")
	if _, err := v.Update("hermes", "n.md", h, "new\n", false, nil, testNow); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, v, "n.md"); !strings.Contains(got, "type: old\nkeep: 1\n") {
		t.Fatalf("omitted properties changed:\n%s", got)
	}
	// Replace: unnamed keys go.
	write(t, v, "n.md", start)
	_, h, _ = v.Read("n.md")
	if _, err := v.Update("hermes", "n.md", h, "new\n", false, note.Properties{{"type", "service"}}, testNow); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, v, "n.md"); !strings.Contains(got, "type: service\n") || strings.Contains(got, "keep") {
		t.Fatalf("replace:\n%s", got)
	}
	// Append: merged.
	write(t, v, "n.md", start)
	_, h, _ = v.Read("n.md")
	if _, err := v.Update("hermes", "n.md", h, "more", true, note.Properties{{"type", "service"}, {"tls", true}}, testNow); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, v, "n.md"); !strings.Contains(got, "type: service\nkeep: 1\ntls: true\n---\nbody\n\nmore") {
		t.Fatalf("merge:\n%s", got)
	}
	// Empty: cleared.
	write(t, v, "n.md", start)
	_, h, _ = v.Read("n.md")
	if _, err := v.Update("hermes", "n.md", h, "new\n", false, note.Properties{}, testNow); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, v, "n.md"); strings.Contains(got, "type") || strings.Contains(got, "keep") {
		t.Fatalf("clear:\n%s", got)
	}
}

func TestUpdateRewritesAFlowListOnce(t *testing.T) {
	v := testVault(t)
	write(t, v, "n.md", "---\nauthor: hermes\nurls: [a, b]\n---\nb\n")
	_, h, _ := v.Read("n.md")
	if _, err := v.Update("hermes", "n.md", h, "b", false, note.Properties{{"urls", []string{"a", "b"}}}, testNow); err != nil {
		t.Fatal(err)
	}
	first := readFile(t, v, "n.md")
	if !strings.Contains(first, "urls:\n  - a\n  - b\n") {
		t.Fatalf("first:\n%s", first)
	}
	_, h, _ = v.Read("n.md")
	if _, err := v.Update("hermes", "n.md", h, "b", false, note.Properties{{"urls", []string{"a", "b"}}}, testNow.Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	if second := readFile(t, v, "n.md"); second != strings.Replace(first, "10:30:00", "10:30:01", 1) {
		t.Fatalf("second:\n%s", second)
	}
}

func TestPropertyRefusalsWriteNothing(t *testing.T) {
	v := testVault(t)
	var pe *note.PropertyError
	for _, props := range []note.Properties{{"tags", "x"}, {"o", map[string]any{}}, {"", "x"}} {
		if _, _, err := v.Create("hermes", CreateInput{Path: "n.md", Title: "T", Properties: props}, testNow); !errors.As(err, &pe) {
			t.Errorf("create %v: err = %v", props, err)
		}
		if _, err := os.Stat(filepath.Join(v.Root, "n.md")); !os.IsNotExist(err) {
			t.Errorf("create %v wrote a file", props)
		}
	}
	write(t, v, "n.md", ownNote)
	_, h, _ := v.Read("n.md")
	if _, err := v.Update("hermes", "n.md", h, "x", false, note.Properties{{"author", "me"}}, testNow); !errors.As(err, &pe) || pe.Key != "author" {
		t.Errorf("update: err = %v", err)
	}
	if readFile(t, v, "n.md") != ownNote {
		t.Fatal("update wrote")
	}
}

func TestPropertiesOnHumanNoteRefused(t *testing.T) {
	v := testVault(t)
	write(t, v, "n.md", "---\nauthor: alice\ntype: old\n---\nb\n")
	_, h, _ := v.Read("n.md")
	if _, err := v.Update("hermes", "n.md", h, "x", false, note.Properties{{"tags", "x"}}, testNow); !errors.Is(err, ErrNotOwner) {
		t.Fatalf("err = %v", err)
	}
	if readFile(t, v, "n.md") != "---\nauthor: alice\ntype: old\n---\nb\n" {
		t.Fatal("changed")
	}
}
```

- [ ] **Step 2: Run to see them fail**: `go test ./internal/vault/` — `Update` has the wrong
  number of arguments, `CreateInput` has no `Properties`.

- [ ] **Step 3: Implement**. `Create` marshals with `note.Marshal`, parses its own front matter,
  calls `SetProperties(props, false)`, sets the body and renders; it validates `props` before
  `MkdirAll`. `Update` takes `props` after `appendOnly`, validates after `owned()`, and calls
  `SetProperties(props, appendOnly)` when `props` is not nil, after `Set("updated", …)`.

- [ ] **Step 4: Run**: `go test ./internal/vault/` passes, drawings included.

- [ ] **Step 5: Commit**: `vault: properties on create_note and update_note, byte-stable from the first write`

### Task 3: The tools take properties

**Files:**
- Modify: `internal/server/server.go`
- Modify: `internal/server/instructions.go`
- Test: `internal/server/server_test.go`

**Interfaces:**
- Consumes: Task 2.
- Produces: `createIn.Properties map[string]any` and `updateIn.Properties map[string]any`
  (`json:"properties,omitempty"`); `func toProperties(m map[string]any, order []string) note.Properties`;
  `func propertyOrder(args json.RawMessage) []string`. `fail` returns a `*note.PropertyError` as is.

- [ ] **Step 1: Write the failing tests.** Add `"properties"` to the `create_note` and
  `update_note` lines of `TestToolDescriptionsCarryRules` and `"properties"` to
  `TestServerInstructions`. Add:

```go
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

func TestCreateNoteWithPropertiesKeepsCallerOrder(t *testing.T) {
	e := setup(t)
	cs := e.connect(t, "tok-hermes")
	args := json.RawMessage(`{"title":"Edge","body":"b","folder":"Inbox","tags":["t"],"properties":{"type":"service","exposure":"public-edge","urls":["a","b"],"port":8080,"tls":true,"version":"1.2"}}`)
	structured(t, callRaw(t, cs, "create_note", args))
	raw, _ := os.ReadFile(filepath.Join(e.root, "Inbox", "edge.md"))
	want := "tags:\n  - t\ntype: service\nexposure: public-edge\nurls:\n  - a\n  - b\nport: 8080\ntls: true\nversion: \"1.2\"\n---\n# Edge\n\nb\n"
	if !strings.HasSuffix(string(raw), want) {
		t.Fatalf("got %q", raw)
	}
}

func TestUpdateNoteProperties(t *testing.T) {
	e := setup(t)
	cs := e.connect(t, "tok-hermes")
	if err := os.WriteFile(filepath.Join(e.root, "n.md"), []byte("---\nauthor: hermes\ntags: []\ntype: old\nkeep: 1\n---\nb\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	h := structured(t, call(t, cs, "read_note", map[string]any{"path": "n.md"}))["hash"].(string)
	// Replace.
	structured(t, call(t, cs, "update_note", map[string]any{"path": "n.md", "expected_hash": h, "body": "b", "properties": map[string]any{"type": "service"}}))
	raw, _ := os.ReadFile(filepath.Join(e.root, "n.md"))
	if !strings.Contains(string(raw), "type: service\n") || strings.Contains(string(raw), "keep") {
		t.Fatalf("replace: %s", raw)
	}
	// Clear.
	h = structured(t, call(t, cs, "read_note", map[string]any{"path": "n.md"}))["hash"].(string)
	structured(t, call(t, cs, "update_note", map[string]any{"path": "n.md", "expected_hash": h, "body": "b", "properties": map[string]any{}}))
	raw, _ = os.ReadFile(filepath.Join(e.root, "n.md"))
	if strings.Contains(string(raw), "type") {
		t.Fatalf("clear: %s", raw)
	}
	// Merge.
	h = structured(t, call(t, cs, "read_note", map[string]any{"path": "n.md"}))["hash"].(string)
	structured(t, call(t, cs, "update_note", map[string]any{"path": "n.md", "expected_hash": h, "body": "more", "append": true, "properties": map[string]any{"tls": true}}))
	raw, _ = os.ReadFile(filepath.Join(e.root, "n.md"))
	if !strings.Contains(string(raw), "tls: true\n") {
		t.Fatalf("merge: %s", raw)
	}
}

func TestPropertyRefusalsAreToolErrors(t *testing.T) {
	e := setup(t)
	cs := e.connect(t, "tok-hermes")
	cases := []struct {
		tool string
		args map[string]any
		want string
	}{
		{"create_note", map[string]any{"title": "T", "body": "b", "folder": "Inbox", "properties": map[string]any{"tags": "x"}}, `properties cannot set "tags": the server owns`},
		{"create_note", map[string]any{"title": "T", "body": "b", "folder": "Inbox", "properties": map[string]any{"o": map[string]any{"k": 1}}}, `properties cannot set "o": a property is a string, a number, a boolean or a list of strings, not an object`},
		{"create_note", map[string]any{"title": "T", "body": "b", "folder": "Inbox", "properties": map[string]any{"l": []any{"a", 1}}}, `properties cannot set "l": a list of strings, not a list with a number`},
	}
	for _, c := range cases {
		res := call(t, cs, c.tool, c.args)
		if !res.IsError || !strings.Contains(text(res), c.want) || strings.Contains(text(res), "internal error") {
			t.Errorf("%v: got %v %q", c.args, res.IsError, text(res))
		}
	}
	if entries, _ := os.ReadDir(e.root); len(entries) != 0 {
		t.Errorf("files written: %v", entries)
	}
}

func TestPropertyOrderFallsBackToSorted(t *testing.T) {
	got := toProperties(map[string]any{"b": 1.0, "a": 2.0}, nil)
	if len(got) != 2 || got[0].Key != "a" || got[1].Key != "b" {
		t.Fatalf("got %v", got)
	}
	if order := propertyOrder(json.RawMessage(`{"path":"n","properties":{"z":1,"a":2}}`)); len(order) != 2 || order[0] != "z" || order[1] != "a" {
		t.Fatalf("order = %v", order)
	}
	if order := propertyOrder(json.RawMessage(`{"body":"properties"}`)); order != nil {
		t.Fatalf("a value named properties: %v", order)
	}
}

func callRaw(t *testing.T, cs *mcp.ClientSession, name string, args json.RawMessage) *mcp.CallToolResult {
	t.Helper()
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatalf("%s: protocol error: %v", name, err)
	}
	return res
}
```

- [ ] **Step 2: Run to see them fail**: `go test ./internal/server/` — the schema has no
  `properties`, the calls refuse the unknown argument.

- [ ] **Step 3: Implement.** The handlers build `note.Properties` with `toProperties(in.Properties,
  propertyOrder(req.Params.Arguments))`; an absent map stays nil. The descriptions say what
  `properties` is and the replace-or-merge rule. The instructions get a line: for structured fields
  pass `properties`, never inline `key:: value` fields in the body, because Obsidian renders the
  first and not the second.

- [ ] **Step 4: Run**: `go test ./internal/server/` passes.

- [ ] **Step 5: Commit**: `server: create_note and update_note take properties in the caller's order`

### Task 4: Guidance

**Files:**
- Modify: `skills/obsight/SKILL.md`
- Modify: `README.md`

- [ ] **Step 1**: In the skill, add a "Properties" section after "Save what the user asks you to
  keep" with the spec's example and the rules: for structured fields, never inline fields; the
  replace-or-merge rule on update; values a string, number, boolean or list of strings.
- [ ] **Step 2**: In the README, add `properties?` to the `create_note` and `update_note` rows, a
  "Properties" subsection under "Notes and front matter" with the example and the rule that lists
  are written at 2-space indent on create as on update, and mention in "Agent guidance".
- [ ] **Step 3: Commit**: `docs: tell agents to put structured fields in front matter properties`
