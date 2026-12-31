---
title: Front matter properties on notes
status: done
date: 2026-12-31
tracker: OBS-1
---

# Front matter properties on notes

## Intent

The vault's notes are for people first: an agent parses any Markdown, so a note has to read well
in Obsidian. Today the only way an agent can attach a structured field (type, exposure, namespace,
status) is a Dataview inline field in the body, which renders as raw `key:: value` text. The server
owns the front matter, so agents could not put a field where Obsidian renders it: the Properties
panel, Bases, Dataview tables, Pretty Properties.

Agents get a `properties` object on `create_note` and `update_note`, written to the front matter
under the server's rules.

## Goals

- An agent sets front matter fields on a note it creates or may edit, and Obsidian shows them as
  properties; Dataview and Bases can filter on them (`WHERE type = "service"`).
- Reserved keys first, then the agent's properties in the order the caller wrote them, which is the
  order the Properties panel lists them in.
- Lists as YAML block sequences, one `- item` per line, as the `tags` list; strings quoted only
  when a plain scalar would change their type.
- Byte-stable round trip: an update that sends the properties a note already has changes nothing
  but `updated`.
- The server instructions, tool descriptions, README and the skill recommend properties over inline
  fields in the body.

## Non-goals

- Properties on drawings. The Excalidraw plugin owns a drawing's file; `create_drawing` and
  `update_drawing` are unchanged.
- A change to `read_note`: `content` is the raw text, so properties are already in it.
- Editing a person's note. Properties follow the ownership rule exactly.
- Nested objects, null, or a list that is not all strings as a value.
- Moving the fields of the 133 `Infra/` notes out of their Metadata callouts: a Hermes pass after
  release.

## Anti-goals

- An update that silently drops properties because the caller sent none: omitted means untouched.
- A note whose front matter changes on every edit because create and update write it differently.
- A property that overrides `author`, `created`, `updated`, `source`, `tags` or `hindsight`.
- A write that lands after a refused property: validation comes before any byte is written.

## Constraints

- Go 1.27, `go.yaml.in/yaml/v3`, `github.com/modelcontextprotocol/go-sdk`. The note package keeps
  front matter as a `yaml.Node` tree and re-encodes it with the yaml encoder at indent 2.
- `create_note` writes its front matter with `yaml.Marshal`, whose indent is 4, so today a new
  note's `tags` list is at 4 spaces and its first `update_note` rewrites it at 2. Obsidian writes
  2. Two emitters cannot be byte-stable: both paths use one.
- The SDK infers a tool's input schema from the handler's input struct and decodes arguments into
  it. A decoded map has no key order; `req.Params.Arguments` is the raw JSON, in the client's order.
- JSON numbers decode as `float64`; a JSON object decodes to a non-nil empty map, so `{}` is
  distinguishable from an omitted `properties`.
- A string is quoted only when a plain scalar would read as a number, a boolean or null
  (`version: "1.2"`, `port: "8080"`). A string YAML reads as a date or a date-time (`2026-01-02`,
  `2026-01-02 10:30:00`, `2026-01-02T10:30:00Z`) is written plain, which Obsidian shows as a Date or
  DateTime property. yaml decides which strings those are: forcing the tag on anything else would print
  the tag into the file. The one gap, `2026-01-02T10:30:00` without a zone, is a string to yaml.v3 and
  so written plain too, and Obsidian reads it as a DateTime all the same.
- Hermes writes from another host and learns only from the instructions sent on initialize.

## Approaches considered

| Approach | Trade-off | Verdict |
|---|---|---|
| A hand-written front matter emitter | Control over every byte; quoting, multi-line and unicode are the yaml encoder's job, and a second emitter drifts from the update path | Rejected |
| **One yaml encoder for create and update**, the one `Render` already uses | A new note's `tags` list moves from 4- to 2-space indent, which is what its first update and Obsidian both write anyway | **Chosen** |
| Property keys in sorted order | Deterministic without reading the wire; the Properties panel would list keys alphabetically and the caller could not choose | Rejected |
| **The caller's key order, read from the raw arguments** | A small JSON token scan beside the decoded map | **Chosen** |
| An ordered type with its own `UnmarshalJSON` | A clean decode; the SDK would advertise a slice as an array, since the schema comes from the Go type | Rejected |
| The value constraint in the JSON schema (`additionalProperties` with `anyOf`) | The client's validator names the bad value; the schema would be hand-built for both tools, away from the struct tags | Rejected: the server validates and names the key |

## Decisions

### The tools

`create_note` takes `properties`, an optional object. Its keys are written after the reserved keys,
in the order the caller wrote them. An empty object adds nothing.

`update_note` takes `properties` beside `body` and `append`:

- Omitted: the note's properties are untouched.
- Without `append`: the agent properties are replaced by the object. A key the note had and the
  object does not name is removed.
- With `append`: merged. A key the note already has is overwritten where it is; a new key goes last.
- An empty object clears every agent property. With `append` it changes nothing.

The six reserved keys (`author`, `created`, `updated`, `source`, `tags`, `hindsight`) are refused by
name; `tags` goes in the `tags` argument. Any other key is allowed, including Obsidian's own
`aliases` and `cssclasses`. An empty key, or one with a control character, is refused.

A value is a string, a number, a boolean or a list of strings. Anything else is refused, naming the
key and what it got: an object, null, a list with a non-string in it. A refusal is a tool error and
nothing is written.

In both modes a key the note already has keeps its place and its comments, and a new key goes last;
a person's comment on a property survives an update that sends the property again. Replace and
merge differ only in what happens to a key the object does not name.

`read_note` is unchanged.

### Rendering

The front matter of a created note is:

```yaml
---
author: hermes
created: 2026-12-31T10:30:00+01:00
updated: 2026-12-31T10:30:00+01:00
source: mcp
tags:
  - atlas
type: service
exposure: public-edge
urls:
  - https://a.example
  - https://b.example
port: 8080
tls: true
version: "1.2"
due: 2026-03-01
---
```

- Lists are block sequences at 2-space indent, as `tags` is now written on create too. The one
  visible change to what the server wrote before: a new note's `tags` list, which the first update
  used to re-indent.
- A string is quoted only when a plain scalar would read as another type (`"1.2"`, `"2026-01-02"`,
  `"true"`) or would not be a scalar (`'a: b'`, `'#tag'`); a multi-line string is a literal block.
- A number is a YAML number (`8080`, `0.5`). A whole number is written as an integer even though it
  arrives as a float, which yaml would render `1048576` as `1.048576e+06`.
- Round trip: the encoder's output is its own fixed point. `create_note` with properties, then
  `update_note` sending the same properties, changes only `updated`: the bytes are those of an
  update that sent no properties at all.

### Ownership

Properties follow the note's ownership exactly: `update_note` checks ownership and the hash before
it looks at properties, so a person's note is untouched and a non-owner learns nothing.

### Guidance

- Instructions: properties for structured fields, never inline `key:: value` fields in the body,
  because Obsidian renders the former and not the latter.
- Tool descriptions: the `properties` argument and the replace-or-merge rule.
- `skills/obsight/SKILL.md`: a "Properties" section with the example above.
- README: the front matter section, the tools table.

## Left to the builder

- The note package's API for ordered properties, removal and merge.
- The wording of the refusals, instructions, descriptions, skill and README text.

## Verification

- Unit tests: create with properties; update replace, merge and clear; the reserved and value
  refusals with nothing written; the round trip byte for byte; the caller's key order kept.
- The owner opens a note created with `type: service` in Obsidian: the Properties panel lists it,
  and a Dataview query `WHERE type = "service"` finds it.
