---
title: Agents draw Excalidraw drawings
status: building
date: 2026-12-30
---

# Agents draw Excalidraw drawings

## Intent

The vault holds notes agents can read and change under the ownership rules. It also holds drawings:
the owner uses the Obsidian Excalidraw plugin, and every drawing is a `*.excalidraw.md` note. Agents
cannot draw. The owner wants an agent to produce a diagram (a flowchart, a concept graph, a sketch
of a plan) in the vault, open it in Obsidian and refine it, and later ask the agent to change it.

The server gives one general drawing vocabulary. Skills written on top of it (flowchart designer,
graph designer) teach agents how to draw well for a purpose. They come after this lands and has
been tried out.

Canvas (`.canvas`) was considered and dropped: Excalidraw covers the same needs and is the more
complete tool.

## Goals

- An agent creates an Excalidraw drawing in the vault from a short description: shapes with text,
  arrows and lines with labels, colours.
- The file opens in the Excalidraw view with the text fitting its box and the arrows bound to the
  shapes, as if drawn by hand.
- An agent reads a drawing back as the same vocabulary, whether the server wrote the file or the
  plugin re-saved it, and changes it under the notes' rules: agent-owned, hash from `read_note`,
  never overwrite, never delete.
- Positions are optional: an element without coordinates is laid out following the arrows.
- What a person adds or refines survives an agent's update: elements the vocabulary cannot express,
  and the properties of an element the vocabulary does not cover.
- The server sizes a labelled shape the way Excalidraw does, measures text with the font's real
  advances, and reports the layout issues of what it wrote, so an agent can fix what a person
  would see wrong without a screenshot.
- The server instructions, tool descriptions, README and the portable skill describe drawing.

## Non-goals

- JSON Canvas files.
- Bare `.excalidraw` files. The plugin's Markdown form is the only drawing format.
- Images, free-drawn strokes, frames, libraries, embedded files: reported, kept, not editable
  through the server.
- Rendering drawings to SVG or PNG.
- Mermaid or text-to-diagram conversion.
- The flowchart and graph skills. This change shapes the vocabulary so they can sit on top.
- Changes to `search` or the indexer. A drawing is a `.md` file and is indexed as today.

## Anti-goals

- A file the plugin cannot open, or opens with text overflowing its box.
- Hand-written Excalidraw element JSON from an agent: every element the agent sends is in the
  vocabulary, and the server fills the rest.
- An agent replacing a drawing a person changed since it was read.
- An update that drops an element, or undoes a refinement, because the vocabulary cannot express it.

## Constraints

- Obsidian Excalidraw plugin 2.30.1 in the live vault, drawings in `Excalidraw/`. The plugin reads
  a scene from a `json` block or a `compressed-json` block (`LZString.compressToBase64`). Its
  "compress" setting is on, which is also its default. On opening a file whose form disagrees with
  the setting it marks the file dirty, and its autosave rewrites it about a minute later with no
  edit. So a drawing the server writes uncompressed is rewritten, and its hash goes stale, when the
  owner merely views it.
- Text size: Excalidraw's renderer draws the line breaks stored in the file. The plugin re-wraps
  text bound to a container at the container's width when it loads the file, without resizing the
  container. So the server sizes each box to its text and wraps the text to the box, and the box is
  what must fit.
- A scene whose `source` string carries no version is switched to the plugin's legacy text wrap on
  load. The server writes the `source` the plugin writes.
- No Obsidian process, no plugin API. Go 1.27. Atomic writes, no overwrite, no delete, hash before
  update, paths inside the vault, as for notes.
- Hermes writes from another host and learns only from the instructions sent on initialize.
- This change builds on the ownership rule of `ownership-and-filing`, merged into `main`.

## Approaches considered

| Approach | Trade-off | Verdict |
|---|---|---|
| A `write_file` tool taking the plugin's Markdown verbatim, with a skill documenting the format | Least server code. Hand-written elements are where agents go wrong (ids, seeds, bindings, line breaks); no layout; nothing stops a file the plugin cannot open | Rejected |
| One "diagram" model rendered to canvas or Excalidraw | One vocabulary for two formats; loses each format's point, and canvas is out | Dropped with canvas |
| A JavaScript library through a JS runtime (mermaid-to-excalidraw, excalidraw-to-svg) | Mermaid import for free | Rejected: a heavy dependency for a subset of what the vocabulary gives; a later addition if wanted |
| **A small vocabulary expanded server-side into the plugin's format** | The server owns the element details and the layout. The vocabulary limits what an agent can draw, and grows when a skill needs it | **Chosen** |

## Decisions

### The vocabulary

`create_drawing` and `update_drawing` take `elements`, each with:

| Field | Applies to | Meaning |
|---|---|---|
| `id` | all | On create, a name the agent chooses, for `from` and `to`; the server maps it to an Excalidraw id. On update, an `id` that matches a stored element (as `read_note` reports it) changes that element; any other is a new element. |
| `type` | all | `rectangle`, `ellipse`, `diamond`, `text`, `arrow`, `line`. |
| `text` | shapes, `text`, arrows, lines | Inside a shape; the text element's content; a label on the arrow or line. |
| `x`, `y` | all | Top-left in pixels. Omitted on a new element: laid out. Omitted on a stored element: kept. |
| `width`, `height` | shapes, `text` | Omitted on a new element: sized from the text. Omitted on a stored element: kept. Arrows and lines take theirs from the endpoints. |
| `color`, `fill` | all | Stroke and background. A name (`black`, `white`, `gray`, `brown`, `red`, `pink`, `orange`, `yellow`, `green`, `cyan`, `blue`, `purple`) or `#rrggbb`; `fill` also `none`. |
| `stroke` | all | `solid` (default), `dashed`, `dotted`. |
| `fontSize` | text-bearing | Default 20. |
| `from`, `to` | arrows, lines | Element ids: the connector binds to the elements it names. A free end is `from_point` or `to_point`, `{"x": 0, "y": 0}`. |
| `arrows` | arrows, lines | `end` (default for an arrow), `start`, `both`, `none` (default for a line). |
| `route` | arrows, lines | `straight` (default), `elbow`, `curved`. |
| `group` | all | Elements sharing a name form one Excalidraw group. |

A field the agent omits is not changed on a stored element. An element of a type outside the
vocabulary cannot be sent.

Both tools take `direction` (`right`, the default, or `down`): the layout direction for new
elements without coordinates.

`create_drawing` also takes `folder` or `path` (one required, as `create_note`), `title`, `tags`,
`hindsight` and `source`. It returns `path`, `hash` and `embed`: the `![[name.excalidraw]]` link
that shows the drawing in a note.

### Reading

`read_note` on a `*.excalidraw.md` file returns `content` as JSON: every element with its `id`,
`type`, `text`, position, size, colours, `stroke`, `fontSize`, `arrows`, `route`, `group`, `from`,
`to`, `from_point` and `to_point`, as the table above defines them. `content` is
`{"elements": [...]}`. `hash` is of the file's bytes, as for notes.

- A shape or an arrow with its bound text is one element. `id` is the Excalidraw element id.
- A colour the names do not cover is reported as `#rrggbb`.
- An element of a type outside the vocabulary (a free-drawn stroke, an image, a frame, anything
  else) is reported as `id`, `type` and its box. It is kept through every update and cannot be
  edited or removed through the server.
- Elements marked deleted in the file are not reported.
- A compressed scene is read the same as an uncompressed one.

### Updating

`update_drawing` takes `path`, `expected_hash`, `elements`, `direction` and `append`. In both
modes an element whose `id` matches a stored one keeps the stored element and takes only the fields
sent: properties outside the vocabulary (font, rotation, opacity, stroke width, fill style, link,
groups) stay as the person set them. An element with a new `id` is added, built from the vocabulary
and laid out when it has no coordinates.

- Without `append`, every stored element the vocabulary covers that is not sent back is removed.
  Elements outside the vocabulary are kept.
- With `append`, nothing is removed. `from` and `to` may name stored elements.
- When `text` changes on a stored element, it is wrapped to the stored box, or to the text when the
  element stands alone, using the server's width table for the element's font family, or the
  default family's when it has none. The box keeps its size.

### Layout

A new element with `x` and `y` stays where put. One without follows the arrows: the graph of `from`
→ `to` over element references gives each element a layer (sources first, one layer per step);
layers run left to right for `right`, top to bottom for `down`, in input order within a layer. On
update, stored elements anchor new ones: a new element is placed in the layer after the stored
element it points from, or before the one it points to. The label of an arrow or line sits on it.
An arrow or line between two elements starts and ends at their edges, bound so it follows them when
moved.

### The file

The server writes the plugin's own structure, copied from a reference drawing the plugin saved
(see Verification):

```
---
author: claude-code
created: …
updated: …
source: mcp
tags: [excalidraw, …]
excalidraw-plugin: parsed
---

# Excalidraw Data

## Text Elements
<one line per text element, a blank line after each: its text, then ^ and its id>
%%
## Drawing
```compressed-json
<LZString.compressToBase64 of {"type":"excalidraw","version":2,"source":<what the plugin writes>,"elements":[…],"appState":{…},"files":{}}>
```
%%
```

- **Compressed.** The server writes the form the plugin saves by default, so opening a server-written
  drawing does not rewrite it and stale its hash. The server reads both forms. Uncompressed output
  was the first idea, for readable files; the `## Text Elements` section keeps the text searchable
  either way.
- The front matter is the notes' (`author`, `created`, `updated`, `source`, `hindsight`, `tags`)
  plus `excalidraw-plugin: parsed`, which tells the plugin the scene is in the file. `tags` carries
  `excalidraw` and the caller's tags.
- The file name is a slug of the title plus `.excalidraw.md`; `path` sets it exactly and must end
  in `.excalidraw.md`. There is no title heading.
- `update_drawing` rewrites the plugin's sections (`# Excalidraw Data` to the end of the file) and
  leaves any other text in the file alone. In the front matter it sets `updated` and nothing else,
  as `update_note` does.

### The layout check

`Check` reports what a person would see wrong in a scene, with the thresholds and wording of
Excalidraw's official layout checker for the checks that need no glyph measurement. Errors: a
label outside its shape (`text_overflow`), a word broken mid-way (`word_break`), an arrow through
a shape (`arrow_through_shape`, `arrow_inside_bound_shape`). Warnings: a detour, an unbound end
near a shape, overlapping arrows, labels or shapes, a line through text, cramped text, a diagram
wider or taller than 3:1. `create_drawing` and `update_drawing` return the issues of the scene
they wrote, and `check_drawing` reports a stored drawing's. An agent fixes every error before it
finishes.

### The other tools

- `check_drawing(path)` returns `issues`.
- `create_note` and `update_note` refuse a `*.excalidraw.md` path: "this is a drawing; use
  create_drawing or update_drawing". A drawing written through them could be one the plugin cannot
  open.
- `move_note` works on drawings as on notes.
- `list_notes` entries gain `kind`: `note` or `drawing`. A drawing's title is its file name
  without `.excalidraw.md`.
- A path ending in `.excalidraw` is refused as not Markdown; the message names both endings.
- `search` and the indexer are unchanged.

### Guidance

- Instructions: a paragraph on drawing: when to use it, positions optional, read before changing,
  send only what changes.
- Tool descriptions: when to use, one example each.
- `skills/obsight/SKILL.md`: a "Draw" section with a flowchart example.
- README: the tools table, the `excalidraw-plugin` key, a "Drawings" section.

## Left to the builder

- Module layout. One way: a package `internal/excalidraw` for the scene, the file format, the
  layout and lz-string, with `vault` keeping the file operations (atomic writes, no overwrite,
  ownership, hash).
- lz-string: a port of `compressToBase64` and `decompressFromBase64`, or a module. Tested both
  ways against strings compressed by the real lz-string, not by the server.
- The font family and the width table for wrapping, the hex values behind the colour names
  (Excalidraw's palette), the spacing of the layout, the minimum `appState`.
- The exact `## Text Elements` line format, section markers and `source` string, copied from the
  reference drawing and matched to the plugin's code.
- How `create_drawing` shares `create_note`'s path, slug and front matter code.
- Wording of the instructions, descriptions, skill and README text.

## Verification

From the owner, agreed:

- Before the build, a reference drawing saved by the plugin in `Excalidraw/`: a rectangle with
  text, an ellipse, a diamond, a standalone text, an arrow between two shapes, an arrow with a
  label, an elbow arrow, and two grouped shapes. The builder copies the element structures from it.
- Mid-build, after the first task that writes a drawing: the owner opens it in Obsidian and checks
  that text fits, arrows bind and labels sit on arrows, before the read and update half is built.

At the end: the owner edits a server-written drawing and saves it, after which `read_note` returns
the changed scene and `update_drawing` accepts the new hash. A stroke the owner drew by hand, and a
font the owner picked, survive an agent's update.
