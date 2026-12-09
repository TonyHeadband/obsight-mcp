package indexer

import (
	"path"
	"strings"

	"github.com/TonyHeadband/obsight-mcp/internal/note"
)

// Classify picks the Hindsight kind: a valid front matter value wins, then the
// longest folder_defaults prefix (whole path segments), then knowledge.
func Classify(rel string, n note.Note, folderDefaults map[string]note.Kind) note.Kind {
	if k, ok := n.Kind(); ok {
		return k
	}
	for dir := path.Dir(rel); dir != "." && dir != "/"; dir = path.Dir(dir) {
		if k, ok := folderDefaults[dir]; ok {
			return k
		}
	}
	return note.KindKnowledge
}

// topFolder is the first path segment, or "/" for notes at the vault root.
func topFolder(rel string) string {
	if i := strings.IndexByte(rel, '/'); i > 0 {
		return rel[:i]
	}
	return "/"
}
