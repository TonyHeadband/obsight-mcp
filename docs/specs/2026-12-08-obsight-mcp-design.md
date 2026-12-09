---
title: obsight-mcp — a shared Markdown vault for people and agents
status: building
date: 2026-12-08
---

# obsight-mcp

## Intent

People keep notes in Obsidian; AI agents should be able to read those notes and add their own,
without ever damaging what a person wrote. obsight-mcp is one Go binary that serves a folder of
Markdown notes to agents over MCP, enforces who may change what, and optionally keeps the notes
indexed in [Hindsight](https://github.com/vectorize-io/hindsight) so agents can search them by
meaning and recall facts from them.

## Goals

- Agents search, read, list, create, edit and move notes through MCP.
- Every note says who wrote it. Agents cannot write as a person or as another agent.
- Agents change only notes they wrote, and only the version they last read.
- Works on a plain folder; no Obsidian process, no plugin, no proprietary format.
- Optional Hindsight indexing, controlled per note.

## Non-goals

- Syncing the vault between devices. Use Syncthing or anything that syncs a folder.
- A web UI or an Obsidian plugin.
- Multi-tenant hosting. One server serves one vault.

## Anti-goals

- An agent changes or deletes a note a person wrote.
- Depending on another tool's internal storage format.
- Rewriting notes through an LLM unless the note asks for it (`hindsight: memory`).

## Approaches considered

| Approach | Trade-off | Verdict |
|---|---|---|
| Talk to Obsidian through the Local REST API plugin | Needs Obsidian running on a desktop | Rejected: agents must work while no desktop is on |
| Store notes in a sync backend's database (e.g. Self-hosted LiveSync's CouchDB) | Real-time merging, but tied to an internal chunk format | Rejected |
| **Plain folder of `.md` files** | Simple, testable with `cat`; relies on the folder sync for propagation | **Chosen** |

Existing projects were checked first (December 2026). Obsidian MCP servers that work on the
filesystem exist, but none has per-agent identity with authorship-based ownership. The official
Hindsight Obsidian plugin syncs one way into a memory bank only, with no knowledge-bank option
and no write-back.

## Design

### Notes and front matter

```yaml
---
author: alice                 # who created the note; set by the server for agents
created: 2026-12-08T18:40:00Z
updated: 2026-12-08T18:40:00Z # set by the server on agent edits
source: obsidian              # free text: where the note came from (obsidian, telegram, …)
hindsight: knowledge          # knowledge (default) | memory | none
tags: []
---
```

- A note with no front matter, or no `author`, belongs to a human. Quick notes are safe by default.
- Unknown front matter keys are kept as they are.

### Identity and ownership

- Each agent has its own Bearer token, mapped to an author name in config. The author always comes
  from the token, never from a tool argument.
- Agents may create notes anywhere except the config folder (`.obsidian/`) and ignored paths.
  A configurable default folder (e.g. `Inbox/`) is used when no path is given.
- Agents may edit and move only notes whose `author` is their own name.
- Edits and moves need the content hash returned by `read_note`. If the file changed since, the call
  is refused and the agent must read it again. A person's edit to an agent's note is therefore
  always seen before the agent writes over it.
- No delete tool. People delete notes in their editor.
- Writes are atomic: temp file in the same folder, then rename, so a sync tool never copies a
  half-written note.

### MCP tools

| Tool | Does |
|---|---|
| `search(query, in?, tags?, author?)` | `in` = `knowledge` \| `memory` \| `both` (default). Knowledge: passages quoted from notes. Memory: extracted facts, each with its source note path. Results labelled by kind. Without Hindsight: plain text search over the vault. |
| `read_note(path)` | Full text with front matter, plus its content hash |
| `list_notes(folder?)` | Paths, titles, authors, updated |
| `create_note(path?, title, body, tags?, hindsight?)` | Writes the front matter; refuses an existing path |
| `update_note(path, expected_hash, body \| append)` | Own notes only; bumps `updated` |
| `move_note(from, to, expected_hash)` | Own notes only |
| `list_conflicts()` | Sync conflict copies (Syncthing's `*.sync-conflict-*`) and the note each belongs to |

### Hindsight indexing (optional)

Enabled by setting a Hindsight URL. Bank names and the API key are configuration (environment
variables), never hard-coded.

| `hindsight:` | Goes to | Cost |
|---|---|---|
| `knowledge` (default) | Knowledge bank: chunked and embedded as written | No LLM |
| `memory` | Memory bank via retain: an LLM extracts facts that agents recall | One LLM call per save |
| `none` | Nowhere | — |

- Optional folder defaults in config (e.g. `Memory/` → memory, `Private/` → none). Front matter
  always wins.
- Document id = the note's vault-relative path, in both banks. Re-ingesting replaces the document.
- Watches the folder (fsnotify) with a debounce. Deleted note → removed from its bank. Renamed or
  moved → old id removed, new one ingested. Type changed → removed from the old bank, ingested
  into the new one (`none` removes it everywhere).
- Tags sent with each document: `author:<name>`, `folder:<top folder>`, plus the note's own tags.
- On start, a full reconcile against a state file (path → content hash and bank) kept outside the
  vault, so the state never syncs to other devices.
- Skips `.obsidian/`, sync tool folders (`.stfolder`, `.stversions`), conflict copies and
  non-Markdown files.

### Configuration

Environment variables plus a small config file for the token → author map and folder defaults.
Tokens can come from files (Kubernetes secrets, Docker secrets).

### Distribution

Single static binary and a container image, with a Dockerfile, an example config, and example
docker-compose and Kubernetes manifests.

## Constraints

- Go, MIT licence.
- Hindsight API as of 1.3.x (memory banks, knowledge banks, Bearer key).
- MCP over streamable HTTP; stdio is a later option.

## Left to the builder

- Module layout, MCP library, config file format, state-file format.
- Debounce timing; which Hindsight ingest strategy to use (the default unless results are poor).
- How the text-only fallback search ranks results.
- CI (GitHub Actions) and image publishing (ghcr.io).
