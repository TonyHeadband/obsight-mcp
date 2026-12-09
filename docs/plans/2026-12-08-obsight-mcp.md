---
title: obsight-mcp implementation plan
status: building
date: 2026-12-08
spec: ../specs/2026-12-08-obsight-mcp-design.md
---

# obsight-mcp Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or
> superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** One Go binary that serves a Markdown vault to agents over MCP with authorship and ownership rules, and
optionally keeps notes indexed in Hindsight knowledge and memory banks.

**Architecture:** Small internal packages with one job each: `note` (front matter), `vault` (safe file access and
ownership), `hindsight` (HTTP client), `indexer` (watch, classify, reconcile), `search` (combined and fallback),
`server` (MCP tools and token auth), wired in `cmd/obsight-mcp`. The indexer and search depend on a `Backend`
interface so they are tested with a fake; only `hindsight` talks HTTP.

**Tech Stack:** Go (latest stable, ≥ 1.26), `github.com/modelcontextprotocol/go-sdk` (official MCP SDK, streamable
HTTP), `github.com/fsnotify/fsnotify`, `go.yaml.in/yaml/v3`. Standard library for everything else.

**Spec:** [docs/specs/2026-12-08-obsight-mcp-design.md](../specs/2026-12-08-obsight-mcp-design.md)

## Global Constraints

- Module path `github.com/TonyHeadband/obsight-mcp`; MIT; no homelab-specific names, hosts or IPs anywhere.
- Front matter keys exactly: `author`, `created`, `updated`, `source`, `hindsight`, `tags`. Unknown keys are kept, in order.
- `hindsight` values exactly `knowledge` (default) | `memory` | `none`.
- A note with no front matter, unparseable front matter, or no `author` belongs to a human: no agent may edit or move it.
- No delete tool. Agents never write inside `.obsidian/` or ignored paths.
- Writes are atomic: temp file in the same directory, then `os.Rename`.
- Document id in Hindsight = the vault-relative path with `/` separators, URL path-escaped in requests
  (verified against Hindsight 1.3.1: `Inbox%2Fsub%20dir%2Fidea.md` works for GET and DELETE).
- Hindsight is optional: with no `OBSIGHT_HINDSIGHT_URL`, the indexer is off and `search` uses text search.
- Default ignores: `.obsidian/`, `.trash/`, `.stfolder`, `.stversions/`, `*.sync-conflict-*`, `.syncthing.*.tmp`,
  `~syncthing~*.tmp`, and any non-`.md` file.
- Every error returned to an MCP client is a plain sentence that says what to do (e.g. "note changed since you read it;
  read it again").

## Review Focus

1. **Malformed front matter** (bad YAML, unclosed `---`): treated as human-owned, indexed with its raw text, never rewritten.
2. **Paths escaping the vault**: `..`, absolute paths, symlinks pointing outside, writes into `.obsidian/`; all refused.
3. **Bulk arrivals**: Syncthing delivering hundreds of notes at once, or Hindsight down: no crash, no ingest storm,
   failed items stay pending and retry on the next pass.
4. **Byte fidelity**: CRLF line endings, a UTF-8 BOM, a body with no trailing newline, a note that is only front matter;
   `append` and `update` must not alter the bytes they don't own.
5. **Sync temp files and conflict copies** appearing and vanishing in the folder: never indexed, never listed as notes.

---

## File structure

```
cmd/obsight-mcp/main.go            wiring: config → vault → backend → indexer → server
internal/config/config.go          env + YAML config, token files
internal/note/note.go              parse/render front matter, hash
internal/vault/paths.go            resolve + ignore rules
internal/vault/vault.go            read/list/create/update/move/conflicts, ownership
internal/hindsight/client.go       HTTP client for the banks used
internal/indexer/classify.go       which bank a note goes to
internal/indexer/state.go          state file (path → hash, kind)
internal/indexer/indexer.go        reconcile + watch loop
internal/search/search.go          combined search + text fallback
internal/server/server.go          auth middleware, per-author MCP servers, tools
Dockerfile, examples/, .github/workflows/ci.yml
```

Each package has its `_test.go` beside it. Tests use `t.TempDir()` vaults and `httptest` servers; none needs network.

---

### Task 1: Module and `note` package

**Files:**
- Create: `go.mod`, `internal/note/note.go`, `internal/note/note_test.go`, `.github/workflows/ci.yml` (go vet + go test on push/PR)

**Interfaces:**
- Produces:
  - `type Kind string` with `KindKnowledge = "knowledge"`, `KindMemory = "memory"`, `KindNone = "none"`
  - `type Note struct { Raw []byte; Body []byte; HasFrontMatter bool; FrontMatterOK bool; fm *yaml.Node }`
  - `func Parse(raw []byte) Note` (never errors; bad YAML → `FrontMatterOK=false`)
  - `func (n Note) Author() string` ("" when none or unparseable)
  - `func (n Note) Kind() (Kind, bool)` (bool = explicitly set and valid)
  - `func (n Note) Tags() []string`
  - `func (n *Note) Set(key string, value any)` (replaces in place or appends key, keeps others' order)
  - `func (n Note) Render() []byte` (front matter + body; untouched input renders byte-identical)
  - `func Hash(raw []byte) string` (sha256, lowercase hex)

- [ ] **Step 1:** Install Go if missing (`go version` fails on the dev machine: install the latest stable tarball under
  `~/.local/go` and add `~/.local/go/bin` to PATH), then `go mod init github.com/TonyHeadband/obsight-mcp`.
- [ ] **Step 2: Write the failing tests** in `note_test.go`:
  - `TestParseNoFrontMatter`: `Parse([]byte("hello\n"))` → `HasFrontMatter=false`, `Author()==""`, `Kind()==(KindKnowledge,false)`.
  - `TestParseAuthorKindTags`: front matter `author: hermes`, `hindsight: memory`, `tags: [a, b]` → those values, kind explicit.
  - `TestParseBadYAML`: `"---\nauthor: [oops\n---\nbody"` → `HasFrontMatter=true`, `FrontMatterOK=false`, `Author()==""`.
  - `TestParseUnclosed`: `"---\nauthor: x\nbody"` (no closing `---`) → treated as no front matter, `Author()==""`.
  - `TestInvalidKindFallsBack`: `hindsight: bogus` → `(KindKnowledge, false)`.
  - `TestRoundTripByteIdentical`: for inputs with CRLF, a UTF-8 BOM, no trailing newline, front-matter-only, and a
    comment line inside the front matter: `Parse(x).Render()` equals `x`.
  - `TestSetKeepsOrder`: front matter `title`, `author`, `custom: 1`; `Set("updated", "…")` then `Render` → keys in order
    `title, author, custom, updated`, `custom` unchanged.
  - `TestHash`: `Hash([]byte("a"))` == `"ca978112ca1bbdcafac231b39a23dc4da786eff8147c4e72b9807785afee48bb"`.
- [ ] **Step 3:** Run `go test ./internal/note/` → FAIL (undefined).
- [ ] **Step 4: Implement** in `note.go`. Front matter is recognised only when the file starts (after an optional BOM)
  with `---` + newline and has a later line that is exactly `---`. Keep `Raw` and render the original bytes when
  nothing was `Set`; after `Set`, re-encode the front matter with `yaml.Node` (preserving key order) and keep the
  original line-ending style and body bytes.
- [ ] **Step 5:** `go test ./internal/note/` → PASS. `go vet ./...` clean.
- [ ] **Step 6:** Commit `feat(note): front matter parsing with byte-faithful round trip`.

### Task 2: `vault` paths and reads

**Files:**
- Create: `internal/vault/paths.go`, `internal/vault/vault.go`, `internal/vault/vault_test.go`

**Interfaces:**
- Consumes: `note.Parse`, `note.Hash`.
- Produces:
  - `type Vault struct { Root string; Ignore []string; DefaultFolder string }`
  - `func New(root string, extraIgnore []string, defaultFolder string) (*Vault, error)` (root must exist; resolved with `filepath.EvalSymlinks`)
  - `func (v *Vault) Resolve(rel string) (abs string, err error)` → `ErrOutside`, `ErrIgnored`, `ErrNotMarkdown`
  - `func (v *Vault) Ignored(rel string) bool`
  - `type Entry struct { Path, Title, Author string; Updated time.Time }`
  - `func (v *Vault) Read(rel string) (note.Note, string /*hash*/, error)`
  - `func (v *Vault) List(folder string) ([]Entry, error)` (Title = first `# ` heading, else file name without `.md`; Updated = mtime)
  - `func (v *Vault) Walk(fn func(rel string) error) error` (every non-ignored `.md`, `/`-separated rel paths)

- [ ] **Step 1: Write the failing tests:**
  - `TestResolveRejects`: `../x.md`, `/etc/passwd.md`, `a/../../x.md` → `ErrOutside`; `.obsidian/app.md`,
    `x.sync-conflict-20261208-123456-ABC.md`, `.stversions/a.md` → `ErrIgnored`; `a.txt` → `ErrNotMarkdown`.
  - `TestResolveSymlinkOutside`: symlink `link.md` → file outside root; `Resolve("link.md")` → `ErrOutside`.
  - `TestListAndTitles`: three notes (one with `# Heading`, one without, one in `.obsidian/`) → two entries, titles right, authors from front matter.
  - `TestWalkSkipsTempFiles`: `.syncthing.a.md.tmp` and `~syncthing~a.md.tmp` are never visited.
- [ ] **Step 2:** `go test ./internal/vault/` → FAIL.
- [ ] **Step 3: Implement.** `Resolve` cleans the path, rejects absolute and `..`-escaping paths, applies ignore globs on
  each path segment, then, if the file or its parent exists, checks the `EvalSymlinks` result still sits under `Root`.
- [ ] **Step 4:** `go test ./internal/vault/` → PASS.
- [ ] **Step 5:** Commit `feat(vault): safe path resolution, read, list`.

### Task 3: `vault` writes and ownership

**Files:**
- Modify: `internal/vault/vault.go`; Test: `internal/vault/write_test.go`

**Interfaces:**
- Produces:
  - `var ErrExists, ErrNotOwner, ErrStale, ErrNotFound error`
  - `type CreateInput struct { Path, Title, Body, Source string; Tags []string; Hindsight note.Kind }`
  - `func (v *Vault) Create(author string, in CreateInput, now time.Time) (rel string, hash string, err error)`
    (empty `Path` → `DefaultFolder/<slug(Title)>.md`; front matter: author, created, updated, source, hindsight (only if set), tags; body starts with `# Title`)
  - `func (v *Vault) Update(author, rel, expectedHash, body string, appendOnly bool, now time.Time) (hash string, err error)`
  - `func (v *Vault) Move(author, from, to, expectedHash string) error`
  - `type Conflict struct { Path, NoteFor string }`
  - `func (v *Vault) Conflicts() ([]Conflict, error)` (`a.sync-conflict-<date>-<time>-<device>.md` → NoteFor `a.md`)

- [ ] **Step 1: Write the failing tests:**
  - `TestCreateWritesFrontMatter`: `Create("hermes", {Title:"Idea", Body:"text"})` → file `Inbox/idea.md`, `author: hermes`, `created`=`updated`=now (RFC 3339), body `# Idea\n\ntext\n`.
  - `TestCreateRefusesExisting` → `ErrExists`. `TestCreateRefusesObsidianDir` → `ErrIgnored`.
  - `TestUpdateOwnNote`: replace body keeps front matter, bumps `updated` only; `appendOnly` adds `\n` + text after the existing body without changing earlier bytes (CRLF file stays CRLF).
  - `TestUpdateHumanNote`: note without `author`, with `author: anthony`, or with bad YAML → `ErrNotOwner`; file unchanged.
  - `TestUpdateOtherAgentsNote`: `author: claude-code`, caller `hermes` → `ErrNotOwner`.
  - `TestUpdateStaleHash`: change file after reading; update with old hash → `ErrStale`; file keeps the human's text.
  - `TestMoveOwnNote` / `TestMoveRefusesExistingTarget` (`ErrExists`) / `TestMoveHumanNote` (`ErrNotOwner`).
  - `TestAtomicWrite`: after `Create`/`Update`, no `*.tmp` files remain in the folder.
  - `TestConflicts`: a conflict copy is listed with its `NoteFor`.
- [ ] **Step 2:** `go test ./internal/vault/` → FAIL.
- [ ] **Step 3: Implement.** Owner check = `Parse(raw).Author() == author` (empty never matches). Hash check before
  writing; write via `os.CreateTemp(dir, ".obsight-*.tmp")` (pattern added to ignores) + `Sync` + `Rename`; keep the
  original file mode. `Move` creates missing parent folders and uses `os.Rename`.
- [ ] **Step 4:** `go test ./internal/vault/` → PASS.
- [ ] **Step 5:** Commit `feat(vault): atomic writes with authorship and stale-read protection`.

### Task 4: `config`

**Files:**
- Create: `internal/config/config.go`, `internal/config/config_test.go`, `examples/config.yaml`

**Interfaces:**
- Produces:
  - `type Config struct { VaultDir, Listen, StateFile, DefaultFolder string; Hindsight *HindsightConfig; Agents map[string]string /*token→author*/; FolderDefaults map[string]note.Kind; Ignore []string }`
  - `type HindsightConfig struct { URL, APIKey, KnowledgeBank, MemoryBank string }`
  - `func Load(getenv func(string) string) (*Config, error)`

Environment: `OBSIGHT_VAULT_DIR` (required), `OBSIGHT_LISTEN` (default `:8080`), `OBSIGHT_CONFIG` (YAML path, required),
`OBSIGHT_STATE_FILE` (default `$XDG_STATE_HOME/obsight-mcp/state.json`, never inside the vault),
`OBSIGHT_DEFAULT_FOLDER` (default `Inbox`), `OBSIGHT_HINDSIGHT_URL`, `OBSIGHT_HINDSIGHT_API_KEY` or
`OBSIGHT_HINDSIGHT_API_KEY_FILE`, `OBSIGHT_KNOWLEDGE_BANK` (default `obsight`), `OBSIGHT_MEMORY_BANK` (default `obsight-memory`).

YAML:
```yaml
agents:
  - name: hermes
    token_file: /run/secrets/hermes-token   # or token: "…" for local testing
folder_defaults:
  Memory: memory
  Private: none
ignore: ["Templates/"]
```

- [ ] **Step 1: Write the failing tests:** `TestLoadDefaults`; `TestTokenFromFileTrimmed` (trailing newline stripped);
  `TestDuplicateTokenRejected`; `TestEmptyTokenRejected`; `TestStateFileInsideVaultRejected`;
  `TestHindsightOffWithoutURL` (`Hindsight == nil`); `TestBadFolderDefaultKind` (`Memory: memories` → error naming the key).
- [ ] **Step 2:** FAIL. **Step 3:** implement. **Step 4:** PASS.
- [ ] **Step 5:** Commit `feat(config): env and YAML configuration`.

### Task 5: `hindsight` client

**Files:**
- Create: `internal/hindsight/client.go`, `internal/hindsight/client_test.go`

**Interfaces:**
- Produces (all methods take `ctx context.Context` first):
  - `type Client struct{…}`; `func New(baseURL, apiKey string, hc *http.Client) *Client`
  - `EnsureKnowledgeBank(ctx, bank) error` — `GET /v1/default/knowledge-banks/{bank}`; on 404 `POST /v1/default/knowledge-banks` `{"bank_id":bank}`
  - `EnsureMemoryBank(ctx, bank) error` — `PUT /v1/default/banks/{bank}` `{}`
  - `Ingest(ctx, bank string, docs []Doc) error` — `POST /v1/default/knowledge-banks/{bank}/ingest` `{"items":[{"document_id","text","filename","tags"}],"async":true}`
  - `DeleteKnowledge(ctx, bank, docID) error` — `DELETE /v1/default/knowledge-banks/{bank}/documents/{docID}`; 404 = success
  - `Retain(ctx, bank string, docs []Doc) error` — `POST /v1/default/banks/{bank}/memories` `{"items":[{"content","document_id","tags","update_mode":"replace"}],"async":true}`
  - `DeleteMemory(ctx, bank, docID) error` — `DELETE /v1/default/banks/{bank}/documents/{docID}`; 404 = success
  - `SearchKnowledge(ctx, bank, query string, tags []string, maxTokens int) ([]Hit, error)` — `POST …/knowledge-banks/{bank}/search` `{"query","tags","tags_match":"all_strict" when tags set,"max_tokens"}`
  - `Recall(ctx, bank, query string, tags []string, maxTokens int) ([]Hit, error)` — `POST /v1/default/banks/{bank}/memories/recall`
  - `type Doc struct { ID, Text string; Tags []string }`
  - `type Hit struct { Kind string /*"knowledge"|"memory"*/; Path, Text string; Tags []string }` (Path = `document_id`)
  - `type Backend interface` with exactly the eight methods above (used by indexer and search).

- [ ] **Step 1: Write the failing tests** against an `httptest.Server` that records requests:
  - `TestAuthHeader`: every request has `Authorization: Bearer <key>`.
  - `TestDocIDEscaped`: `DeleteKnowledge(ctx,"kb","Inbox/sub dir/idea.md")` requests raw path
    `/v1/default/knowledge-banks/kb/documents/Inbox%2Fsub%20dir%2Fidea.md` (assert on `r.URL.RawPath` / `RequestURI`).
  - `TestDelete404IsSuccess`.
  - `TestIngestBody` / `TestRetainBody`: JSON bodies match the shapes above.
  - `TestSearchAndRecallMapHits`: canned responses (`results[].document_id/text/tags`) → `Hit`s with the right `Kind`.
  - `TestErrorIncludesStatusAndDetail`: a 401 `{"detail":"Invalid API key"}` → error text contains `401` and `Invalid API key`.
- [ ] **Step 2:** FAIL. **Step 3:** implement with `url.PathEscape` for ids and bank names, `http.NewRequestWithContext`, 30 s default timeout.
- [ ] **Step 4:** PASS. **Step 5:** Commit `feat(hindsight): client for knowledge and memory banks`.

### Task 6: `indexer`

**Files:**
- Create: `internal/indexer/classify.go`, `internal/indexer/state.go`, `internal/indexer/indexer.go`, tests beside each

**Interfaces:**
- Consumes: `vault.Vault` (`Walk`, `Read`, `Ignored`), `note.Note.Kind/Author/Tags`, `hindsight.Backend`, `config.Config`.
- Produces:
  - `func Classify(rel string, n note.Note, folderDefaults map[string]note.Kind) note.Kind` (explicit front matter > longest matching folder prefix > `knowledge`)
  - `type State struct { Docs map[string]Entry }`, `type Entry struct { Hash string; Kind note.Kind }`;
    `func LoadState(path string) (*State, error)` (missing file → empty), `func (s *State) Save(path string) error` (atomic)
  - `type Indexer struct{…}`; `func New(v *vault.Vault, b hindsight.Backend, cfg *config.Config, statePath string, log *slog.Logger) *Indexer`
  - `func (ix *Indexer) Reconcile(ctx) error` — one full pass
  - `func (ix *Indexer) Run(ctx) error` — `Reconcile`, then watch with fsnotify (recursive: add new dirs as they appear), debounce 2 s per path, re-run `Reconcile` every 10 min as a safety net
  - Tags sent: `author:<author or "human">`, `folder:<top folder or "/">`, plus the note's `tags`.

Per path, one `syncPath(ctx, rel)` decides, comparing the file with the state entry:

| File | State | Action |
|---|---|---|
| missing | present | delete from `Entry.Kind`'s bank; drop entry |
| kind `none` | present | delete from its bank; drop entry |
| same hash, same kind | present | nothing |
| changed kind | present | delete from old bank, send to new |
| changed hash | any | send to its bank (`Ingest` or `Retain`), then record |

State is saved after each successful action; a failed backend call leaves the entry unchanged (retried next pass).

- [ ] **Step 1: Write the failing tests** with a fake `Backend` recording calls:
  - `TestClassify`: explicit `memory` in `Private/` → memory; no field in `Private/x.md` → none; `Memory/Sub/x.md` with `Memory: memory` → memory; elsewhere → knowledge.
  - `TestReconcileIngestsNew`, `TestReconcileSkipsUnchanged` (second pass makes no calls),
    `TestReconcileDeletesRemoved`, `TestKindChangeMovesBanks` (knowledge → memory: one `DeleteKnowledge` + one `Retain`),
    `TestNoneRemovesEverywhere`.
  - `TestBackendDownKeepsPending`: fake returns errors → no state written for that path; next pass with a healthy fake sends it.
  - `TestMalformedFrontMatterIndexedRaw`: bad-YAML note is ingested with its full raw text and `author:human`.
  - `TestIgnoredNeverIndexed`: conflict copies, `.obsidian/`, temp files → no calls.
  - `TestWatchDebounce` (uses `Run` with a short debounce injected via an unexported field): 20 writes to one file in 100 ms → one backend call.
  - `TestStateOutsideVault`: `New` refuses a state path under the vault root.
- [ ] **Step 2:** FAIL. **Step 3:** implement. Send at most 20 docs per backend call during `Reconcile`, so a
  bulk arrival becomes a few batched requests.
- [ ] **Step 4:** PASS (`go test -race ./internal/indexer/`).
- [ ] **Step 5:** Commit `feat(indexer): reconcile vault into Hindsight banks and watch for changes`.

### Task 7: `search`

**Files:**
- Create: `internal/search/search.go`, `internal/search/search_test.go`

**Interfaces:**
- Consumes: `hindsight.Backend`, `hindsight.Hit`, `vault.Vault`.
- Produces:
  - `type Query struct { Text string; In string /*"knowledge"|"memory"|"both"*/; Tags []string; Author string; Limit int }`
  - `type Searcher struct{…}`; `func New(v *vault.Vault, b hindsight.Backend /*nil = text only*/, knowledgeBank, memoryBank string) *Searcher`
  - `func (s *Searcher) Search(ctx, q Query) ([]hindsight.Hit, error)`

Rules: `In` defaults to `both`; with a backend, query both banks concurrently and return knowledge hits first, then
memory hits, each list in the backend's order. `Author` becomes tag `author:<name>`. With no backend, or `In` =
`knowledge` while the backend errors, fall back to text search: case-insensitive match of every query word in title or
body, ranked by match count, `Kind = "text"`. `memory` with no backend → error "memory search needs Hindsight".
Default `Limit` 10.

- [ ] **Step 1: Write the failing tests:** `TestBothBanksLabelled`, `TestAuthorBecomesTag`, `TestTextFallbackNoBackend`,
  `TestFallbackOnBackendError`, `TestMemoryWithoutBackendErrors`, `TestTextSearchSkipsIgnored`.
- [ ] **Step 2:** FAIL. **Step 3:** implement. **Step 4:** PASS.
- [ ] **Step 5:** Commit `feat(search): combined knowledge/memory search with text fallback`.

### Task 8: MCP server and wiring

**Files:**
- Create: `internal/server/server.go`, `internal/server/server_test.go`, `cmd/obsight-mcp/main.go`

**Interfaces:**
- Consumes: everything above.
- Produces:
  - `func New(cfg *config.Config, v *vault.Vault, s *search.Searcher, now func() time.Time) http.Handler`
  - Routes: `/mcp` (streamable HTTP), `/healthz` (no auth, 200 `ok`).

Design: the handler checks `Authorization: Bearer <token>` against `cfg.Agents` (constant-time compare; unknown → 401
with no body detail). It keeps one `*mcp.Server` per author, built at start, and hands the right one to
`mcp.NewStreamableHTTPHandler` via its per-request server function. Each server's tool handlers close over their author,
so identity never comes from tool input.

Tools (names and inputs exactly):

| Tool | Input | Output |
|---|---|---|
| `search` | `query`, `in?`, `tags?`, `author?`, `limit?` | hits: `kind`, `path`, `text`, `tags` |
| `read_note` | `path` | `path`, `content` (full raw text), `hash`, `author` |
| `list_notes` | `folder?` | entries: `path`, `title`, `author`, `updated` |
| `create_note` | `title`, `body`, `path?`, `tags?`, `hindsight?`, `source?` (default `"mcp"`) | `path`, `hash` |
| `update_note` | `path`, `expected_hash`, `body`, `append?` | `hash` |
| `move_note` | `from`, `to`, `expected_hash` | `path` |
| `list_conflicts` | — | `path`, `note_for` |

Error text mapping: `ErrNotOwner` → "this note was not written by you (author: X); create a new note instead";
`ErrStale` → "note changed since you read it; call read_note and try again"; `ErrExists` → "a note already exists at
PATH"; `ErrOutside`/`ErrIgnored` → "path not allowed: PATH".

`main.go`: load config, build vault, optional Hindsight client (`EnsureKnowledgeBank` + `EnsureMemoryBank`, logging and
continuing if Hindsight is down), start `Indexer.Run` in a goroutine, serve with graceful shutdown on SIGTERM. Logs via
`log/slog` JSON to stdout.

- [ ] **Step 1: Write the failing tests** using the SDK's client over an `httptest.Server`:
  - `TestNoTokenUnauthorized` / `TestUnknownTokenUnauthorized` (401), `TestHealthzOpen`.
  - `TestCreateSetsAuthorFromToken`: token for `hermes` → created note has `author: hermes`; the tool schema has no `author` input.
  - `TestUpdateHumanNoteRefused`: error text contains "not written by you".
  - `TestStaleUpdateRefused`: error text contains "read_note".
  - `TestTwoAgentsIsolated`: note created by `hermes` cannot be updated with `claude-code`'s token.
  - `TestToolList`: exactly the seven tool names above.
- [ ] **Step 2:** FAIL. **Step 3:** implement. **Step 4:** `go test -race ./...` → PASS.
- [ ] **Step 5:** Commit `feat(server): MCP tools with per-agent token identity`.

### Task 9: Packaging, examples, release

**Files:**
- Create: `Dockerfile`, `examples/docker-compose.yml`, `examples/kubernetes.yaml`, `.github/workflows/release.yml`
- Modify: `README.md` (install, config table, agent setup snippet), `.github/workflows/ci.yml`

- [ ] **Step 1:** `Dockerfile`: multi-stage, `CGO_ENABLED=0` static build, final image `gcr.io/distroless/static:nonroot`
  (UID 65532), `ENTRYPOINT ["/obsight-mcp"]`, `EXPOSE 8080`.
- [ ] **Step 2:** Examples: compose with a vault bind mount and token files; Kubernetes Deployment + Service + Secret
  using `fsGroup` so the vault folder stays writable; both use only placeholder values.
- [ ] **Step 3:** `release.yml`: on tag `v*`, build multi-arch (`linux/amd64`, `linux/arm64`) and push to
  `ghcr.io/tonyheadband/obsight-mcp:<tag>` and `:latest`; attach static binaries to the GitHub release.
- [ ] **Step 4:** README: what it does, the front matter table, every environment variable from Task 4 with its default,
  the YAML example, and a client snippet (`url: http://host:8080/mcp`, `Authorization: Bearer …`).
- [ ] **Step 5: Verify:** `docker build -t obsight-mcp:dev .` succeeds; run it against a temp vault with one token and
  `curl -s localhost:8080/healthz` → `ok`; an MCP `tools/list` call with the token lists seven tools.
- [ ] **Step 6:** Grep the repo for homelab-specific strings (hostnames, private IPs, personal names) → none.
- [ ] **Step 7:** Commit `build: container image, examples and release workflow`.

### Task 10: Live check against a real Hindsight (manual)

Gated by `OBSIGHT_IT_HINDSIGHT_URL` and `OBSIGHT_IT_HINDSIGHT_API_KEY`; skipped otherwise.

**Files:**
- Create: `internal/hindsight/integration_test.go` (build tag `integration`)

- [ ] **Step 1:** Test creates throwaway banks `obsight-it-<random>` (one knowledge, one memory; ids must differ, they
  share one namespace), ingests a note with id `Inbox/sub dir/idea.md`, waits for it to be searchable (poll up to 120 s),
  searches and recalls it, deletes it, checks it is gone, then deletes both banks in `t.Cleanup`.
- [ ] **Step 2:** Run `go test -tags integration ./internal/hindsight/` with the env set → PASS.
- [ ] **Step 3:** Commit `test: live Hindsight integration test`.

Note for whoever runs it: a knowledge bank's first ingest loads Hindsight's own embedding model, which needs
roughly 2 GB more memory on the Hindsight server. Size the server first.
