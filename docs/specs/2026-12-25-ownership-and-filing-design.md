---
title: Agent-owned notes and explicit filing
status: building
date: 2026-12-25
---

# Agent-owned notes and explicit filing

## Intent

Agents filed project notes in `Inbox/` and could not update the project documents a person already
kept, because `owned()` in `internal/vault/write.go` lets an agent edit only notes that carry its
own name. The owner wants the reverse default. Agents file each note where it belongs, and a person
lends a document to the agents for a while, then takes it back.

## Goals

- An agent edits or moves a note when its `author` names any agent configured on the server.
- Every other note belongs to a person and stays read-only to agents: a person's name, no author, a
  name the config does not know.
- A person lends a document by setting its `author` to an agent name, and takes it back by restoring
  their own.
- `create_note` without `folder` or `path` fails with a message that tells the agent to choose.
- The server instructions and the portable skill describe both rules.

## Non-goals

- No second ownership field. `author` decides alone.
- No new setting for the owner's name. The config's agent list already draws the line.
- No tool for agents to change `author`, and still no delete and no overwrite.
- No change to `search`, `read_note`, `list_notes` or `list_conflicts`.

## Anti-goals

- A hand-written note with no front matter becoming editable by agents.
- An agent lending a note to itself.
- An agent needing a per-agent setup to learn the rules. The instructions sent on initialize carry
  them.

## Constraints

- The live vault holds 53 notes and needs no migration. Notes the agents wrote stay agent-owned; the
  rest belongs to people.
- Hermes writes through this server from another host, so its guidance can only change through the
  instructions the server sends.
- The server runs on proxima from `proxima-station-apps/services/atlas/obsight-mcp`. Its configmap
  does not set `OBSIGHT_DEFAULT_FOLDER` today.

## Approaches considered

| Approach | Trade-off | Verdict |
|---|---|---|
| Deny edits when `author` equals the owner's name, read from an environment variable | Reads as asked; a note with no author or another person's name would become editable, and it adds a setting | Rejected |
| A `creator: human \| agent` field next to `author` | Lending keeps attribution intact; two fields to explain and keep consistent | Deferred: add it if lending by renaming proves annoying |
| **Agent names from the config decide** | One rule, no setting, covers notes without an author; any configured agent can edit any agent note | **Chosen** |

## Decisions

- **`owned()`**: allow when the note's `author` is in the set of configured agent names. Any other
  author, or none, returns `ErrNotOwner`.
- **Refusal message**: "this note belongs to a person (author: X); to let an agent edit it, the owner
  sets its author to an agent name and sets it back afterwards". The server composes it in `fail()`
  as today.
- **`create_note`**: `folder` or `path` becomes required. Without either the call fails: "choose the
  folder this note belongs to, or an exact path; ask the user when you cannot tell".
- **`OBSIGHT_DEFAULT_FOLDER`** goes away, with `Config.DefaultFolder` and `Vault.DefaultFolder`.
- **Instructions** (`internal/server/instructions.go`): replace the default-folder sentence with the
  filing rule, and add a lending paragraph that ends with "tell the owner to set the author back".
- **README and `skills/obsight/SKILL.md`**: update the examples that pass `"folder": "Inbox"`, the
  ownership rules and the environment table.
- **Tests** come first in the plan: `write_test.go` for the three ownership cases and a lent note,
  `server_test.go` for the refused create and the instruction text.

## Left to the builder

- Wording of the two messages and the instruction paragraphs.
- How the agent-name set reaches `Vault` from `server.New`.
- Where the installed copies of the portable skill live on each machine, so they get the new text.
- Rolling the new image out on proxima.
