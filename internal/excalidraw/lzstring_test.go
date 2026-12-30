package excalidraw

import (
	"strings"
	"testing"
)

func TestLZStringVectors(t *testing.T) {
	// plain, compressed: produced by lz-string 1.5.0 (npm), not by this code.
	vectors := [][2]string{
		{"", "Q==="},
		{"a", "IZA="},
		{"hello hello hello", "BYUwNmD2AEoTcpA="},
		{`{"type":"excalidraw","version":2,"elements":[],"appState":{},"files":{}}`,
			"N4IgLgngDgpiBcIYA8DGBDANgSwCYCd0B3EAGhADcZ8BnbAewDsEAmcmTGAWxkbBoQBtALrl0UKAGUw6MHHjAAvuQBm2TgIWLFQA"},
		{`{"type":"excalidraw","version":2,"source":"https://github.com/zsviczian/obsidian-excalidraw-plugin/releases/tag2.23.2","elements":[{"id":"QH1j21mbQR2k3oNUu3nzm","type":"rectangle","x":0,"y":0,"width":200,"height":100,"text":"Irrigation ⚠ planée — naïve","fontSize":20}],"appState":{"theme":"light"},"files":{}}`,
			"N4IgLgngDgpiBcIYA8DGBDANgSwCYCd0B3EAGhADcZ8BnbAewDsEAmcm+gV31TkQAswYKDXgB6MQHNsYfpwBGAOlT0AtmIBeNCtlQbs6RmPry6uA4wC0KDDgLFLUTJ2lH8MTDHQ0YNMWHRJFkUWAGYQsiRPVRhGMBoEAG1QPAQQAEUACQBGACsWbNV5dIAlFgBrUPoAOQBVTlDGDVVIyFg091QAxklPSOQEAAZyCCHyIjxZVkHhkH4YbElBBGyZ8jAUMDSASXx8RfQwBkYAAkACshOnQwBLmBPAFAITxnQAe6pIgDMmMABlbA0+CxBgBfAC65HQUCgPwCGwQoFkMBiaRwSy2wPIH2wngS8GAwOBQA==="},
	}
	for _, v := range vectors {
		if got, ok := Decompress(v[1]); !ok || got != v[0] {
			t.Errorf("Decompress of %q = %q, %v", v[1][:min(20, len(v[1]))], got, ok)
		}
		if got := Compress(v[0]); got != v[1] {
			t.Errorf("Compress(%q) = %q, want %q", v[0], got, v[1])
		}
	}
}

func TestLZStringMoreVectors(t *testing.T) {
	// Also produced by lz-string 1.5.0 (npm), for paths the vectors above
	// miss: a code the decoder has not added yet (aaa, abab...), surrogate
	// pairs, units 0 to 2 and the 255/256 boundary between 8 and 16 bits.
	vectors := [][2]string{
		{"aaa", "IYo="},
		{"ababababab", "IYI17Eg="},
		{"emoji 😀 and 𝄞 and 𠀋 end", "KYWw9gVglgBIvBuAA9mBDAdgExoFg3B4uyjMgAhuDQOzMBkA"},
		{"\x00\x01\x02 control units", "AAQAQABAxg9gdgFwE4wDYQK5wJYIM5A="},
		{"ÿĀþÿ boundary", "P+AEAH/ABARg9grgOwCYEMBOBPIA"},
	}
	for _, v := range vectors {
		if got, ok := Decompress(v[1]); !ok || got != v[0] {
			t.Errorf("Decompress of %q = %q, %v", v[1], got, ok)
		}
		if got := Compress(v[0]); got != v[1] {
			t.Errorf("Compress(%q) = %q, want %q", v[0], got, v[1])
		}
	}
}

func TestDecompressWhitespaceAndGarbage(t *testing.T) {
	v := "N4IgLgngDgpiBcIYA8DGBDANgSwCYCd0B3EAGhADcZ8BnbAewDsEAmcmTGAWxkbBoQBtALrl0UKAGUw6MHHjAAvuQBm2TgIWLFQA"
	if _, ok := Decompress(strings.Join(SplitCompressed(v), "\n\n")); !ok {
		t.Fatal("a block split into lines with blank lines between must decompress")
	}
	if _, ok := Decompress("not lz-string!!"); ok {
		t.Fatal("garbage must not decompress")
	}
}

func TestDecompressRefused(t *testing.T) {
	for _, s := range []string{"", "  \n\t", "/===", "+===", "xDVA"} {
		if _, ok := Decompress(s); ok {
			t.Errorf("Decompress(%q) accepted", s)
		}
	}
}

func TestDecompressTruncatedStream(t *testing.T) {
	// lz-string reads the padding as zero bits and only gives up when the
	// input runs out before the end marker; then it answers "" rather than null.
	cases := map[string]string{"IZ": "a", "IYo": "aaa", "IY": ""}
	for s, want := range cases {
		if got, ok := Decompress(s); !ok || got != want {
			t.Errorf("Decompress(%q) = %q, %v; want %q, true", s, got, ok, want)
		}
	}
}

func TestSplitCompressed(t *testing.T) {
	got := SplitCompressed(strings.Repeat("x", 600))
	if len(got) != 3 || len(got[0]) != 256 || len(got[1]) != 256 || len(got[2]) != 88 {
		t.Fatalf("lines = %d with lengths %v", len(got), got)
	}
	if l := SplitCompressed(""); len(l) != 0 {
		t.Fatalf("empty input gives %v", l)
	}
}
