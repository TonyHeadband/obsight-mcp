package server

import (
	"fmt"
	"sort"
	"strings"

	"github.com/TonyHeadband/obsight-mcp/internal/note"
)

// instructions is sent to every client on initialize. MCP clients pass it to the model, so each agent
// learns the vault's rules and this vault's folder conventions without any per-agent setup.
func instructions(author, defaultFolder string, folderDefaults map[string]note.Kind) string {
	var b strings.Builder
	fmt.Fprintf(&b, `This server is a shared Markdown notes vault (Obsidian-compatible) used by people and agents. You write as %q.

How to use it:
- Before answering about the user's ideas, plans, projects or notes, call search and cite the note paths you used.
- To save something the user asks you to keep ("note this", "save this idea"), call create_note with a clear title. Without a folder or path it goes to %s/.
- To change a note: read_note first, then update_note (or move_note) with expected_hash set to the hash read_note returned. If the note changed since, read it again and retry.

Rules the server enforces:
- You can edit or move only notes you wrote. Notes written by people (author missing or another name) are read-only to you: create a new note or tell the user what you would change.
- create_note and move_note never overwrite an existing note.
- You cannot delete notes. If something should go, tell the user.
`, author, strings.Trim(defaultFolder, "/"))

	b.WriteString(`
Indexing (front matter field "hindsight", or pass hindsight to create_note):
- knowledge (default): searchable as written.
- memory: facts are extracted for agents to recall; use for durable facts the user wants remembered.
- none: never indexed; use for private notes.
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
	b.WriteString("\nlist_conflicts shows sync conflict copies; mention them to the user, you cannot resolve them.\n")
	return b.String()
}
