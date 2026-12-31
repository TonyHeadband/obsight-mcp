package server

import (
	"bytes"
	"encoding/json"
	"sort"

	"github.com/TonyHeadband/obsight-mcp/internal/note"
)

// toProperties turns the decoded properties object into pairs in the client's
// order, which is the order Obsidian's Properties panel lists them in. A
// decoded map has no order; when the raw arguments do not give one, the keys
// are sorted. A nil map is nil: no properties were given.
func toProperties(m map[string]any, order []string) note.Properties {
	if m == nil {
		return nil
	}
	if len(order) != len(m) {
		order = make([]string, 0, len(m))
		for k := range m {
			order = append(order, k)
		}
		sort.Strings(order)
	}
	out := make(note.Properties, 0, len(m))
	for _, k := range order {
		out = append(out, note.Property{Key: k, Value: m[k]})
	}
	return out
}

// propertyOrder lists the keys of the properties object in the arguments as
// the client wrote them, or nil when they cannot be read.
func propertyOrder(args json.RawMessage) []string {
	dec := json.NewDecoder(bytes.NewReader(args))
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		return nil
	}
	for dec.More() {
		tok, err := dec.Token()
		if err != nil {
			return nil
		}
		key, _ := tok.(string)
		var value json.RawMessage
		if err := dec.Decode(&value); err != nil {
			return nil
		}
		if key == "properties" {
			return objectKeys(value)
		}
	}
	return nil
}

// objectKeys lists the keys of a JSON object in order; a value that is not an
// object gives nil.
func objectKeys(raw json.RawMessage) []string {
	dec := json.NewDecoder(bytes.NewReader(raw))
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		return nil
	}
	var keys []string
	for dec.More() {
		tok, err := dec.Token()
		if err != nil {
			return keys
		}
		key, _ := tok.(string)
		var skip json.RawMessage
		if err := dec.Decode(&skip); err != nil {
			return keys
		}
		keys = append(keys, key)
	}
	return keys
}
