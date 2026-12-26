---
name: obsight
description: "Use when the obsight MCP server is connected: searching the user's notes vault before answering about their ideas, plans or projects, and saving notes they ask you to keep."
license: MIT
---

# obsight: a notes vault shared with people

The `obsight` MCP server gives you a folder of Markdown notes (an Obsidian vault) that people also
write in. Notes record their author (people's notes show as `human`). You can read every note outside
the ignored folders, create notes, and change the notes agents wrote. The server sends its rules
when you connect; this skill is about using it well.

## Look before you answer

When the user asks about their ideas, plans, projects, decisions or anything they might have written
down, `search` first:

```json
{"query": "garden irrigation plan"}
```

- Results come labelled `knowledge` (passages quoted from notes), `memory` (facts extracted from notes
  marked for memory) or `text` (plain text match when the vault is not indexed). The server's own
  instructions tell you which applies; `memory` and `hindsight: memory` only work when it is indexed.
- Cite the note paths you used, e.g. "from `Projects/garden.md`".
- `read_note` when you need the whole note. `list_notes` with a `folder` for an overview.

## Save what the user asks you to keep

"Note this", "save this idea", "write this down", "add it to my notes" → `create_note`:

```json
{"title": "Drip irrigation for the raised beds", "body": "Timer at 6am, 10 minutes...", "folder": "Projects/Garden", "tags": ["garden"]}
```

- A short, specific title: it becomes the file name and the first heading.
- Put the content in `body` as Markdown. Keep the user's words; tidy, don't rewrite.
- `folder` or an exact `path`, never both. Without either the call fails: pick the folder the note
  belongs to, and ask the user when you cannot tell.
- `hindsight`:
  - `memory` for durable facts the user wants agents to remember (preferences, decisions).
  - `none` to keep a note out of search. Other agents can still list and read it; truly private notes
    belong in a folder the server ignores.
  - Leave it out otherwise.
- Set `source` to where it came from (`telegram`, `chat`, `email`...).

## Change agent-owned notes

- Edit or move a note only when its author is an agent. Notes written by people are read-only to you:
  create a new note instead, or tell the user what you would change.
- A person lends a note by setting its `author` to an agent name. When you finish editing a lent note,
  tell them to set the author back.
- To change one:
  1. `read_note`.
  2. `update_note` with `expected_hash` set to the hash it returned (`"append": true` to add to the end).
  3. If the server says the note changed since you read it, read it again and redo the change: the
     user may have edited it.
- `move_note` works the same way. `create_note` and `move_note` never overwrite an existing note.
- There is no delete. If something should go, say so.

## Sync conflicts

People edit the same vault from several devices. `list_conflicts` shows conflict copies. Mention
them when the user asks about sync problems or when you notice them; you cannot resolve them.
