package note

import (
	"errors"
	"strings"
	"testing"
)

func TestMarshalIndentsListsLikeRender(t *testing.T) {
	b, err := Marshal(struct{ Tags []string }{[]string{"a", "b"}})
	if err != nil || string(b) != "tags:\n  - a\n  - b\n" {
		t.Fatalf("%q %v", b, err)
	}
}

func TestSetPropertiesReplace(t *testing.T) {
	n := Parse([]byte("---\nauthor: hermes\ntags: []\ntype: old\nkeep: 1\n---\nbody\n"))
	n.SetProperties(Properties{{"type", "service"}, {"urls", []any{"a", "b"}}, {"port", float64(8080)}, {"tls", true}, {"version", "1.2"}}, false)
	want := "---\nauthor: hermes\ntags: []\ntype: service\nurls:\n  - a\n  - b\nport: 8080\ntls: true\nversion: \"1.2\"\n---\nbody\n"
	if got := string(n.Render()); got != want {
		t.Fatalf("got %q\nwant %q", got, want)
	}
}

func TestSetPropertiesMergeKeepsPositionAppendsNew(t *testing.T) {
	n := Parse([]byte("---\nauthor: hermes\ntype: old\n---\nbody\n"))
	n.SetProperties(Properties{{"exposure", "public-edge"}, {"type", "service"}}, true)
	want := "---\nauthor: hermes\ntype: service\nexposure: public-edge\n---\nbody\n"
	if got := string(n.Render()); got != want {
		t.Fatalf("got %q\nwant %q", got, want)
	}
}

func TestSetPropertiesClearKeepsReservedAndFootComment(t *testing.T) {
	n := Parse([]byte("---\nauthor: hermes\ntags: []\ntype: service\n# foot\n---\nbody\n"))
	n.SetProperties(Properties{}, false)
	want := "---\nauthor: hermes\ntags: []\n# foot\n---\nbody\n"
	if got := string(n.Render()); got != want {
		t.Fatalf("got %q\nwant %q", got, want)
	}
}

func TestSetPropertiesIgnoredWithoutValidFrontMatter(t *testing.T) {
	for _, in := range []string{"plain\n", "---\nauthor: [oops\n---\nbody"} {
		n := Parse([]byte(in))
		n.SetProperties(Properties{{"type", "service"}}, false)
		n.Delete("author")
		if got := string(n.Render()); got != in {
			t.Fatalf("got %q, want %q", got, in)
		}
	}
}

func TestPropertyKeysThatLookLikeTypesStayQuoted(t *testing.T) {
	n := Parse([]byte("---\nauthor: hermes\n---\n"))
	n.SetProperties(Properties{{"1", "x"}, {"true", "w"}, {"2026", "z"}}, false)
	out := string(n.Render())
	if !strings.Contains(out, "\"1\": x\n\"true\": w\n\"2026\": z\n") {
		t.Fatalf("got %q", out)
	}
	if again := string(Parse([]byte(out)).Render()); again != out {
		t.Fatalf("not a fixed point: %q", again)
	}
}

func TestDeleteKeepsFootCommentAtEnd(t *testing.T) {
	n := Parse([]byte("---\nauthor: hermes\ntags: []\ntype: service\n# foot\n---\nbody\n"))
	n.Delete("type")
	want := "---\nauthor: hermes\ntags: []\n# foot\n---\nbody\n"
	if got := string(n.Render()); got != want {
		t.Fatalf("got %q\nwant %q", got, want)
	}
}

func TestDeleteAbsentKeyChangesNothing(t *testing.T) {
	in := "---\nauthor: hermes\ntags: []\n---\nbody\n"
	n := Parse([]byte(in))
	n.Delete("type")
	if got := string(n.Render()); got != in {
		t.Fatalf("got %q", got)
	}
}

func TestValidate(t *testing.T) {
	ok := Properties{{"type", "service"}, {"port", float64(8080)}, {"tls", true}, {"urls", []any{"a"}}, {"aliases", []string{"x"}}}
	if err := ok.Validate(); err != nil {
		t.Fatalf("valid properties refused: %v", err)
	}
	cases := []struct {
		p           Properties
		key, reason string
	}{
		{Properties{{"tags", "x"}}, "tags", "the server owns"},
		{Properties{{"", "x"}}, "", "empty"},
		{Properties{{"o", map[string]any{"k": 1}}}, "o", "not an object"},
		{Properties{{"n", nil}}, "n", "not null"},
		{Properties{{"l", []any{"a", float64(1)}}}, "l", "list with a number"},
	}
	for _, c := range cases {
		var pe *PropertyError
		if err := c.p.Validate(); !errors.As(err, &pe) || pe.Key != c.key || !strings.Contains(pe.Reason, c.reason) {
			t.Errorf("%v: got %v", c.p, err)
		}
	}
}
