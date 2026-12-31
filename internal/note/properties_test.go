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

// A comment a person left on a property survives an update that sends the
// property again; only a property the update does not name goes.
func TestSetPropertiesReplaceKeepsCommentsOnSurvivingKeys(t *testing.T) {
	n := Parse([]byte("---\nauthor: hermes\ntags: []\n# why: reviewed by alice\ntype: old # inline\nkeep: 1\n---\nbody\n"))
	n.SetProperties(Properties{{"type", "service"}}, false)
	want := "---\nauthor: hermes\ntags: []\n# why: reviewed by alice\ntype: service # inline\n---\nbody\n"
	if got := string(n.Render()); got != want {
		t.Fatalf("got %q\nwant %q", got, want)
	}
}

// A whole number is written as the integer the caller sent: yaml formats a
// float64 with %g, which turns 1048576 into 1.048576e+06.
func TestSetPropertiesWritesWholeNumbersAsIntegers(t *testing.T) {
	n := Parse([]byte("---\nauthor: hermes\n---\n"))
	n.SetProperties(Properties{{"big", float64(1048576)}, {"half", 0.5}, {"huge", 1e21}, {"neg", float64(-42)}}, false)
	want := "---\nauthor: hermes\nbig: 1048576\nhalf: 0.5\nhuge: 1e+21\nneg: -42\n---\n"
	if got := string(n.Render()); got != want {
		t.Fatalf("got %q\nwant %q", got, want)
	}
}

func TestValidateRefusesAKeyWithAControlCharacter(t *testing.T) {
	var pe *PropertyError
	if err := (Properties{{"a\nb", "x"}}).Validate(); !errors.As(err, &pe) || pe.Key != "a\nb" || !strings.Contains(pe.Reason, "control character") {
		t.Fatalf("got %v", err)
	}
}

// A string YAML reads as a date or a date-time is written plain, which is
// what Obsidian shows as a Date or DateTime property. yaml decides which:
// forcing the tag on anything else would print the tag into the file.
func TestSetPropertiesWritesDatesAsYAMLReadsThem(t *testing.T) {
	n := Parse([]byte("---\nauthor: hermes\n---\n"))
	n.SetProperties(Properties{
		{"date", "2026-01-02"}, {"at", "2026-01-02 10:30:00"}, {"utc", "2026-01-02T10:30:00Z"}, {"offset", "2026-01-02T10:30:00+01:00"},
		{"local", "2026-01-02T10:30:00"}, {"comment", "2026-01-02 # x"}, {"bad", "2026-13-45"}, {"dates", []any{"2026-01-02"}},
	}, false)
	out := string(n.Render())
	for _, want := range []string{"\ndate: 2026-01-02\n", "\nat: 2026-01-02 10:30:00\n", "\nutc: 2026-01-02T10:30:00Z\n", "\noffset: 2026-01-02T10:30:00+01:00\n", "\nlocal: 2026-01-02T10:30:00\n", "\nbad: 2026-13-45\n", "  - \"2026-01-02\"\n"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
	if strings.Contains(out, "!!timestamp") || strings.Contains(out, "date: \"") {
		t.Errorf("a date came out tagged or quoted:\n%s", out)
	}
	again := Parse([]byte(out))
	again.Set("author", "hermes")
	if got := string(again.Render()); got != out {
		t.Errorf("not a fixed point:\n%s", got)
	}
}

func TestIsDate(t *testing.T) {
	for s, want := range map[string]bool{
		"2026-01-02": true, "2026-01-02 10:30:00": true, "2026-01-02T10:30:00Z": true, "2026-01-02T10:30:00+01:00": true, "2026-1-2": true,
		"2026-01-02T10:30:00": false, "2026-01-02 # x": false, "2026-13-45": false, " 2026-01-02": false, "": false, "20260102": false, "true": false,
	} {
		if got := isDate(s); got != want {
			t.Errorf("isDate(%q) = %v", s, got)
		}
	}
}
