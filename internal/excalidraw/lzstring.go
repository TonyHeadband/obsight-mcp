// Package excalidraw owns the Obsidian Excalidraw plugin's .excalidraw.md
// format: the compressed scene, the agent-facing elements and the Markdown
// file around them.
package excalidraw

import (
	"strings"
	"unicode"
	"unicode/utf16"
)

// Compress and Decompress port compressToBase64 and decompressFromBase64
// from pieroxy/lz-string 1.5.0 (https://github.com/pieroxy/lz-string), the
// form the Obsidian Excalidraw plugin keeps a scene in, and are checked
// against its output. The npm package declares the MIT licence; its source
// file carries a WTFPL version 2 header. Both permit redistribution and
// modification.

// lzKeyStr is the compressed form's alphabet. Its last character, "=", is
// padding and never written.
const lzKeyStr = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/="

// Compress returns s as LZString.compressToBase64 writes it: a stream of
// codes over UTF-16 code units, six bits to a character, padded with "=" to
// a multiple of four characters.
func Compress(s string) string {
	c := lzCompressor{
		dict:      map[string]int{},
		toCreate:  map[string]bool{},
		enlargeIn: 2,
		dictSize:  3,
		numBits:   2,
	}
	for _, u := range utf16.Encode([]rune(s)) {
		unit := lzUnitKey(u)
		if _, ok := c.dict[unit]; !ok {
			c.dict[unit] = c.dictSize
			c.dictSize++
			c.toCreate[unit] = true
		}
		wc := c.w + unit
		if _, ok := c.dict[wc]; ok {
			c.w = wc
			continue
		}
		c.send()
		c.dict[wc] = c.dictSize
		c.dictSize++
		c.w = unit
	}
	if c.w != "" {
		c.send()
	}
	c.out.writeBits(2, c.numBits) // end of stream
	res := c.out.finish()
	return res + strings.Repeat("=", (4-len(res)%4)%4)
}

// Decompress reverses Compress. All whitespace is removed from s first, so a
// block stored over several lines reads like one line. The bool is false when
// s is empty, when a code names no dictionary entry (lz-string's null), or
// when the first control is 3, which lz-string never writes and does not
// handle. A stream that runs out before its end marker gives the empty
// string, as lz-string does.
func Decompress(s string) (string, bool) {
	s = strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return -1
		}
		return r
	}, s)
	if s == "" {
		return "", false
	}
	d := lzDecompressor{r: newLzBitReader(s), enlargeIn: 4, numBits: 3}
	switch control := d.r.readBits(2); control {
	case 0, 1:
		entry := d.r.readUnit(control)
		d.dict = append(d.dict, nil, nil, nil, entry) // codes 0 to 2 are the controls
		d.w = entry
		d.result = append(d.result, entry...)
	case 2:
		return "", true // the end marker of the empty string
	default:
		// 3 is never written. lz-string carries on from it with an undefined
		// first entry, and answers null, "" or text carrying "undefined", or
		// throws. Refused instead.
		return "", false
	}
	return d.run()
}

// SplitCompressed cuts s, the ASCII output of Compress, into lines of at most
// 256 characters. Empty input gives no lines.
func SplitCompressed(s string) []string {
	var lines []string
	for i := 0; i < len(s); i += 256 {
		lines = append(lines, s[i:min(i+256, len(s))])
	}
	return lines
}

// lzUnitKey is a code unit as the compressor's dictionary keys it: two bytes
// per unit, so that every sequence of units, surrogate pairs included, has a
// key of its own.
func lzUnitKey(u uint16) string {
	return string([]byte{byte(u >> 8), byte(u)})
}

// lzCompressor holds the dictionary the compressor grows as it goes. Codes
// start at 3 because 0, 1 and 2 are the controls.
type lzCompressor struct {
	dict      map[string]int  // a sequence of units and its code
	toCreate  map[string]bool // single units seen but not yet sent as new
	w         string          // the sequence being grown; "" or a key of dict
	enlargeIn int             // codes left before numBits widens
	dictSize  int
	numBits   int
	out       lzBitWriter
}

// send writes the code for w: a single unit not yet sent goes as the control
// 0 and 8 bits of the unit, or for a unit above 255 as the control 1 and 16
// bits of it; anything else goes as its dictionary code. The controls are
// numBits wide.
func (c *lzCompressor) send() {
	if c.toCreate[c.w] {
		first := int(c.w[0])<<8 | int(c.w[1])
		if first < 256 {
			c.out.writeBits(0, c.numBits)
			c.out.writeBits(first, 8)
		} else {
			c.out.writeBits(1, c.numBits)
			c.out.writeBits(first, 16)
		}
		c.enlarge()
		delete(c.toCreate, c.w)
	} else {
		c.out.writeBits(c.dict[c.w], c.numBits)
	}
	c.enlarge()
}

// enlarge counts one code towards widening numBits.
func (c *lzCompressor) enlarge() {
	c.enlargeIn--
	if c.enlargeIn == 0 {
		c.enlargeIn = 1 << c.numBits
		c.numBits++
	}
}

// lzBitWriter packs bits into six-bit characters, most significant bit first,
// and maps each to lzKeyStr.
type lzBitWriter struct {
	val int // the character being filled
	n   int // bits already in val
	out []byte
}

func (w *lzBitWriter) writeBit(bit int) {
	w.val = w.val<<1 | bit
	w.n++
	if w.n == 6 {
		w.out = append(w.out, lzKeyStr[w.val])
		w.val, w.n = 0, 0
	}
}

// writeBits writes the low n bits of v, least significant first.
func (w *lzBitWriter) writeBits(v, n int) {
	for ; n > 0; n-- {
		w.writeBit(v & 1)
		v >>= 1
	}
}

// finish pads with zero bits until the last character is complete.
func (w *lzBitWriter) finish() string {
	w.writeBits(0, 5-w.n)
	w.writeBit(0)
	return string(w.out)
}

// lzBitReader hands out the bits of a compressed string, least significant
// bit of each character's six-bit value first, as lz-string packs them.
type lzBitReader struct {
	values []int // one per UTF-16 code unit of the input; 0 outside the alphabet
	val    int   // the character being consumed
	index  int   // the next character to load
	pos    int   // the bit of val to read next: 32, 16, ... 1
}

func newLzBitReader(s string) *lzBitReader {
	values := make([]int, 0, len(s))
	for _, u := range utf16.Encode([]rune(s)) {
		v := 0
		if u < 128 {
			if i := strings.IndexByte(lzKeyStr, byte(u)); i >= 0 {
				v = i
			}
		}
		values = append(values, v)
	}
	return &lzBitReader{values: values, val: values[0], index: 1, pos: 32}
}

// readBits reads n bits. Padding, a character outside the alphabet and the
// end of the input all read as zeros, as they do in lz-string.
func (r *lzBitReader) readBits(n int) int {
	bits := 0
	for power := 1; power < 1<<n; power <<= 1 {
		if r.val&r.pos > 0 {
			bits |= power
		}
		r.pos >>= 1
		if r.pos == 0 {
			r.pos = 32
			r.val = r.next()
		}
	}
	return bits
}

// readUnit reads a unit the dictionary does not hold yet, as its own entry:
// 8 bits after the control 0, 16 after 1.
func (r *lzBitReader) readUnit(control int) []uint16 {
	n := 8
	if control == 1 {
		n = 16
	}
	return []uint16{uint16(r.readBits(n))}
}

// spent reports whether every character of the input has been consumed.
func (r *lzBitReader) spent() bool {
	return r.index > len(r.values)
}

func (r *lzBitReader) next() int {
	v := 0
	if r.index < len(r.values) {
		v = r.values[r.index]
	}
	r.index++
	return v
}

// lzDecompressor holds the dictionary the decompressor builds as it reads.
// Entry i is the sequence for code i; codes 0 to 2 are the controls and hold
// nil.
type lzDecompressor struct {
	r         *lzBitReader
	dict      [][]uint16
	result    []uint16
	w         []uint16 // the previous entry
	enlargeIn int      // codes left before numBits widens
	numBits   int
}

func (d *lzDecompressor) run() (string, bool) {
	for {
		if d.r.spent() {
			return "", true
		}
		c := d.r.readBits(d.numBits)
		switch c {
		case 0, 1:
			// A unit the dictionary does not hold yet; its code is the new entry's.
			d.dict = append(d.dict, d.r.readUnit(c))
			c = len(d.dict) - 1
			d.enlarge()
		case 2:
			return string(utf16.Decode(d.result)), true
		}
		entry, ok := d.lookup(c)
		if !ok {
			return "", false
		}
		d.result = append(d.result, entry...)
		d.dict = append(d.dict, followedBy(d.w, entry[0]))
		d.w = entry
		d.enlarge()
	}
}

// lookup returns the entry for code c. The one code the compressor can send
// before the decompressor has added its entry is w followed by its own first
// unit.
func (d *lzDecompressor) lookup(c int) ([]uint16, bool) {
	switch {
	case c < len(d.dict):
		return d.dict[c], true
	case c == len(d.dict):
		return followedBy(d.w, d.w[0]), true
	}
	return nil, false
}

// followedBy returns w with u appended, as a sequence of its own.
func followedBy(w []uint16, u uint16) []uint16 {
	return append(append(make([]uint16, 0, len(w)+1), w...), u)
}

// enlarge counts one code towards widening numBits, which happens once
// enlargeIn codes have passed.
func (d *lzDecompressor) enlarge() {
	d.enlargeIn--
	if d.enlargeIn == 0 {
		d.enlargeIn = 1 << d.numBits
		d.numBits++
	}
}
