---
title: Agent-owned notes and explicit filing implementation plan
status: building
date: 2026-12-25
spec: ../specs/2026-12-25-ownership-and-filing-design.md
---

# Agent-owned notes and explicit filing Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or
> superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Let every configured agent edit and move agent-written notes, keep all other notes
read-only, and refuse a `create_note` that names neither a folder nor a path.

**Architecture:** The `vault` package decides ownership from a set of agent names instead of the
caller's own name, and stops choosing a folder. The `server` package fills that set from the
config's agent list, maps the new refusal to plain sentences, and sends new instructions on
initialize. No new setting, tool or front matter key.

**Tech Stack:** Go 1.27, `github.com/modelcontextprotocol/go-sdk/mcp`, `go.yaml.in/yaml/v3`.

**Spec:** [docs/specs/2026-12-25-ownership-and-filing-design.md](../specs/2026-12-25-ownership-and-filing-design.md)

## Global Constraints

- Branch `ownership-and-filing` off `main`, in a worktree. Merge when the owner asks; the repo's
  history is linear.
- The author always comes from the Bearer token. No tool takes an author.
- Front matter keys stay exactly `author`, `created`, `updated`, `source`, `hindsight`, `tags`.
  Unknown keys are kept, in order.
- `update_note` and `move_note` still need the hash from `read_note`. `create_note` and `move_note`
  never overwrite. There is no delete.
- No homelab-specific names, hosts or IPs in the repo.
- Refusal copy, fixed by the spec:
  - ownership: `this note belongs to a person (author: X); to let an agent edit it, the owner sets
    its author to an agent name and sets it back afterwards`
  - missing target: `choose the folder this note belongs to, or an exact path; ask the user when
    you cannot tell`
- `OBSIGHT_DEFAULT_FOLDER` goes away. A deployment that still sets it gets no default and no error.
- Nothing is pushed without the owner's word.

## Review Focus

1. An agent name that differs only in case, as a note author: `Hermes` must be refused where
   `hermes` is configured. Pinned in Task 1 (`TestUpdateHumanNote`, case `case`).
2. An agent that later leaves the config: its notes turn read-only. Pinned in Task 1
   (`TestUpdateHumanNote`, case `retired`).
3. A folder of only spaces on `create_note`: refused like a missing one, and no file is written.
   Pinned in Task 3 (`TestCreateNeedsFolderOrPath`, `TestCreateWithoutFolderRefused`).
4. A deployment that still sets `OBSIGHT_DEFAULT_FOLDER`: the config loads with no default. Pinned
   in Task 3 (`TestDefaultFolderEnvIgnored`).
5. A symlink that points at an agent note: still refused, target untouched. Already pinned by
   `TestSymlinkedNoteIsRefused`; Task 1 keeps it green.

---

### Task 1: Ownership by agent names in the vault

**Files:**
- Modify: `internal/vault/vault.go`
- Modify: `internal/vault/write.go`
- Test: `internal/vault/write_test.go`

**Interfaces:**
- Produces: `Vault.AgentNames map[string]bool` and `func (v *Vault) isAgent(name string) bool`.
  `owned()` allows an update or move when both the caller and the note's author are in
  `AgentNames`.

- [ ] **Step 1: Write the failing tests**

Rename the helper `inboxVault` to `testVault` everywhere in `write_test.go` and give it the agent
names:

```go
func testVault(t *testing.T) *Vault {
	t.Helper()
	v, err := New(t.TempDir(), nil, "Inbox")
	if err != nil {
		t.Fatal(err)
	}
	v.AgentNames = map[string]bool{"hermes": true, "claude-code": true}
	return v
}
```

Replace `TestUpdateOtherAgentsNote` with these two tests:

```go
func TestAgentNotesAreSharedByAgents(t *testing.T) {
	v := testVault(t)
	write(t, v, "o.md", "---\nauthor: claude-code\ncreated: x\nupdated: x\ntags: []\n---\nbody\n")
	_, h, _ := v.Read("o.md")
	if _, err := v.Update("hermes", "o.md", h, "new\n", false, testNow); err != nil {
		t.Fatalf("update: %v", err)
	}
	n, h, _ := v.Read("o.md")
	if n.Author() != "claude-code" || string(n.Body) != "new\n" {
		t.Fatalf("author %q body %q", n.Author(), n.Body)
	}
	if err := v.Move("hermes", "o.md", "moved.md", h); err != nil {
		t.Fatalf("move: %v", err)
	}
}

func TestCallerMustBeAnAgent(t *testing.T) {
	v := testVault(t)
	write(t, v, "mine.md", "---\nauthor: alice\n---\nbody\n")
	_, h, _ := v.Read("mine.md")
	if _, err := v.Update("alice", "mine.md", h, "x", false, testNow); !errors.Is(err, ErrNotOwner) {
		t.Fatalf("update err = %v", err)
	}
	if err := v.Move("alice", "mine.md", "yours.md", h); !errors.Is(err, ErrNotOwner) {
		t.Fatalf("move err = %v", err)
	}
	if readFile(t, v, "mine.md") != "---\nauthor: alice\n---\nbody\n" {
		t.Fatal("file changed")
	}
}
```

Add two cases to the map in `TestUpdateHumanNote`:

```go
		"case":    "---\nauthor: Hermes\n---\nbody\n",
		"retired": "---\nauthor: retired-agent\n---\nbody\n",
```

- [ ] **Step 2: Run the tests to verify they fail**

Run: `go test ./internal/vault/ -run 'TestAgentNotesAreSharedByAgents|TestCallerMustBeAnAgent' -v`
Expected: FAIL to compile, `v.AgentNames undefined`.

- [ ] **Step 3: Add the agent-name set and the new rule**

In `internal/vault/vault.go`, add this field to `Vault`:

```go
	// AgentNames holds the names that count as agents. A note whose author is
	// one of them is agent-owned; every other note belongs to a person.
	AgentNames map[string]bool
```

In `internal/vault/write.go`, change `ErrNotOwner` to
`errors.New("this note belongs to a person; agents change only notes an agent wrote")`, add

```go
func (v *Vault) isAgent(name string) bool { return name != "" && v.Agents[name] }
```

and replace the ownership line in `owned()` with
`if !v.isAgent(author) || !v.isAgent(note.Parse(raw).Author()) {`.

- [ ] **Step 4: Run the tests to verify they pass**

Run: `go test ./...`
Expected: PASS in every package. `TestUpdateHumanNote` and `TestSymlinkedNoteIsRefused` stay green.

- [ ] **Step 5: Commit**

Set `status: building` on the spec and this plan first.

```bash
git add internal/vault/vault.go internal/vault/write.go internal/vault/write_test.go docs/specs/2026-12-25-ownership-and-filing-design.md docs/plans/2026-12-25-ownership-and-filing.md
git commit -m "agents share agent-owned notes: ownership follows the configured agent names"
```

---

### Task 2: The server passes the agent names and explains a refusal

**Files:**
- Modify: `internal/server/server.go`
- Modify: `internal/server/instructions.go`
- Test: `internal/server/server_test.go`

**Interfaces:**
- Consumes: `Vault.AgentNames` from Task 1.
- Produces: `func agentNames(agents map[string]string) map[string]bool`, called once in `New`.

- [ ] **Step 1: Write the failing tests**

Replace `TestTwoAgentsIsolated` in `server_test.go`:

```go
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
```

In `TestUpdateHumanNoteRefused`, replace the expected substring with both of these:
`"belongs to a person (author: human)"` and `"sets its author to an agent name"`.

In `TestServerInstructions`, add `"only when its author is an agent"` to the `want` list. In
`TestToolDescriptionsCarryRules`, change the checks to
`"update_note": {"read_note", "expected_hash", "an agent wrote"}` and
`"move_note": {"read_note", "expected_hash", "an agent wrote"}`.

- [ ] **Step 2: Run the tests to verify they fail**

Run: `go test ./internal/server/ -run 'TestAgentsShareAgentNotes|TestUpdateHumanNoteRefused|TestServerInstructions|TestToolDescriptionsCarryRules' -v`
Expected: FAIL. `TestAgentsShareAgentNotes` gets "not written by you (author: hermes)".

- [ ] **Step 3: Wire the names and change the copy**

In `internal/server/server.go`:

```go
// agentNames lists the author names the config gives its agents.
func agentNames(agents map[string]string) map[string]bool {
	names := make(map[string]bool, len(agents))
	for _, name := range agents {
		names[name] = true
	}
	return names
}
```

Call `v.AgentNames = agentNames(cfg.Agents)` at the top of `New`. In `fail()`, make the
`vault.ErrNotOwner` case return the ownership sentence from Global Constraints, with `a.authorOf(p)`
in place of X. Reword the `update_note` description to "Edits only notes an agent wrote" and the
`move_note` description to "Move or rename a note an agent wrote".

In `internal/server/instructions.go`, replace the first rule with:

```text
- You can edit or move a note only when its author is an agent. A note with no author, or with a person's name, belongs to a person and is read-only to you: create a new note or tell the user what you would change.
```

- [ ] **Step 4: Run the tests to verify they pass**

Run: `go test ./...`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add internal/server/server.go internal/server/instructions.go internal/server/server_test.go
git commit -m "server: agent names from the config decide ownership; refusals explain lending"
```

---

### Task 3: No default folder

**Files:**
- Modify: `internal/config/config.go`, `internal/vault/vault.go`, `internal/vault/write.go`
- Modify: `internal/server/server.go`, `internal/server/instructions.go`, `cmd/obsight-mcp/main.go`
- Test: `internal/config/config_test.go`, `internal/vault/vault_test.go`,
  `internal/vault/write_test.go`, `internal/server/server_test.go`,
  `internal/search/search_test.go`, `internal/indexer/indexer_test.go`,
  `cmd/obsight-mcp/serve_test.go`

**Interfaces:**
- Produces: `func New(root string, extraIgnore []string) (*Vault, error)`,
  `vault.ErrNoTarget` (a sentinel whose text is the missing-target sentence), and
  `func instructions(author string, folderDefaults map[string]note.Kind, indexed bool) string`.

- [ ] **Step 1: Write the failing tests**

`internal/vault/write_test.go`:

```go
func TestCreateNeedsFolderOrPath(t *testing.T) {
	v := testVault(t)
	if _, _, err := v.Create("hermes", CreateInput{Title: "Idea"}, testNow); !errors.Is(err, ErrNoTarget) {
		t.Fatalf("err = %v", err)
	}
	if _, _, err := v.Create("hermes", CreateInput{Title: "Idea", Folder: "   "}, testNow); !errors.Is(err, ErrNoTarget) {
		t.Fatalf("whitespace folder: err = %v", err)
	}
}
```

`internal/config/config_test.go`:

```go
func TestDefaultFolderEnvIgnored(t *testing.T) {
	f := newFixture(t, oneAgent)
	f.env["OBSIGHT_DEFAULT_FOLDER"] = "Inbox"
	c, err := f.load()
	if err != nil {
		t.Fatal(err)
	}
	if c.Agents["secret-1"] != "hermes" {
		t.Errorf("agents %v", c.Agents)
	}
}
```

`internal/server/server_test.go`:

```go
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
```

Then update the tests that relied on the default:

- `server_test.go`: add `"folder": "Inbox"` to the `create_note` calls in
  `TestCreateSetsAuthorFromToken`, `TestStaleUpdateRefused` and `TestMoveListSearchConflicts`, and
  `"folder":"Inbox"` to the raw arguments in `TestSessionNotUsableWithOtherToken`. In
  `TestErrorsAreToolResults`, add the same folder to the two `create_note` cases and add the case
  `{"create_note", map[string]any{"title": "a", "body": "t"}, "choose the folder this note belongs to"}`.
  In `TestServerInstructions`, replace `"Inbox/"` with `"Without a folder or path the call fails"`.
  Change `setup` to `vault.New(root, nil)`.
- `write_test.go`: `New(t.TempDir(), nil)` in `testVault`, and `Folder: "Inbox"` in every
  `Create` call in `TestCreateWritesFrontMatter`, `TestCreateSlug`, `TestCreateRefusesExisting`,
  `TestAtomicWrite`, `TestCreateNoClobberOnRace` and `TestTimestampsDropFractionalSeconds` that
  has neither `Path` nor `Folder`.
- `vault_test.go`, `search_test.go` (`newVault`), `indexer_test.go`, `cmd/obsight-mcp/serve_test.go`:
  drop the third argument of `vault.New`.
- `config_test.go`: in `TestLoadDefaults`, test only `c.Listen != ":8080"`.

- [ ] **Step 2: Run the tests to verify they fail**

Run: `go test ./...`
Expected: FAIL to compile (`ErrNoTarget undefined`, too many arguments in calls to `New`).

- [ ] **Step 3: Remove the default**

- `internal/config/config.go`: delete `DefaultFolder` from `Config` and the line that reads
  `OBSIGHT_DEFAULT_FOLDER`.
- `internal/vault/vault.go`: delete the `DefaultFolder` field and the `defaultFolder` parameter of
  `New`.
- `internal/vault/write.go`: add
  `ErrNoTarget = errors.New("choose the folder this note belongs to, or an exact path; ask the user when you cannot tell")`.
  In `Create`, when `in.Path` is empty, return `ErrNoTarget` if `strings.TrimSpace(in.Folder)` is
  empty, and otherwise join that trimmed folder with the slug.
- `cmd/obsight-mcp/main.go`: `vault.New(cfg.VaultDir, cfg.Ignore)`.
- `internal/server/server.go`: drop the `v.DefaultFolder` argument to `instructions`, and add a
  `vault.ErrNoTarget` case to `fail()` that returns `err` as is. Change the `folder` and `path`
  schema texts of `createIn` to say each is required unless the other is given, and start the
  `create_note` description with "Pass folder or path; without either the call fails." Replace
  the `Inbox` examples in the tool descriptions and schemas with `Projects/Garden` and
  `Projects/garden-plan.md`.
- `internal/server/instructions.go`: drop the `defaultFolder` parameter and replace the
  "To save something" line with:

```text
- To save something the user asks you keep ("note this", "save this idea"), call create_note with a clear title and the folder the note belongs to: the project's or topic's folder. Without a folder or path the call fails. When you cannot tell where a note belongs, ask the user once.
```

- [ ] **Step 4: Run the tests to verify they pass**

Run: `go test ./... && go vet ./...`
Expected: PASS, no vet output. Then
Run: `grep -rn 'Inbox\|DEFAULT_FOLDER\|DefaultFolder' --include='*.go' cmd internal | grep -v _test.go`
Expected: no output.

- [ ] **Step 5: Commit**

```bash
git add -A internal cmd
git commit -m "create_note needs a folder or a path: the server no longer files notes in Inbox"
```

---

### Task 4: Lending in the instructions, README and portable skill

**Files:**
- Modify: `internal/server/instructions.go`
- Modify: `README.md`, `skills/obsight/SKILL.md`
- Test: `internal/server/server_test.go`

- [ ] **Step 1: Write the failing test**

In `TestServerInstructions`, add `"lends a note by setting its author to an agent name"` and
`"tell the owner to set the author back"` to the `want` list.

- [ ] **Step 2: Run the test to verify it fails**

Run: `go test ./internal/server/ -run TestServerInstructions -v`
Expected: FAIL, instructions missing "lends a note by setting its author to an agent name".

- [ ] **Step 3: Write the lending rule where agents and people read it**

In `internal/server/instructions.go`, add this line after the ownership rule:

```text
- A person lends a note by setting its author to an agent name. When you finish editing a lent note, tell the owner to set the author back.
```

In `README.md`:

- The feature bullets near the top: ownership now reads "an agent edits or moves notes that any
  configured agent wrote; people's notes are read-only".
- The `author` row of the front matter table: "Who wrote the note. The server sets it from the
  agent's token. A note whose author is not a configured agent belongs to a person."
- Under "Ownership rules": replace the second bullet with "An agent edits or moves only notes whose
  `author` is a configured agent. Notes with no author, a person's name or an unknown name are
  read-only to agents." Add the bullet "A person lends a note by setting its `author` to an agent
  name, and takes it back by restoring their own. Agents cannot change `author`."
- Remove the `OBSIGHT_DEFAULT_FOLDER` row from the environment table.
- In the tools table, say of `create_note` that `folder` or `path` is required.
- Any other `Inbox` example the final grep finds becomes a project folder, without changing what
  the text teaches.

In `skills/obsight/SKILL.md`:

- Line 11 and the section "Change only your own notes" now describe agent-owned notes: edit or
  move a note only when its author is an agent, and tell the user when a lent note is finished.
- The `create_note` example passes `"folder": "Projects/Garden"`, and the sentence after it reads
  "Without either the call fails: pick the folder the note belongs to, and ask the user when you
  cannot tell."

- [ ] **Step 4: Run the tests to verify they pass**

Run: `go test ./...`
Expected: PASS. Then
Run: `grep -n -i 'inbox' README.md skills/obsight/SKILL.md`
Expected: no output.

- [ ] **Step 5: Commit**

```bash
git add internal/server/instructions.go internal/server/server_test.go README.md skills/obsight/SKILL.md
git commit -m "docs: describe lending and explicit filing where agents and people read them"
```

---

### Task 5: Roll out and check the live server

**Files:**
- Modify: `/mnt/storage/Development/proxima-station-apps/services/atlas/obsight-mcp/deployment.yaml`
  (the only clone; nothing under `~/dev`)
- Modify outside git: `~/.claude/skills/obsight/SKILL.md` (installed copy of the portable skill)

- [ ] **Step 1: Confirm the branch**

Run: `go vet ./... && go test ./...`
Expected: PASS.

- [ ] **Step 2: Ask the owner to publish**

Say: "main needs a push and the tag `v0.3.0`; the release workflow builds
`ghcr.io/tonyheadband/obsight-mcp:v0.3.0` from a `v*` tag." Push and tag only on their word:

```bash
git push origin main
git tag -a v0.3.0 -m "v0.3.0"
git push origin v0.3.0
```

- [ ] **Step 3: Wait for the image**

Run: `gh run list --workflow release.yml --limit 3`
Expected: a successful run for the tag.

- [ ] **Step 4: Point the deployment at it**

In the `proxima-station-apps` clone under `/mnt/storage/Development`, change
`image: ghcr.io/tonyheadband/obsight-mcp:v0.2.0` to `v0.3.0`, commit with a message that says why
("obsight-mcp v0.3.0: agent-owned notes, no default folder"), and push on the owner's word. Argo
CD syncs from there; follow the `proxima-homelab` skill if the sync needs a nudge.

- [ ] **Step 5: Check the live server through the `obsight` tools**

In a session opened after the rollout:

- `create_note` with only a title and body returns "choose the folder this note belongs to, or an
  exact path; ask the user when you cannot tell".
- `update_note` on `Inbox/sync-test.md` (written by the owner) returns "belongs to a person".
- `create_note` with `path: "Test/obsight-v030.md"` and `body: "rollout check"` succeeds; tell the
  owner they can delete that note.

- [ ] **Step 6: Refresh the installed skill copy**

Run: `cp /mnt/storage/Development/obsight-mcp/skills/obsight/SKILL.md ~/.claude/skills/obsight/SKILL.md`
Expected: `diff` between the two files prints nothing.

- [ ] **Step 7: Mark the work done**

With Steps 5 and 6 passing, set `status: done` on the spec and this plan and commit:
`docs: mark the ownership and filing spec and plan done`.
