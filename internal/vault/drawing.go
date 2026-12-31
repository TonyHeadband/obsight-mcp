package vault

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"

	"github.com/TonyHeadband/obsight-mcp/internal/excalidraw"
	"github.com/TonyHeadband/obsight-mcp/internal/note"
)

var (
	// ErrDrawingName refuses a path of the wrong kind: a drawing's ends in
	// .excalidraw.md and a note's does not.
	ErrDrawingName = errors.New("a drawing's path ends in .excalidraw.md and a note's does not")
	// ErrDrawingPath is how the notes' tools refuse a drawing. A drawing's
	// body is the plugin's sections, so one written as a note could be a file
	// the plugin cannot open.
	ErrDrawingPath = errors.New("this is a drawing; use create_drawing or update_drawing")
)

// IsDrawing reports whether rel is a drawing's path: one ending in
// .excalidraw.md, as the Obsidian Excalidraw plugin names its files.
func IsDrawing(rel string) bool { return strings.HasSuffix(rel, ".excalidraw.md") }

// flowTags is fm as YAML without its fences, with the tags in flow style as
// the Excalidraw plugin writes a drawing's. Every other key is as
// yaml.Marshal writes it, so a drawing's front matter is a note's but for the
// tags; a note's own stay the block list.
func flowTags(fm frontMatter) ([]byte, error) {
	var doc yaml.Node
	if err := doc.Encode(fm); err != nil {
		return nil, err
	}
	// The mapping's Content alternates keys and values.
	for i := 0; i+1 < len(doc.Content); i += 2 {
		if doc.Content[i].Value == "tags" {
			doc.Content[i+1].Style = yaml.FlowStyle
		}
	}
	return yaml.Marshal(&doc)
}

// DrawingInput is a new drawing. Path wins; without it the drawing goes to
// Folder under a slug of Title, with .excalidraw.md as its ending. Env is the
// scene.
type DrawingInput struct {
	Path, Folder, Title, Source string
	Tags                        []string
	Hindsight                   note.Kind
	Env                         excalidraw.Envelope
}

// CreateDrawing writes a new drawing authored by author and never overwrites
// an existing file. Its front matter is a note's, in the notes' order, with
// tags starting at excalidraw and excalidraw-plugin: parsed last; the scene
// is written as the plugin saves one.
func (v *Vault) CreateDrawing(author string, in DrawingInput, now time.Time) (rel, hash string, err error) {
	rel, abs, err := v.target(in.Path, in.Folder, in.Title, ".excalidraw.md", now)
	if err != nil {
		return "", "", err
	}
	if !IsDrawing(rel) {
		return "", "", ErrDrawingName
	}
	if _, err := os.Lstat(abs); err == nil {
		return "", "", fmt.Errorf("%q: %w", rel, ErrExists)
	}
	// excalidraw leads the tags once, even when the agent names it too.
	tags := []string{"excalidraw"}
	for _, t := range in.Tags {
		if !slices.Contains(tags, t) {
			tags = append(tags, t)
		}
	}
	fm, err := flowTags(frontMatter{
		Author: author, Created: now.Truncate(time.Second), Updated: now.Truncate(time.Second), Source: in.Source,
		Hindsight: in.Hindsight, Tags: tags, Excalidraw: "parsed",
	})
	if err != nil {
		return "", "", err
	}
	data, err := excalidraw.New(fm, in.Env)
	if err != nil {
		return "", "", err
	}
	if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
		return "", "", err
	}
	if err := writeNew(v, abs, data, 0o644); err != nil {
		return "", "", fmt.Errorf("%q: %w", rel, err)
	}
	return rel, note.Hash(data), nil
}

// ReadDrawing returns the parsed drawing and the SHA-256 of its exact bytes,
// the hash UpdateDrawing expects. ErrNoDrawing and ErrBrokenDrawing come from
// the parser as they are.
func (v *Vault) ReadDrawing(rel string) (excalidraw.File, string, error) {
	abs, err := v.Resolve(rel)
	if err != nil {
		return excalidraw.File{}, "", err
	}
	raw, err := os.ReadFile(abs)
	if err != nil {
		if os.IsNotExist(err) {
			return excalidraw.File{}, "", fmt.Errorf("%q: %w", rel, err)
		}
		return excalidraw.File{}, "", err
	}
	f, err := excalidraw.Parse(raw)
	if err != nil {
		return excalidraw.File{}, "", err
	}
	return f, note.Hash(raw), nil
}

// UpdateDrawing changes a drawing the caller wrote: apply is given the file
// as stored and returns the scene it becomes. Ownership and hash are checked
// first, on the file's bytes, so that apply never sees a drawing the caller
// may not change; every refusal after that, apply's own included, comes
// before anything is written.
func (v *Vault) UpdateDrawing(author, rel, expectedHash string, apply func(excalidraw.File) (excalidraw.Envelope, error), now time.Time) (string, error) {
	abs, raw, mode, err := v.owned(author, rel, expectedHash)
	if err != nil {
		return "", err
	}
	f, err := excalidraw.Parse(raw)
	if err != nil {
		return "", err
	}
	env, err := apply(f)
	if err != nil {
		return "", err
	}
	if err := f.Set(env, now); err != nil {
		return "", err
	}
	data := f.Render()
	// The hash was checked on read; a sync edit landing before the rename is an accepted race.
	if err := writeAtomic(abs, data, mode); err != nil {
		return "", err
	}
	return note.Hash(data), nil
}
