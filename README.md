# obsight-mcp

An MCP server that lets people and AI agents share one Obsidian-compatible Markdown vault, with
[Hindsight](https://github.com/vectorize-io/hindsight) as its search and memory.

> Status: v0.1. See the [design](docs/specs/2026-12-08-obsight-mcp-design.md) for the reasoning.

## Why

Agents are good at writing notes, and bad at leaving yours alone. obsight-mcp gives each agent its own
token and identity, records who wrote every note in its front matter, and lets agents change only
the notes agents wrote. Nothing is ever deleted through it.

It works on a plain folder of `.md` files, so it doesn't need Obsidian running. Sync the folder to your
devices however you like (Syncthing, for example) and keep writing in Obsidian as usual.

## What it does

- **Read and write through MCP** (streamable HTTP, a Bearer token per agent): search, read, list,
  create, edit, move.
- **Authorship:** every note carries `author:` in its front matter, set by the server from the
  agent's token. A note whose author is not a configured agent belongs to a person.
- **Ownership:** an agent edits or moves only notes that any configured agent wrote, and only the
  version it last read.
- **Hindsight indexing (optional):** a `hindsight:` front matter field sends each note to a
  knowledge bank (stored as written, no LLM), a memory bank (facts extracted for agents to
  recall), or nowhere. One `search` tool covers both banks.

## Install

Container image (linux/amd64, linux/arm64):

```sh
docker pull ghcr.io/tonyheadband/obsight-mcp:latest
```

Static binaries (linux amd64/arm64, darwin arm64) are attached to each
[release](https://github.com/TonyHeadband/obsight-mcp/releases). To build from source:
`go build -o obsight-mcp ./cmd/obsight-mcp`.

Minimal run:

```sh
docker run -d --name obsight-mcp -p 8080:8080 \
  -e OBSIGHT_VAULT_DIR=/vault \
  -e OBSIGHT_CONFIG=/config/config.yaml \
  -e OBSIGHT_STATE_FILE=/state/state.json \
  -v /path/to/vault:/vault \
  -v "$PWD/config.yaml:/config/config.yaml:ro" \
  -v "$PWD/agent-token:/run/secrets/agent-token:ro" \
  -v obsight-state:/state \
  ghcr.io/tonyheadband/obsight-mcp:latest
```

The image runs as UID/GID 65532, so that user must be able to write the vault folder. Full examples:
[docker-compose](examples/docker-compose.yml) and [Kubernetes](examples/kubernetes.yaml) (uses `fsGroup`
to keep the vault writable).

The vault filesystem must support hard links, or `renameat2` with `RENAME_NOREPLACE` (Linux), because
`create_note` and `move_note` use them to refuse to overwrite an existing note. Most local and network
filesystems do; some FUSE and cloud-mounted ones do not.

## Notes and front matter

```yaml
---
author: alice
created: 2026-12-08T18:40:00Z
updated: 2026-12-08T18:40:00Z
source: obsidian
hindsight: knowledge
tags: []
---
```

| Key | Meaning |
|---|---|
| `author` | Who wrote the note. The server sets it from the agent's token. A note whose `author` is not a configured agent (no author, no front matter, a person's name, an unknown name) belongs to a person. |
| `created` | When the note was created (RFC 3339). |
| `updated` | When an agent last changed it. The server sets it on every agent edit. |
| `source` | Free text: where the content came from (`obsidian`, `telegram`, ...). Agents default to `mcp`. |
| `hindsight` | `knowledge` (default), `memory` or `none`. See [Hindsight](#hindsight-optional). |
| `tags` | List of tags. |

Unknown keys are kept, in order. Bytes the server doesn't own (line endings, BOM, trailing newline) are
left alone on `update_note` and `move_note`.

## Ownership rules

- The author always comes from the Bearer token, never from a tool argument.
- An agent edits or moves only notes whose `author` is a configured agent. Notes with no author, a
  person's name or an unknown name are read-only to agents.
- A person lends a note by setting its `author` to an agent name, and takes it back by restoring
  their own. Agents cannot change `author`: an update only touches `updated`.
- `update_note` and `move_note` need the `hash` returned by `read_note`. If the note changed since, the
  call is refused and the agent must read it again, so a person's edit is always seen first.
- `create_note` never overwrites an existing path.
- There is no delete tool. Agents never write inside `.obsidian/` or ignored paths, and paths that
  escape the vault (`..`, absolute paths, symlinks) are refused.
- Writes are atomic (temp file in the same folder, then rename), so a sync tool never copies half a note.

## Tools

| Tool | Inputs | Does |
|---|---|---|
| `search` | `query`, `in?` (`knowledge`, `memory` or `both`), `tags?`, `author?`, `limit?` | Searches Hindsight when configured, else plain text over the vault. |
| `read_note` | `path` | Returns the full text with front matter, the `hash`, and the author. |
| `list_notes` | `folder?` | Lists paths, titles, authors and updated times. |
| `create_note` | `title`, `body`, `folder` or `path` (one is required), `tags?`, `hindsight?`, `source?` | Creates a note authored by the calling agent. With `folder`, the file name is a slug of the title; `path` sets it exactly. Passing both is refused, and so is passing neither. |
| `update_note` | `path`, `expected_hash`, `body`, `append?` | Replaces or appends to a note an agent wrote. |
| `move_note` | `from`, `to`, `expected_hash` | Moves or renames a note an agent wrote. |
| `list_conflicts` | none | Lists sync conflict copies (`*.sync-conflict-*`) and the note each belongs to. |

## Agent guidance

Agents learn how to use the vault in three layers:

1. **Server instructions.** On connect, the server sends instructions that MCP clients hand to the
   model: who the agent writes as, search before answering, read before updating with the hash, the
   ownership rules, the `hindsight` kinds and this vault's folder defaults. Nothing to install.
2. **Tool descriptions.** Each tool says when to use it and carries a short JSON example.
3. **A skill.** [skills/obsight/SKILL.md](skills/obsight/SKILL.md) is an
   [Agent Skill](https://agentskills.io) with usage patterns: when to search, how to capture a note,
   when to use `memory` or `none`. Copy the `skills/obsight` folder into your agent's skills directory
   (for Claude Code: `~/.claude/skills/obsight/`).

## Configuration

Environment variables:

| Variable | Default | Meaning |
|---|---|---|
| `OBSIGHT_VAULT_DIR` | required | Path to the vault folder. |
| `OBSIGHT_CONFIG` | required | Path to the YAML config file (below). |
| `OBSIGHT_LISTEN` | `:8080` | Address to listen on. |
| `OBSIGHT_STATE_FILE` | `$XDG_STATE_HOME/obsight-mcp/state.json`, else `$HOME/.local/state/obsight-mcp/state.json` | Indexer state (path to content hash). Must be outside the vault so it never syncs. |
| `OBSIGHT_HINDSIGHT_URL` | unset | Hindsight base URL. Unset turns the indexer off. |
| `OBSIGHT_HINDSIGHT_API_KEY` | unset | Hindsight API key. |
| `OBSIGHT_HINDSIGHT_API_KEY_FILE` | unset | File holding the API key; used when `OBSIGHT_HINDSIGHT_API_KEY` is empty. |
| `OBSIGHT_KNOWLEDGE_BANK` | `obsight` | Knowledge bank name. |
| `OBSIGHT_MEMORY_BANK` | `obsight-memory` | Memory bank name. |

Config file (see [examples/config.yaml](examples/config.yaml)):

```yaml
agents:
  - name: my-agent
    token_file: /run/secrets/agent-token   # or token: "..." for local testing
folder_defaults:
  Memory: memory   # notes here are indexed into the memory bank
  Private: none    # notes here are never indexed
ignore: ["Templates/"]
```

- `agents`: one entry per agent, each with a unique `name` (lowercase letters, digits, `.`, `_`, `-`;
  `human` is reserved) and exactly one of `token` or `token_file`. Generate tokens with
  `openssl rand -hex 32`.
- `folder_defaults`: the `hindsight` kind for notes in a folder. A note's own front matter wins.
- `ignore`: extra paths to hide, added to the defaults (`.obsidian/`, `.trash/`, `.stfolder`,
  `.stversions/`, sync conflict and temp files, and anything that isn't `.md`). A pattern without an
  inner `/` (`Templates/`, `*.secret.md`) matches a file or folder name at any depth. A pattern with a
  `/` inside it (`Private/Journal/`) is a path from the vault root and hides that folder and everything under it.

## Hindsight (optional)

Set `OBSIGHT_HINDSIGHT_URL` to index the vault into [Hindsight](https://github.com/vectorize-io/hindsight).
Without it, nothing is indexed and `search` falls back to plain text search.

| `hindsight:` | Goes to | Cost |
|---|---|---|
| `knowledge` (default) | Knowledge bank, chunked and embedded as written | No LLM |
| `memory` | Memory bank, where an LLM extracts facts agents can recall | One LLM call per save |
| `none` | Nowhere | None |

The indexer reconciles the vault on start, then watches it. Deleted, moved and retyped notes are removed
from the old bank. If Hindsight is down, failed notes stay pending and retry on the next pass.

Keep the state file (`OBSIGHT_STATE_FILE`) on a persistent volume. Without it, every restart re-sends
the whole vault, and memory notes are extracted by the LLM again.

### Known limitations

- Knowledge notes are sent synchronously, so a note counts as indexed once Hindsight has stored it.
  Memory notes are sent asynchronously because the LLM extraction is slow. If Hindsight accepts a
  memory note and its background extraction later fails, the note is retried only when it changes or
  after a state reset (delete the state file).
- Idle MCP sessions are closed after 30 minutes; clients reconnect on their next call.

## Connecting an agent

Point any MCP client that supports streamable HTTP at the server and send the agent's token:

```json
{
  "mcpServers": {
    "obsight": {
      "url": "http://HOST:8080/mcp",
      "headers": { "Authorization": "Bearer TOKEN" }
    }
  }
}
```

Replace `HOST` with the server's address and `TOKEN` with the token from the agent's config entry.
`GET /healthz` returns `ok` without authentication.

### Behind a reverse proxy

The MCP SDK rejects requests that arrive on a loopback address with a non-loopback `Host` header
(DNS-rebinding protection). A proxy on the same machine forwarding `https://obsight.example.com` to
`127.0.0.1:8080` hits this. Publish the port on a non-loopback address, or run the proxy on another host.

## License

[MIT](LICENSE)
