package vault

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/TonyHeadband/obsight-mcp/internal/note"
)

var (
	ErrExists   = errors.New("a note already exists at that path; choose another path")
	ErrNotOwner = errors.New("this note belongs to a person; agents change only notes an agent wrote")
	ErrStale    = errors.New("note changed since you read it; read it again")
	ErrNotFound = errors.New("no note at that path; check the path")
	ErrNoFolder = errors.New("no folder at that path; check the path")
	ErrNoTarget = errors.New("choose the folder this note belongs to, or an exact path; ask the user when you cannot tell")
)

type CreateInput struct {
	// Path wins; without it the note goes to Folder under a slug of Title.
	Path, Folder, Title, Body, Source string
	Tags                              []string
	Hindsight                         note.Kind
	Properties                        note.Properties
}

// frontMatter fixes the key order of newly created notes and drawings.
type frontMatter struct {
	Author     string    `yaml:"author"`
	Created    time.Time `yaml:"created"`
	Updated    time.Time `yaml:"updated"`
	Source     string    `yaml:"source"`
	Hindsight  note.Kind `yaml:"hindsight,omitempty"`
	Tags       []string  `yaml:"tags"`
	Excalidraw string    `yaml:"excalidraw-plugin,omitempty"`
}

const maxSlug = 80

func slug(title string, now time.Time) string {
	var b strings.Builder
	pendingDash := false
	for _, r := range strings.ToLower(title) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			if pendingDash && b.Len() > 0 {
				b.WriteByte('-')
			}
			pendingDash = false
			b.WriteRune(r)
		} else {
			pendingDash = true
		}
	}
	s := []rune(b.String())
	if len(s) > maxSlug {
		s = s[:maxSlug]
	}
	if out := strings.Trim(string(s), "-"); out != "" {
		return out
	}
	return "note-" + now.Format("20060102-150405")
}

// target is where a new file goes: at exact, or else under folder (ErrNoTarget
// without either) in a slug of title with ext as its ending; resolved, and
// normalised as the path the caller gets back.
func (v *Vault) target(exact, folder, title, ext string, now time.Time) (rel, abs string, err error) {
	rel = exact
	if rel == "" {
		folder = strings.TrimSpace(folder)
		if folder == "" {
			return "", "", ErrNoTarget
		}
		rel = path.Join(folder, slug(title, now)+ext)
	}
	if abs, err = v.Resolve(rel); err != nil {
		return "", "", err
	}
	if rel, err = clean(rel); err != nil {
		return "", "", err
	}
	return rel, abs, nil
}

// Create writes a new note authored by author and never overwrites an existing file.
// Its front matter is the reserved keys, then the properties in the order given.
func (v *Vault) Create(author string, in CreateInput, now time.Time) (rel, hash string, err error) {
	if IsDrawing(in.Path) {
		return "", "", ErrDrawingPath
	}
	if err := in.Properties.Validate(); err != nil {
		return "", "", err
	}
	rel, abs, err := v.target(in.Path, in.Folder, in.Title, ".md", now)
	if err != nil {
		return "", "", err
	}
	if _, err := os.Lstat(abs); err == nil {
		return "", "", fmt.Errorf("%q: %w", rel, ErrExists)
	}

	tags := in.Tags
	if tags == nil {
		tags = []string{}
	}
	fm, err := note.Marshal(frontMatter{Author: author, Created: now.Truncate(time.Second), Updated: now.Truncate(time.Second), Source: in.Source, Hindsight: in.Hindsight, Tags: tags})
	if err != nil {
		return "", "", err
	}
	body := in.Body
	if in.Title != "" {
		body = "# " + in.Title + "\n\n" + body
	}
	if body != "" && !strings.HasSuffix(body, "\n") {
		body += "\n"
	}
	// The note is built as it will be written, then given its properties, so
	// Render returns it whole whether or not a property changed anything.
	n := note.Parse(bytes.Join([][]byte{[]byte("---\n"), fm, []byte("---\n"), []byte(body)}, nil))
	n.SetProperties(in.Properties, false)
	data := n.Render()

	if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
		return "", "", err
	}
	if err := writeNew(v, abs, data, 0o644); err != nil {
		return "", "", fmt.Errorf("%q: %w", rel, err)
	}
	return rel, note.Hash(data), nil
}

// isAgent reports whether name is one of the configured agents.
func (v *Vault) isAgent(name string) bool { return name != "" && v.AgentNames[name] }

// owned reads rel and enforces the write rules: the caller and the note's
// author must both be agents (checked first so non-owners learn nothing
// about freshness) and the caller must have read the current bytes.
func (v *Vault) owned(author, rel, expectedHash string) (abs string, raw []byte, mode fs.FileMode, err error) {
	abs, err = v.Resolve(rel)
	if err != nil {
		return "", nil, 0, err
	}
	if fi, err := os.Lstat(abs); err == nil && fi.Mode()&fs.ModeSymlink != 0 {
		return "", nil, 0, fmt.Errorf("%q is a link to another file; edit the file it points to: %w", rel, ErrNotOwner)
	}
	raw, err = os.ReadFile(abs)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return "", nil, 0, fmt.Errorf("%q: %w", rel, ErrNotFound)
		}
		return "", nil, 0, err
	}
	fi, err := os.Stat(abs)
	if err != nil {
		return "", nil, 0, err
	}
	if !v.isAgent(author) || !v.isAgent(note.Parse(raw).Author()) {
		return "", nil, 0, fmt.Errorf("%q: %w", rel, ErrNotOwner)
	}
	if note.Hash(raw) != expectedHash {
		return "", nil, 0, fmt.Errorf("%q: %w", rel, ErrStale)
	}
	return abs, raw, fi.Mode().Perm(), nil
}

// Update changes a note the caller wrote. With appendOnly, text is added after
// the existing bytes and nothing before it, front matter included, is touched.
// Otherwise the body is replaced and only `updated` changes in the front matter.
// Properties are written after `updated`: nil leaves them as they are, and
// otherwise they replace the note's own, or merge into them under appendOnly.
func (v *Vault) Update(author, rel, expectedHash, body string, appendOnly bool, props note.Properties, now time.Time) (string, error) {
	if IsDrawing(rel) {
		return "", ErrDrawingPath
	}
	abs, raw, mode, err := v.owned(author, rel, expectedHash)
	if err != nil {
		return "", err
	}
	if err := props.Validate(); err != nil {
		return "", err
	}
	n := note.Parse(raw)
	n.Set("updated", now.Truncate(time.Second))
	if props != nil {
		n.SetProperties(props, appendOnly)
	}
	if appendOnly {
		sep := "\n"
		if bytes.Contains(raw, []byte("\r\n")) {
			sep = "\r\n"
		}
		n.Body = append(append(append([]byte{}, n.Body...), sep...), body...)
	} else {
		n.Body = []byte(body)
	}
	data := n.Render()
	// The hash was checked on read; a sync edit landing before the rename is an accepted race.
	if err := writeAtomic(abs, data, mode); err != nil {
		return "", err
	}
	return note.Hash(data), nil
}

// Move renames a note or a drawing the caller wrote; front matter is left
// alone. A file keeps its kind: under a plain .md name the plugin does not
// take a drawing for one, and under .excalidraw.md the server takes a note
// for a drawing with no drawing section.
func (v *Vault) Move(author, from, to, expectedHash string) error {
	src, _, _, err := v.owned(author, from, expectedHash)
	if err != nil {
		return err
	}
	dst, err := v.Resolve(to)
	if err != nil {
		return err
	}
	if IsDrawing(from) != IsDrawing(to) {
		return ErrDrawingName
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	if v.beforeMove != nil {
		v.beforeMove(dst)
	}
	if err := moveNoReplace(src, dst); err != nil {
		if errors.Is(err, fs.ErrExist) {
			return fmt.Errorf("%q: %w", to, ErrExists)
		}
		return err
	}
	return nil
}

// linkMove is the fallback when RENAME_NOREPLACE is unavailable. A sync tool
// renaming a new version over src between the link and the remove would lose
// that version; accepted on this path only.
func linkMove(src, dst string) error {
	if err := os.Link(src, dst); err != nil {
		return err
	}
	return os.Remove(src)
}

// writeNew publishes data at dst only if nothing is there; moveNoReplace
// fails with EEXIST instead of overwriting.
func writeNew(v *Vault, dst string, data []byte, mode fs.FileMode) error {
	tmp, err := writeTemp(dst, data, mode)
	if err != nil {
		return err
	}
	defer os.Remove(tmp)
	if v.beforeMove != nil {
		v.beforeMove(dst)
	}
	if err := moveNoReplace(tmp, dst); err != nil {
		if errors.Is(err, fs.ErrExist) {
			return ErrExists
		}
		return err
	}
	return nil
}

// writeAtomic writes next to dst and renames over it so readers and sync
// tools never see a partial file.
func writeAtomic(dst string, data []byte, mode fs.FileMode) error {
	tmp, err := writeTemp(dst, data, mode)
	if err != nil {
		return err
	}
	if err := os.Rename(tmp, dst); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}

// writeTemp writes a synced temp file beside dst and returns its path.
func writeTemp(dst string, data []byte, mode fs.FileMode) (string, error) {
	f, err := os.CreateTemp(filepath.Dir(dst), ".obsight-*.tmp")
	if err != nil {
		return "", err
	}
	tmp := f.Name()
	ok := false
	defer func() {
		if !ok {
			os.Remove(tmp)
		}
	}()
	if _, err := f.Write(data); err != nil {
		f.Close()
		return "", err
	}
	if err := f.Chmod(mode); err != nil {
		f.Close()
		return "", err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return "", err
	}
	if err := f.Close(); err != nil {
		return "", err
	}
	ok = true
	return tmp, nil
}

type Conflict struct{ Path, NoteFor string }

var conflictName = regexp.MustCompile(`^(.+)\.sync-conflict-\d{8}-\d{6}-[^.]+(\.md)$`)

// Conflicts lists Syncthing conflict copies of Markdown notes. They are
// ignored everywhere else, so this walks the vault itself.
func (v *Vault) Conflicts() ([]Conflict, error) {
	var out []Conflict
	err := filepath.WalkDir(v.Root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if p != v.Root && errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			return err
		}
		relOS, err := filepath.Rel(v.Root, p)
		if err != nil || relOS == "." {
			return err
		}
		rel := filepath.ToSlash(relOS)
		if d.IsDir() {
			if v.Ignored(rel) {
				return filepath.SkipDir
			}
			return nil
		}
		m := conflictName.FindStringSubmatch(d.Name())
		if m == nil || v.Ignored(path.Dir(rel)) || v.checkSymlinks(p) != nil {
			return nil
		}
		out = append(out, Conflict{Path: rel, NoteFor: path.Join(path.Dir(rel), m[1]+m[2])})
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out, nil
}
