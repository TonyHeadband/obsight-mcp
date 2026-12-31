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

## Properties

For structured fields (type, status, urls...), pass `properties` rather than inline `key:: value` fields in
the body. Obsidian shows properties in its Properties panel and Dataview and Bases can filter on them;
inline fields render as plain text. The keys go into the front matter in the order you write them, which
is the order the panel lists them in, after the server's own keys.

```json
{"title": "Edge proxy", "body": "Terminates TLS for...", "folder": "Infra/Services", "properties": {"type": "service", "exposure": "public-edge", "urls": ["https://a.example", "https://b.example"], "port": 443, "tls": true}}
```

- Each value is a string, a number, a boolean or a list of strings. Anything else is refused, and
  nothing is written.
- `author`, `created`, `updated`, `source`, `tags` and `hindsight` are the server's; tags go in `tags`.
- A string that looks like a number or a boolean is quoted so it stays a string (`version: "1.2"`, `port: "8080"`).
  A string in date form (`2026-01-02`, or with a time and a zone) is written as a date: Obsidian shows
  it as a Date or DateTime property, and Dataview reads it as a date.
- On `update_note`: omitted `properties` leaves the note's as they are; without `append` they replace
  the note's properties, so send the ones you keep (an empty object clears them); with `append` they
  merge into them.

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

## Draw

When the user asks for a diagram — a flowchart, a plan, how something fits together — draw it with
`create_drawing`. A drawing is a Markdown file with the plugin's sections, served under the notes'
rules: you read and own it as you do a note, and `![[name.excalidraw]]` embeds it in a note; the
user opens it in Obsidian.

```json
{"title": "Flow", "folder": "Excalidraw", "direction": "down", "elements": [
  {"id": "start", "type": "ellipse", "text": "Start"},
  {"id": "work", "type": "rectangle", "text": "Do the work"},
  {"type": "arrow", "from": "start", "to": "work", "text": "go"}]}
```

Plan before you draw: give each concept its own pattern — a fan-out, a convergence, a timeline, a
cycle — and ask whether the structure would still communicate if you removed all text. Then work in
order: zone rectangles, shapes with text, arrows (by id), annotations.

- Leave out `x` and `y` and the server lays the elements out following the arrows (`direction`:
  `"down"` top to bottom, `"right"` left to right, the default). Leave out `width` and `height` on
  a shape with text and the server sizes it to its text: an ellipse fits only about 0.65 of its
  width in text and a diamond half, so sizing them like a rectangle is how labels end up outside
  their shape.
- Excalifont is about 0.5 × fontSize per character (0.7 for capitals): roughly 8 px per character
  at fontSize 16, 10 px at 20. Keep a label to at most 20 characters on a line and an arrow label
  to 12, and use `"\n"` for an intentional break. Put ranks 72–120 apart, 60 between siblings, and
  120 where an arrow carries a label.
- Bind every arrow with `from` and `to` so it follows the shapes. Between two shapes on one row an
  `elbow` is a straight line by Excalidraw's design: use `route: "straight"` there, and `elbow`
  only between shapes on different rows or columns. `stroke: "dashed"` marks async or optional
  steps, `"dotted"` a weak dependency.
- fontSize 16 for labels, 20 for titles, never below 14, and no emoji: the font has no glyphs for
  them.
- A zone's title and every annotation are free-standing `text` elements, never the label of the
  zone rectangle — a bound label sits in the middle of the zone, where its shapes go.
- `create_drawing` and `update_drawing` return `issues`, and `check_drawing` re-checks a stored
  drawing. Fix every error, run `check_drawing` again, and say what you fixed.

To change a drawing, read it first: `read_note` returns its elements in the same vocabulary. Call
`update_drawing` with the `expected_hash` you read and send only what changes — an element's `id`
keeps everything you do not mention — and send back the elements you want to keep unless `append`
is true. The name you gave a text element when you created the drawing is not the id `read_note`
reports back: the plugin requires 8-character text ids.

## Sync conflicts

People edit the same vault from several devices. `list_conflicts` shows conflict copies. Mention
them when the user asks about sync problems or when you notice them; you cannot resolve them.
