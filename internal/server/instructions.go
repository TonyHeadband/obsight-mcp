package server

import (
	"fmt"
	"sort"
	"strings"

	"github.com/TonyHeadband/obsight-mcp/internal/note"
)

// instructions is sent to every client on initialize. MCP clients pass it to the model, so each agent
// learns the vault's rules and this vault's conventions without any per-agent setup. indexed says
// whether Hindsight is configured: without it there is no semantic search and no memory extraction,
// and the text must not promise either.
func instructions(author string, agents map[string]bool, folderDefaults map[string]note.Kind, indexed bool) string {
	var b strings.Builder
	fmt.Fprintf(&b, `This server is a shared Markdown notes vault (Obsidian-compatible) used by people and agents. You write as %q.

How to use it:
- Before answering about the user's ideas, plans, projects or notes, call search and cite the note paths you used.
- To save something the user asks you keep ("note this", "save this idea"), call create_note with a clear title and the folder the note belongs to: the project's or topic's folder. Without a folder or path the call fails. When you cannot tell where a note belongs, ask the user once.
- To change a note: read_note first, then update_note (or move_note) with expected_hash set to the hash read_note returned. If the note changed since, read it again and retry.
- For structured fields (type, status, urls...), pass properties to create_note or update_note, never inline "key:: value" fields in the body: Obsidian shows properties in its Properties panel and Dataview and Bases can filter on them, where inline fields stay plain text. Without append, properties replace the note's own (an empty object clears them); with append they merge into them. A string in date form ("2026-01-02", or with a time and a zone) is written as a date, which Obsidian shows as a Date or DateTime property; a string that looks like a number or a boolean stays a string.
- To draw (a diagram, a flowchart, a sketch), call create_drawing with elements: rectangles, ellipses and diamonds with text, text, arrows and lines with from, to and a label. Positions are optional: elements without x and y follow the arrows, left to right or top to bottom (direction). Leave the size of a labelled shape to the server. The user opens the drawing in Obsidian.
- To change a drawing: read_note returns its elements in the same vocabulary; call update_drawing with expected_hash and send only what changes (an element's id keeps everything you do not mention). Elements you do not send are removed unless append is true; strokes and images the user drew are kept for you.
- create_drawing and update_drawing return issues from a layout check, and check_drawing reports a stored drawing's: an error (a label outside its shape, an arrow through a shape, a broken word) means the drawing is wrong — fix every error before you finish; warnings are worth a look.

Rules the server enforces:
- Agents on this server: %s.
- You can edit or move a note only when its author is an agent. A note with no author, or with a person's name, belongs to a person and is read-only to you: create a new note or tell the user what you would change.
- A person lends a note by setting its author to an agent name. When you finish editing a lent note, tell the owner to set the author back.
- create_note and move_note never overwrite an existing note.
- You cannot delete notes. If something should go, tell the user.
`, author, agentList(agents))

	if indexed {
		b.WriteString(`
Indexing (front matter field "hindsight", or pass hindsight to create_note):
- knowledge (default): searchable by meaning, as written.
- memory: facts are extracted for agents to recall; use for durable facts the user wants remembered.
- none: never indexed or returned by search; other agents can still list and read it.
`)
		if len(folderDefaults) > 0 {
			folders := make([]string, 0, len(folderDefaults))
			for f := range folderDefaults {
				folders = append(folders, f)
			}
			sort.Strings(folders)
			b.WriteString("Folder defaults in this vault:")
			for _, f := range folders {
				fmt.Fprintf(&b, " %s/ → %s;", f, folderDefaults[f])
			}
			b.WriteString(" a note's own hindsight field wins.\n")
		}
	} else {
		b.WriteString(`
This vault is not indexed: search is plain text over the notes, and the "hindsight" field has no effect beyond
hiding "none" notes from search (other agents can still list and read them).
`)
	}
	b.WriteString("\nlist_conflicts shows sync conflict copies; mention them to the user, you cannot resolve them.\n")
	return b.String()
}

// agentList names the agents in order, so a reader can tell an agent-owned
// note from a person's.
func agentList(agents map[string]bool) string {
	names := make([]string, 0, len(agents))
	for name := range agents {
		names = append(names, name)
	}
	sort.Strings(names)
	return strings.Join(names, ", ")
}
