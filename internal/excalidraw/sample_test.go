package excalidraw

import (
	"slices"
	"testing"
	"time"
)

var buildNow = time.UnixMilli(1_800_000_000_000)

// sample has one element of each kind. Only work is positioned, below and
// right of check, so that the elbow between them bends: between two shapes
// on one row an elbow is a straight line, by Excalidraw's design.
func sample() []Element {
	return []Element{
		{ID: "start", Type: "ellipse", Text: "Start", Fill: "green"},
		{ID: "check", Type: "diamond", Text: "Valid?", Group: "flow"},
		{ID: "work", Type: "rectangle", Text: "Do the work", Group: "flow", X: ptr(480.0), Y: ptr(200.0)},
		{Type: "arrow", From: "start", To: "check", Text: "go"},
		{Type: "arrow", From: "check", To: "work", Route: "elbow", Arrows: "both"},
		{Type: "text", Text: "A note"},
	}
}

func mustBuild(t *testing.T, els []Element, opt Options) Envelope {
	t.Helper()
	env, err := Build(els, opt, NewEnvelope(nil), buildNow)
	if err != nil {
		t.Fatal(err)
	}
	return env
}
func byID(env Envelope, id string) Raw {
	for _, r := range env.Elements {
		if r["id"] == id {
			return r
		}
	}
	return nil
}
func textOf(env Envelope, id string) Raw {
	for _, r := range env.Elements {
		if r["containerId"] == id && r["type"] == "text" {
			return r
		}
	}
	return nil
}
func labelOf(env Envelope) Raw { // the text bound to a connector
	for _, r := range env.Elements {
		if c := r["containerId"]; c != nil && byID(env, c.(string))["type"] == "arrow" {
			return r
		}
	}
	return nil
}
func boundArrow(env Envelope) Raw { // the first arrow
	for _, r := range env.Elements {
		if r["type"] == "arrow" {
			return r
		}
	}
	return nil
}
func image(id string) Raw {
	return Raw{"id": id, "type": "image", "x": 0.0, "y": 0.0, "width": 100.0, "height": 100.0, "isDeleted": false}
}
func stroke(id string) Raw {
	return Raw{"id": id, "type": "freedraw", "x": 0.0, "y": 0.0, "width": 10.0, "height": 10.0, "isDeleted": false}
}
func num(raw Raw, key string) float64 {
	f, _ := raw[key].(float64)
	return f
}
func sortedKeys(raw Raw) []string {
	keys := make([]string, 0, len(raw))
	for k := range raw {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}
