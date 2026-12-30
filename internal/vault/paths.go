package vault

import (
	"errors"
	"os"
	"path"
	"path/filepath"
	"strings"
)

var (
	ErrOutside     = errors.New("path is outside the vault; use a path relative to the vault root")
	ErrIgnored     = errors.New("path is in an ignored location (sync, trash or Obsidian settings); choose a different path")
	ErrNotMarkdown = errors.New("only Markdown notes and .excalidraw.md drawings are supported; use a path ending in .md or .excalidraw.md")
)

// DefaultIgnore lists the built-in patterns. A trailing "/" matches a
// directory segment anywhere in the path; other patterns match any single
// segment via path.Match. A pattern with a "/" before its last character
// (e.g. "Private/Journal/") is a vault-relative path prefix instead.
// ".obsight-*.tmp" covers our own atomic-write temp files.
var DefaultIgnore = []string{
	".obsidian/", ".trash/", ".stversions/",
	".stfolder",
	"*.sync-conflict-*",
	".syncthing.*.tmp", "~syncthing~*.tmp",
	".obsight-*.tmp",
}

// Ignored reports whether any segment of rel matches an ignore pattern.
// Non-Markdown files are not covered here; Resolve and Walk handle those.
func (v *Vault) Ignored(rel string) bool {
	cleaned := path.Clean(filepath.ToSlash(rel))
	for _, pat := range v.Ignore {
		pat = strings.TrimSuffix(pat, "/")
		if strings.Contains(pat, "/") && (cleaned == pat || strings.HasPrefix(cleaned, pat+"/")) {
			return true
		}
	}
	for _, seg := range strings.Split(cleaned, "/") {
		for _, pat := range v.Ignore {
			pat = strings.TrimSuffix(pat, "/")
			if strings.Contains(pat, "/") {
				continue
			}
			if ok, _ := path.Match(pat, seg); ok {
				return true
			}
		}
	}
	return false
}

// clean returns a normalised vault-relative slash path, or ErrOutside.
func clean(rel string) (string, error) {
	rel = filepath.ToSlash(rel)
	if strings.HasPrefix(rel, "/") || filepath.IsAbs(rel) {
		return "", ErrOutside
	}
	c := path.Clean(rel)
	if c == ".." || strings.HasPrefix(c, "../") {
		return "", ErrOutside
	}
	return c, nil
}

// Resolve maps a vault-relative note path to an absolute path, refusing
// anything outside the vault, ignored, or not Markdown.
func (v *Vault) Resolve(rel string) (string, error) {
	c, err := clean(rel)
	if err != nil {
		return "", err
	}
	if v.Ignored(c) {
		return "", ErrIgnored
	}
	if !strings.HasSuffix(c, ".md") {
		return "", ErrNotMarkdown
	}
	abs := filepath.Join(v.Root, filepath.FromSlash(c))
	if err := v.checkSymlinks(abs); err != nil {
		return "", err
	}
	return abs, nil
}

// checkSymlinks resolves the deepest existing ancestor of abs (abs itself,
// or the nearest parent for a note not yet created) and requires it to stay
// under the vault root.
func (v *Vault) checkSymlinks(abs string) error {
	for p := abs; ; p = filepath.Dir(p) {
		if _, err := os.Lstat(p); err != nil {
			if p == v.Root || filepath.Dir(p) == p {
				return nil
			}
			continue
		}
		real, err := filepath.EvalSymlinks(p)
		if err != nil {
			return ErrOutside
		}
		if real != v.Root && !strings.HasPrefix(real, v.Root+string(filepath.Separator)) {
			return ErrOutside
		}
		return nil
	}
}
