package excalidraw

import (
	"bytes"
	"errors"
	"fmt"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"

	"github.com/TonyHeadband/obsight-mcp/internal/note"
)

// ErrNoDrawing is a file with no drawing to read: no line `# Excalidraw Data`
// with a `## Drawing` under it, and no `## Drawing` of its own with a scene
// block under it.
var ErrNoDrawing = errors.New("this file has no Excalidraw drawing section")

// ErrBrokenDrawing is a drawing section whose block does not decode: a
// compressed block lz-string cannot read, or one that is not a scene.
var ErrBrokenDrawing = errors.New("the drawing in this file could not be read")

// The plugin's headings, each a line of its own, and the languages of the
// blocks it reads a scene from.
const (
	dataHeading    = "# Excalidraw Data"
	textHeading    = "## Text Elements"
	drawingHeading = "## Drawing"
	pluginKey      = "excalidraw-plugin"
	compressedLang = "compressed-json"
	jsonLang       = "json"
)

// pluginHeadings begin the plugin's sections that hold what the scene does
// not; they are kept as stored when the file is written again.
var pluginHeadings = map[string]bool{"## Element Links": true, "## Embedded Files": true}

// File is a .excalidraw.md file as the Obsidian Excalidraw plugin keeps it:
// the front matter, the Markdown before the drawing section (pre) and the
// sections under it. Text Elements and Drawing come from the scene; the
// plugin's other sections are kept as stored. Parse reads one, Set gives it a
// scene, Render writes it.
type File struct {
	note note.Note
	pre  []byte // the body before the drawing section, verbatim
	kept []byte // the plugin's other sections, verbatim
	env  Envelope
}

// Parse reads the drawing in raw, the bytes of a .excalidraw.md file; its
// front matter is the note package's. The drawing section starts at a line
// `# Excalidraw Data`, or at `## Drawing` when there is none, and the body
// before it is kept as pre. The first fenced block under `## Drawing` holds
// the scene, as `compressed-json` through Decompress or as `json`. With no
// section or no such block, ErrNoDrawing; with a block that does not decode,
// ErrBrokenDrawing.
func Parse(raw []byte) (File, error) {
	n := note.Parse(raw)
	start := sectionStart(n.Body)
	if start < 0 {
		return File{}, ErrNoDrawing
	}
	f := File{note: n, pre: bytes.Clone(n.Body[:start])}
	scene, err := readSections(n.Body[start:], &f)
	if err != nil {
		return File{}, err
	}
	env, err := ParseScene(scene)
	if err != nil {
		return File{}, fmt.Errorf("%w: %w", ErrBrokenDrawing, err)
	}
	f.env = env
	return f, nil
}

// Envelope is the file's scene: as parsed, or as last set.
func (f File) Envelope() Envelope { return f.env }

// Note is the file as the note package reads it: its front matter and body.
func (f File) Note() note.Note { return f.note }

// Set makes env the file's scene, for Render: the text elements and the
// drawing are written from it, while pre and the plugin's other sections stay
// as they were. In the front matter, updated becomes now and excalidraw-plugin
// is added when missing; nothing else there changes. The scene is compressed
// first, so an envelope that does not encode is refused before anything is
// touched. As in the note package, a file whose front matter did not parse is
// not rewritten: Render then gives the bytes Parse read.
func (f *File) Set(env Envelope, now time.Time) error {
	comp, err := env.Compressed()
	if err != nil {
		return fmt.Errorf("compress scene: %w", err)
	}
	n := &f.note
	n.Set("updated", now.Truncate(time.Second))
	if !hasKey(*n, pluginKey) {
		n.Set(pluginKey, "parsed")
	}
	f.env = env
	n.Body = sections(f.pre, f.kept, env, comp)
	return nil
}

// Render is the file's bytes: the front matter as Set left it, then pre and
// the sections of the envelope. Before Set, they are the bytes Parse read.
func (f File) Render() []byte { return f.note.Render() }

// New is a new drawing file: frontMatter, the marshalled YAML without its
// fences, then the plugin's sections for env, written as the plugin saves a
// drawing by default. An envelope whose scene does not encode is refused
// before anything is built, as Set refuses it, so that no file is written
// that Parse would read back as ErrBrokenDrawing.
func New(frontMatter []byte, env Envelope) ([]byte, error) {
	comp, err := env.Compressed()
	if err != nil {
		return nil, fmt.Errorf("compress scene: %w", err)
	}
	out := append([]byte("---\n"), frontMatter...)
	out = append(out, "---\n"...)
	return append(out, sections(nil, nil, env, comp)...), nil
}

// sections is the plugin's part of the body, from `# Excalidraw Data` on,
// after pre: the text elements, then kept (the plugin's other sections, as
// stored), then `%%`, the drawing and `%%`. A text element is its text as sent,
// before the plugin wraps it, a space, ^ and its id. The plugin reads this part
// by ^id and wraps what it finds, so a newline in a text is written as it is.
func sections(pre, kept []byte, env Envelope, comp string) []byte {
	var b bytes.Buffer
	b.Write(pre)
	b.WriteString(dataHeading + "\n\n" + textHeading + "\n")
	for _, raw := range env.Elements {
		if raw.str("type") == "text" {
			b.WriteString(originalText(raw) + " ^" + raw.str("id") + "\n\n")
		}
	}
	b.Write(kept)
	b.WriteString("%%\n" + drawingHeading + "\n```" + compressedLang + "\n")
	b.WriteString(strings.Join(SplitCompressed(comp), "\n\n"))
	b.WriteString("\n```\n%%\n")
	return b.Bytes()
}

// sectionStart is where the drawing section begins in the body: the first
// line that is `# Excalidraw Data`, else the first that is `## Drawing`; -1
// when there is neither. Found by heading, and whole, since the plugin finds
// them the same way and the text before them is a person's.
func sectionStart(body []byte) int {
	drawing := -1
	for pos := 0; pos < len(body); {
		line, next := nextLine(body, pos)
		switch lineText(line) {
		case dataHeading:
			return pos
		case drawingHeading:
			if drawing < 0 {
				drawing = pos
			}
		}
		pos = next
	}
	return drawing
}

// readSections walks the sections from the drawing heading on: the plugin's
// others are collected into f.kept verbatim, up to the `%%` that closes them
// or the next heading, and the scene under `## Drawing` is returned decoded.
// Everything else there is the scene's to rewrite.
func readSections(body []byte, f *File) (string, error) {
	var kept bytes.Buffer
	inside := false
	for pos := 0; pos < len(body); {
		line, next := nextLine(body, pos)
		text := lineText(line)
		if text == drawingHeading {
			lang, content, ok := sceneBlock(body[next:])
			if !ok {
				return "", ErrNoDrawing
			}
			f.kept = kept.Bytes()
			return decodeBlock(lang, content)
		}
		switch {
		case pluginHeadings[text]:
			inside = true
		case text == "%%" || strings.HasPrefix(text, "#"):
			inside = false
		}
		if inside {
			kept.Write(body[pos:next])
		}
		pos = next
	}
	return "", ErrNoDrawing
}

// sceneBlock is the first fenced block in body, the lines under the drawing
// heading, when its language is one the plugin reads a scene from; a block
// of another language is none, as it is to the plugin's first reading.
func sceneBlock(body []byte) (lang string, content []byte, ok bool) {
	for pos := 0; pos < len(body); {
		line, next := nextLine(body, pos)
		if lang, fence := fenceLang(line); fence {
			if lang != compressedLang && lang != jsonLang {
				return "", nil, false
			}
			return lang, fenceContent(body, next), true
		}
		pos = next
	}
	return "", nil, false
}

// fenceContent is a block's content, from the line after its opening fence to
// a closing fence or, when there is none, to the end of the file, which the
// plugin reads too.
func fenceContent(body []byte, from int) []byte {
	for pos := from; pos < len(body); {
		line, next := nextLine(body, pos)
		if _, fence := fenceLang(line); fence {
			return body[from:pos]
		}
		pos = next
	}
	return body[from:]
}

// decodeBlock is the scene a block holds: JSON as it is, or compressed
// through Decompress, which is ErrBrokenDrawing when lz-string cannot read
// it. A stream that gives the empty string is left for ParseScene to refuse.
func decodeBlock(lang string, content []byte) (string, error) {
	if lang == jsonLang {
		return string(content), nil
	}
	scene, ok := Decompress(string(content))
	if !ok {
		return "", ErrBrokenDrawing
	}
	return scene, nil
}

// fenceLang is a line's language when it opens a fenced block.
func fenceLang(line []byte) (string, bool) {
	s := strings.TrimLeft(lineText(line), " \t")
	if !strings.HasPrefix(s, "```") {
		return "", false
	}
	return strings.TrimSpace(s[3:]), true
}

// nextLine is the line at pos without its terminator, and the offset after
// the terminator.
func nextLine(b []byte, pos int) (line []byte, next int) {
	if i := bytes.IndexByte(b[pos:], '\n'); i >= 0 {
		return b[pos : pos+i], pos + i + 1
	}
	return b[pos:], len(b)
}

// lineText is a line without the carriage return of a CRLF ending.
func lineText(line []byte) string { return strings.TrimSuffix(string(line), "\r") }

// hasKey reports whether the front matter of n carries key. The note package
// does not tell, so its YAML is read once more.
func hasKey(n note.Note, key string) bool {
	var doc yaml.Node
	head := bytes.TrimPrefix(n.Raw[:len(n.Raw)-len(n.Body)], []byte("\xef\xbb\xbf"))
	if err := yaml.Unmarshal(head, &doc); err != nil || len(doc.Content) == 0 {
		return false
	}
	for i := 0; i+1 < len(doc.Content[0].Content); i += 2 {
		if doc.Content[0].Content[i].Value == key {
			return true
		}
	}
	return false
}
