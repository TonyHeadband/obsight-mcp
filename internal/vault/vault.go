// Package vault gives safe, vault-relative access to a folder of Markdown notes.
package vault

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/TonyHeadband/obsight-mcp/internal/note"
)

type Vault struct {
	Root   string
	Ignore []string

	// AgentNames holds the names that count as agents. A note whose author is
	// one of them is agent-owned; every other note belongs to a person.
	AgentNames map[string]bool

	// beforeRead lets tests simulate a file vanishing between walk and read.
	beforeRead func(rel string)
	// beforeMove lets tests create the target just before a no-clobber move.
	beforeMove func(abs string)
}

// Entry is a note or a drawing in a listing. Kind says which; a drawing's
// Title is its file name without .excalidraw.md, as it has no title heading.
type Entry struct {
	Path, Title, Author string
	Kind                string
	Updated             time.Time
}

// New requires root to exist and stores it with symlinks resolved so that
// containment checks compare like with like.
func New(root string, extraIgnore []string) (*Vault, error) {
	real, err := filepath.EvalSymlinks(root)
	if err != nil {
		return nil, fmt.Errorf("vault folder %q is not readable; check the path: %w", root, err)
	}
	real, err = filepath.Abs(real)
	if err != nil {
		return nil, err
	}
	if fi, err := os.Stat(real); err != nil || !fi.IsDir() {
		return nil, fmt.Errorf("vault path %q is not a folder; point it at the vault directory", root)
	}
	ignore := append(append([]string{}, DefaultIgnore...), extraIgnore...)
	return &Vault{Root: real, Ignore: ignore}, nil
}

// Read returns the parsed note and the SHA-256 of its exact bytes.
func (v *Vault) Read(rel string) (note.Note, string, error) {
	abs, err := v.Resolve(rel)
	if err != nil {
		return note.Note{}, "", err
	}
	raw, err := os.ReadFile(abs)
	if err != nil {
		if os.IsNotExist(err) {
			return note.Note{}, "", fmt.Errorf("no note at %q; check the path: %w", rel, err)
		}
		return note.Note{}, "", err
	}
	return note.Parse(raw), note.Hash(raw), nil
}

// Walk visits every non-ignored .md file in lexical order with a
// slash-separated path. Symlinks that lead outside the vault are skipped.
func (v *Vault) Walk(fn func(rel string) error) error {
	return v.walkFrom("", fn)
}

func (v *Vault) walkFrom(folder string, fn func(rel string) error) error {
	start := filepath.Join(v.Root, filepath.FromSlash(folder))
	return filepath.WalkDir(start, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			// Sync tools rename and delete files mid-walk; only the start folder must exist.
			if p != start && errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			return err
		}
		relOS, err := filepath.Rel(v.Root, p)
		if err != nil {
			return err
		}
		rel := filepath.ToSlash(relOS)
		if rel == "." {
			return nil
		}
		if v.Ignored(rel) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() || !strings.HasSuffix(rel, ".md") {
			return nil
		}
		if _, err := v.Resolve(rel); err != nil {
			return nil
		}
		return fn(rel)
	})
}

// List returns the notes and drawings under folder (recursively; "" is the
// whole vault).
func (v *Vault) List(folder string) ([]Entry, error) {
	c := ""
	if folder != "" {
		var err error
		if c, err = clean(folder); err != nil {
			return nil, err
		}
		if c == "." {
			c = ""
		} else if v.Ignored(c) {
			return nil, ErrIgnored
		} else if err := v.checkSymlinks(filepath.Join(v.Root, filepath.FromSlash(c))); err != nil {
			return nil, err
		}
		if _, err := os.Stat(filepath.Join(v.Root, filepath.FromSlash(c))); errors.Is(err, fs.ErrNotExist) {
			return nil, fmt.Errorf("no folder at %s; check the path: %w", c, ErrNoFolder)
		}
	}
	var out []Entry
	err := v.walkFrom(c, func(rel string) error {
		abs := filepath.Join(v.Root, filepath.FromSlash(rel))
		if v.beforeRead != nil {
			v.beforeRead(rel)
		}
		// One unreadable entry (permissions, a directory named x.md) must not hide the rest.
		raw, err := os.ReadFile(abs)
		if err != nil {
			skipUnreadable(rel, err)
			return nil
		}
		fi, err := os.Stat(abs)
		if err != nil {
			skipUnreadable(rel, err)
			return nil
		}
		n := note.Parse(raw)
		out = append(out, Entry{Path: rel, Title: title(rel, n.Body), Author: n.Author(), Kind: kind(rel), Updated: fi.ModTime()})
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out, nil
}

func skipUnreadable(rel string, err error) {
	if !errors.Is(err, fs.ErrNotExist) {
		slog.Warn("skipping unreadable note in listing", "path", rel, "err", err)
	}
}

func title(rel string, body []byte) string {
	if IsDrawing(rel) {
		return strings.TrimSuffix(path.Base(rel), ".excalidraw.md")
	}
	for _, line := range bytes.Split(body, []byte("\n")) {
		line = bytes.TrimRight(line, "\r")
		if bytes.HasPrefix(line, []byte("# ")) {
			if t := strings.TrimSpace(string(line[2:])); t != "" {
				return t
			}
		}
	}
	return strings.TrimSuffix(path.Base(rel), ".md")
}

// kind is an entry's Kind: drawing for a drawing's path, else note.
func kind(rel string) string {
	if IsDrawing(rel) {
		return "drawing"
	}
	return "note"
}
