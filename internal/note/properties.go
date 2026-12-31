package note

import (
	"fmt"
)

// reserved are the front matter keys the server owns: a property cannot set
// them, and they stay when the agent properties are replaced or cleared.
var reserved = map[string]bool{
	"author": true, "created": true, "updated": true, "source": true, "tags": true, "hindsight": true,
}

// Reserved reports whether key is one the server owns.
func Reserved(key string) bool { return reserved[key] }

// Property is one front matter field an agent sets. Properties keeps the
// caller's order, which is the order Obsidian's Properties panel lists them in.
type Property struct {
	Key   string
	Value any // string, float64, bool or a list of strings
}

// Properties is an ordered set of agent properties; nil means none were given.
type Properties []Property

// PropertyError names a property a call cannot set, and why.
type PropertyError struct {
	Key, Reason string
}

func (e *PropertyError) Error() string {
	return fmt.Sprintf("properties cannot set %q: %s", e.Key, e.Reason)
}

// Validate refuses a reserved or empty key, and a value that is not a string,
// a number, a boolean or a list of strings.
func (p Properties) Validate() error {
	for _, kv := range p {
		switch {
		case kv.Key == "":
			return &PropertyError{Reason: "a property key is not empty"}
		case Reserved(kv.Key):
			return &PropertyError{Key: kv.Key, Reason: "the server owns author, created, updated, source, tags and hindsight (tags go in the tags argument)"}
		}
		if why := badValue(kv.Value); why != "" {
			return &PropertyError{Key: kv.Key, Reason: why}
		}
	}
	return nil
}

// badValue says why v is not a property value, or "" when it is one.
func badValue(v any) string {
	switch v := v.(type) {
	case string, float64, bool, []string:
		return ""
	case []any:
		for _, item := range v {
			if _, ok := item.(string); !ok {
				return "a list of strings, not a list with " + describe(item)
			}
		}
		return ""
	}
	return "a property is a string, a number, a boolean or a list of strings, not " + describe(v)
}

func describe(v any) string {
	switch v.(type) {
	case nil:
		return "null"
	case string:
		return "a string"
	case float64:
		return "a number"
	case bool:
		return "a boolean"
	case []any:
		return "a list"
	}
	return "an object"
}

// Delete removes key from the front matter. A trailing comment block hangs off
// the last key; it moves to the new last key so it stays at the end.
func (n *Note) Delete(key string) {
	if !n.FrontMatterOK {
		return
	}
	for i := 0; i+1 < len(n.fm.Content); i += 2 {
		if n.fm.Content[i].Value != key {
			continue
		}
		if i == len(n.fm.Content)-2 && i >= 2 {
			n.fm.Content[i-2].FootComment, n.fm.Content[i].FootComment = n.fm.Content[i].FootComment, ""
		}
		n.fm.Content = append(n.fm.Content[:i], n.fm.Content[i+2:]...)
		n.dirty = true
		return
	}
}

// SetProperties writes props after the reserved keys. With merge, a key the
// front matter already has keeps its place and a new one goes last; without,
// every key that is not reserved is removed first, so props is the whole set
// in the order given.
func (n *Note) SetProperties(props Properties, merge bool) {
	if !n.FrontMatterOK {
		return
	}
	if !merge {
		var gone []string
		for i := 0; i+1 < len(n.fm.Content); i += 2 {
			if k := n.fm.Content[i].Value; !Reserved(k) {
				gone = append(gone, k)
			}
		}
		for _, k := range gone {
			n.Delete(k)
		}
	}
	for _, p := range props {
		n.Set(p.Key, p.Value)
	}
}
