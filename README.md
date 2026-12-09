# obsight-mcp

An MCP server that lets people and AI agents share one Obsidian-compatible Markdown vault, with
[Hindsight](https://github.com/vectorize-io/hindsight) as its search and memory.

> Status: design. Nothing to run yet; see the [design](docs/specs/2026-12-08-obsight-mcp-design.md).

## Why

Agents are good at writing notes, and bad at leaving yours alone. obsight-mcp gives each agent its own
token and identity, records who wrote every note in its front matter, and lets an agent change only
the notes it wrote. Nothing is ever deleted through it.

It works on a plain folder of `.md` files, so it doesn't need Obsidian running. Sync the folder to your
devices however you like (Syncthing, for example) and keep writing in Obsidian as usual.

## What it does

- **Read and write through MCP** (streamable HTTP, a Bearer token per agent): search, read, list,
  create, edit, move.
- **Authorship:** every note carries `author:` in its front matter, set by the server from the
  agent's token. A note without an author belongs to a human.
- **Ownership:** an agent edits or moves only its own notes, and only the version it last read.
- **Hindsight indexing (optional):** a `hindsight:` front matter field sends each note to a
  knowledge bank (stored as written, no LLM), a memory bank (facts extracted for agents to
  recall), or nowhere. One `search` tool covers both banks.

## License

[MIT](LICENSE)
