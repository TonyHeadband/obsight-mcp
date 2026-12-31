// Package note parses Markdown notes with optional YAML front matter and
// renders them back without disturbing bytes that were not edited.
package note

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"strings"

	"go.yaml.in/yaml/v3"
)

// HumanAuthor is the author name of notes with no author of their own.
const HumanAuthor = "human"

type Kind string

const (
	KindKnowledge Kind = "knowledge"
	KindMemory    Kind = "memory"
	KindNone      Kind = "none"
)

var bom = []byte("\xef\xbb\xbf")

type Note struct {
	Raw            []byte
	Body           []byte
	HasFrontMatter bool
	FrontMatterOK  bool
	fm             *yaml.Node
	doc            *yaml.Node

	// Layout captured at parse time so Render can rebuild the front matter
	// after Set while keeping the file's own conventions.
	bom       []byte
	eol       string
	closeTerm string
	dirty     bool
}

// Parse never fails. Front matter exists only when the file starts (after an
// optional BOM) with a "---" line and a later line is exactly "---".
func Parse(raw []byte) Note {
	n := Note{Raw: raw, Body: raw}
	rest := raw
	if bytes.HasPrefix(rest, bom) {
		n.bom = bom
		rest = rest[len(bom):]
	}

	switch {
	case bytes.HasPrefix(rest, []byte("---\r\n")):
		n.eol = "\r\n"
	case bytes.HasPrefix(rest, []byte("---\n")):
		n.eol = "\n"
	default:
		return n
	}
	start := len(n.bom) + 3 + len(n.eol)

	pos := start
	for pos <= len(raw) {
		end := bytes.IndexByte(raw[pos:], '\n')
		lineEnd, next := len(raw), len(raw)
		if end >= 0 {
			lineEnd, next = pos+end, pos+end+1
		}
		line := raw[pos:lineEnd]
		term := string(raw[lineEnd:next])
		if bytes.HasSuffix(line, []byte("\r")) {
			line = line[:len(line)-1]
			term = "\r" + term
		}
		if string(line) == "---" {
			n.HasFrontMatter = true
			n.closeTerm = term
			n.Body = raw[next:]
			n.parseYAML(raw[start:pos])
			return n
		}
		if end < 0 {
			break
		}
		pos = next
	}
	return n
}

func (n *Note) parseYAML(src []byte) {
	var doc yaml.Node
	if err := yaml.Unmarshal(src, &doc); err != nil {
		return
	}
	switch {
	case doc.Kind == 0:
		n.fm = &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
		n.doc = &yaml.Node{Kind: yaml.DocumentNode, Content: []*yaml.Node{n.fm}}
	case doc.Kind == yaml.DocumentNode && len(doc.Content) == 1 && doc.Content[0].Kind == yaml.MappingNode:
		n.fm = doc.Content[0]
		n.doc = &doc
	default:
		return
	}
	n.FrontMatterOK = true
}

func (n Note) lookup(key string) *yaml.Node {
	if n.fm == nil {
		return nil
	}
	for i := 0; i+1 < len(n.fm.Content); i += 2 {
		if n.fm.Content[i].Value == key {
			return n.fm.Content[i+1]
		}
	}
	return nil
}

func (n Note) Author() string {
	v := n.lookup("author")
	if v == nil || v.Kind != yaml.ScalarNode || v.Tag == "!!null" {
		return ""
	}
	return strings.TrimSpace(v.Value)
}

// Kind reports the hindsight kind; the bool is true only when the key is set
// to a valid value. Anything else falls back to KindKnowledge.
func (n Note) Kind() (Kind, bool) {
	v := n.lookup("hindsight")
	if v == nil || v.Kind != yaml.ScalarNode {
		return KindKnowledge, false
	}
	switch k := Kind(strings.TrimSpace(v.Value)); k {
	case KindKnowledge, KindMemory, KindNone:
		return k, true
	}
	return KindKnowledge, false
}

func (n Note) Tags() []string {
	v := n.lookup("tags")
	if v == nil {
		return nil
	}
	switch v.Kind {
	case yaml.ScalarNode:
		if v.Value == "" {
			return nil
		}
		return []string{v.Value}
	case yaml.SequenceNode:
		var tags []string
		for _, c := range v.Content {
			if c.Kind == yaml.ScalarNode && c.Value != "" {
				tags = append(tags, c.Value)
			}
		}
		return tags
	}
	return nil
}

// Set replaces key's value in place, or appends the key, leaving other keys in
// order. It does nothing unless the front matter parsed successfully, so
// human-owned or malformed notes are never rewritten.
func (n *Note) Set(key string, value any) {
	if !n.FrontMatterOK {
		return
	}
	var vn yaml.Node
	if err := vn.Encode(value); err != nil {
		return
	}
	n.set(key, &vn)
}

func (n *Note) set(key string, vn *yaml.Node) {
	n.dirty = true
	for i := 0; i+1 < len(n.fm.Content); i += 2 {
		if n.fm.Content[i].Value == key {
			old := n.fm.Content[i+1]
			vn.HeadComment, vn.LineComment, vn.FootComment = old.HeadComment, old.LineComment, old.FootComment
			n.fm.Content[i+1] = vn
			return
		}
	}
	newKey := &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key}
	// A trailing comment block hangs off the last key; carry it to the new
	// last key so it stays at the end of the front matter.
	if c := n.fm.Content; len(c) >= 2 {
		newKey.FootComment, c[len(c)-2].FootComment = c[len(c)-2].FootComment, ""
	}
	n.fm.Content = append(n.fm.Content, newKey, vn)
}

// Render returns the original bytes untouched unless Set changed something;
// then only the front matter is re-encoded, keeping BOM, line endings and body.
func (n Note) Render() []byte {
	if !n.dirty {
		return n.Raw
	}
	fm, err := Marshal(n.doc)
	if err != nil {
		return n.Raw
	}
	if len(n.fm.Content) == 0 {
		fm = nil
	}
	if n.eol == "\r\n" {
		fm = bytes.ReplaceAll(fm, []byte("\n"), []byte("\r\n"))
	}

	var out bytes.Buffer
	out.Write(n.bom)
	out.WriteString("---" + n.eol)
	out.Write(fm)
	closeTerm := n.closeTerm
	if closeTerm == "" && len(n.Body) > 0 {
		// The fence ended the file; a new body must not run into it.
		closeTerm = n.eol
	}
	out.WriteString("---" + closeTerm)
	out.Write(n.Body)
	return out.Bytes()
}

// Marshal writes v as YAML the way Render writes front matter, at the same
// indent: a note created with it is a fixed point of its own updates. yaml.Marshal
// indents block lists by 4 and Render by 2, so a created note's tags used to
// change on its first update.
func Marshal(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	enc.Close()
	return buf.Bytes(), nil
}

func Hash(raw []byte) string {
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}
