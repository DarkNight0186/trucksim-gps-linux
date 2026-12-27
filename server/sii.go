package main

import (
	"bytes"
	"compress/zlib"
	"crypto/aes"
	"crypto/cipher"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"
)

// SII files: plain text, binary (BSII), or either one compressed and encrypted (ScsC).
// The formats follow SIIDecryptSharp (MIT), which the Windows server vendors.

const maxSiiSize = 64 << 20

var siiKey = []byte{0x2a, 0x5f, 0xcb, 0x17, 0x91, 0xd2, 0x2f, 0xb6, 0x02, 0x45, 0xb3, 0xd8, 0x36, 0x9e, 0xd0, 0xb2,
	0xc2, 0x73, 0x71, 0x56, 0x3f, 0xbf, 0x1f, 0x3c, 0x9e, 0xdf, 0x6b, 0x11, 0x82, 0x5a, 0x5d, 0x0a}

type decodeReport struct {
	unknown      []unknownType
	skippedBytes int
	skippedSpans int
}

type unknownType struct {
	Type   string  `json:"type"`
	Unit   string  `json:"unit"`
	Field  string  `json:"field"`
	ReadAs *string `json:"readAs"`
}

func readSii(path string, paths []savePath) (map[string]any, error) {
	text, _, err := decodeSii(path)
	if err != nil {
		return nil, err
	}
	return selectValues(text, paths)
}

func decodeSii(path string) ([]byte, decodeReport, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, decodeReport{}, err
	}
	return decodeSiiBytes(data)
}

func decodeSiiBytes(data []byte) (text []byte, report decodeReport, err error) {
	defer func() {
		if e := recover(); e != nil { // a game update may bring layouts that nobody has seen
			text, err = nil, fmt.Errorf("cannot decode: %v", e)
		}
	}()
	if len(data) >= 4 && string(data[:4]) == "ScsC" {
		if data, err = decryptSii(data); err != nil {
			return nil, report, err
		}
	}
	switch {
	case len(data) >= 4 && string(data[:4]) == "SiiN":
		return data, report, nil
	case len(data) >= 8 && string(data[:4]) == "BSII":
		return decodeBinary(data)
	}
	return nil, report, errors.New("not a known SII format")
}

// Layout: "ScsC", 32 bytes HMAC, 16 bytes IV, uint32 size, AES-256-CBC(zlib(data)).
func decryptSii(data []byte) ([]byte, error) {
	if len(data) < 56+aes.BlockSize || (len(data)-56)%aes.BlockSize != 0 {
		return nil, errors.New("truncated encrypted SII file")
	}
	size := binary.LittleEndian.Uint32(data[52:])
	if size > maxSiiSize {
		return nil, errors.New("implausible SII data size")
	}
	c, _ := aes.NewCipher(siiKey)
	plain := make([]byte, len(data)-56)
	cipher.NewCBCDecrypter(c, data[36:52]).CryptBlocks(plain, data[56:])
	z, err := zlib.NewReader(bytes.NewReader(plain))
	if err != nil {
		return nil, err
	}
	out := make([]byte, size)
	if _, err := io.ReadFull(z, out); err != nil {
		return nil, fmt.Errorf("truncated or invalid zlib stream: %w", err)
	}
	return out, nil
}

// ---- BSII ----

const (
	shapeString = 100
	shapeID     = 101
	shapeArray  = 1000
)

func bsiiShapes(version uint32) (shapes [256]int) {
	scalars := map[int]int{0x01: shapeString, 0x03: 8, 0x05: 4, 0x07: 8, 0x09: 12, 0x11: 12, 0x17: 16, 0x19: 32, 0x25: 4, 0x27: 4,
		0x29: 2, 0x2B: 2, 0x2F: 4, 0x31: 8, 0x33: 8, 0x35: 1, 0x37: 4, 0x39: shapeID, 0x3B: shapeID, 0x3D: shapeID, 0x41: 8}
	if version == 1 {
		scalars[0x19] = 24
	}
	for t, s := range scalars {
		shapes[t] = s
		if t != 0x37 {
			shapes[t+1] = shapeArray + s
		}
	}
	return
}

type bsiiField struct {
	kind     uint32
	name     string
	ordinals map[uint32]string
}

type bsiiStruct struct {
	id     uint32
	name   string
	fields []bsiiField
}

type bsiiBlock struct {
	def     *bsiiStruct
	start   int
	offsets []int
}

type bsii struct {
	b       []byte
	version uint32
	shapes  [256]int
	defs    map[uint32]*bsiiStruct
}

func (d *bsii) u32(at int) uint32 { return binary.LittleEndian.Uint32(d.b[at:]) }
func (d *bsii) u64(at int) uint64 { return binary.LittleEndian.Uint64(d.b[at:]) }

func decodeBinary(data []byte) ([]byte, decodeReport, error) {
	d := &bsii{b: data, version: binary.LittleEndian.Uint32(data[4:]), defs: map[uint32]*bsiiStruct{}}
	if d.version < 1 || d.version > 3 {
		return nil, decodeReport{}, fmt.Errorf("BSII version %d is not supported", d.version)
	}
	d.shapes = bsiiShapes(d.version)
	d.prescan()
	var report decodeReport
	var out bytes.Buffer
	out.WriteString("SiiNunit\n{\n")
	for o := 8; o < len(data); {
		end, block := d.readBlock(o)
		if end < 0 {
			// A field type this decoder does not know, or damage: go on at the next place that reads cleanly.
			next := d.resync(o)
			report.skippedBytes += next - o
			report.skippedSpans++
			o = next
			continue
		}
		if block != nil {
			d.write(&out, block)
		}
		o = end
	}
	out.WriteString("}")
	seen := map[uint32]bool{}
	for _, def := range d.defs {
		for _, f := range def.fields {
			if d.shapes[f.kind] == 0 && !seen[f.kind] {
				seen[f.kind] = true
				report.unknown = append(report.unknown, unknownType{Type: fmt.Sprintf("0x%02X", f.kind), Unit: def.name, Field: f.name})
			}
		}
	}
	sort.Slice(report.unknown, func(i, j int) bool { return report.unknown[i].Type < report.unknown[j].Type })
	return out.Bytes(), report, nil
}

// prescan collects the structure definitions first, so that a skipped span cannot hide one.
func (d *bsii) prescan() {
	for i := 8; i <= len(d.b)-5; i++ {
		if d.b[i+4] != 1 || d.u32(i) != 0 {
			continue
		}
		if end, def := d.readDef(i + 4); end >= 0 && def != nil && len(def.fields) > 0 && d.defs[def.id] == nil {
			d.defs[def.id] = def
		}
	}
}

func (d *bsii) readBlock(o int) (int, *bsiiBlock) {
	if o > len(d.b)-4 {
		return -1, nil
	}
	id := d.u32(o)
	if id == 0 {
		end, _ := d.readDef(o + 4)
		return end, nil
	}
	def := d.defs[id]
	if def == nil {
		return -1, nil
	}
	p := d.measureID(o + 4)
	block := &bsiiBlock{def: def, start: o, offsets: make([]int, len(def.fields))}
	for i, f := range def.fields {
		if p < 0 || d.shapes[f.kind] == 0 {
			return -1, nil
		}
		block.offsets[i] = p
		p = d.measure(p, d.shapes[f.kind], f.kind)
	}
	if p < 0 {
		return -1, nil
	}
	return p, block
}

func (d *bsii) resync(start int) int {
	for c := start + 1; c < len(d.b)-4; c++ {
		if id := d.u32(c); id != 0 && d.defs[id] == nil {
			continue
		}
		end, _ := d.readBlock(c)
		landed := end >= 0
		for n, o := 0, end; landed && n < 16 && o < len(d.b); n++ {
			o, _ = d.readBlock(o)
			landed = o >= 0
		}
		if landed {
			return c
		}
	}
	return len(d.b)
}

func (d *bsii) readDef(o int) (int, *bsiiStruct) {
	if o >= len(d.b) {
		return -1, nil
	}
	validity := d.b[o]
	o++
	if validity == 0 {
		return o, nil
	}
	if validity != 1 || o > len(d.b)-4 {
		return -1, nil
	}
	def := &bsiiStruct{id: d.u32(o)}
	o, def.name = d.readName(o + 4)
	for o >= 0 {
		if o > len(d.b)-4 {
			return -1, nil
		}
		f := bsiiField{kind: d.u32(o)}
		o += 4
		if f.kind == 0 {
			return o, def
		}
		if f.kind > 0xFF {
			return -1, nil
		}
		o, f.name = d.readName(o)
		if f.kind == 0x37 && o >= 0 {
			o, f.ordinals = d.readOrdinals(o)
		}
		def.fields = append(def.fields, f)
	}
	return -1, nil
}

func (d *bsii) readName(o int) (int, string) {
	if o > len(d.b)-4 {
		return -1, ""
	}
	n := int(d.u32(o))
	o += 4
	if n == 0 || n > 255 || n > len(d.b)-o {
		return -1, ""
	}
	for _, c := range d.b[o : o+n] {
		if c < 0x21 || c > 0x7E {
			return -1, ""
		}
	}
	return o + n, string(d.b[o : o+n])
}

func (d *bsii) readOrdinals(o int) (int, map[uint32]string) {
	if o > len(d.b)-4 || d.u32(o) > 100000 {
		return -1, nil
	}
	list := map[uint32]string{}
	n := d.u32(o)
	o += 4
	for ; n > 0; n-- {
		if o > len(d.b)-4 {
			return -1, nil
		}
		start := o + 4
		end := d.measureString(start, false)
		if end < 0 {
			return -1, nil
		}
		list[d.u32(o)] = string(d.b[start+4 : end])
		o = end
	}
	return o, list
}

func (d *bsii) measure(o, shape int, kind uint32) int {
	if o < 0 {
		return -1
	}
	if shape >= shapeArray {
		if o > len(d.b)-4 {
			return -1
		}
		n := int(d.u32(o))
		o += 4
		inner := shape - shapeArray
		if n > len(d.b)-o || inner < shapeString && n*inner > len(d.b)-o {
			return -1
		}
		if inner < shapeString && kind != 0x36 && kind != 0x04 {
			return o + n*inner
		}
		for i := 0; i < n && o >= 0; i++ {
			o = d.measure(o, inner, kind)
		}
		return o
	}
	switch shape {
	case shapeString:
		return d.measureString(o, kind != 0x01 && kind != 0x02)
	case shapeID:
		return d.measureID(o)
	}
	if o > len(d.b)-shape || (kind == 0x35 || kind == 0x36) && d.b[o] > 1 || (kind == 0x03 || kind == 0x04) && !tokenOK(d.u64(o)) {
		return -1
	}
	return o + shape
}

func (d *bsii) measureString(o int, checkUTF8 bool) int {
	if o > len(d.b)-4 {
		return -1
	}
	n := int(d.u32(o))
	o += 4
	if n > len(d.b)-o || checkUTF8 && !utf8.Valid(d.b[o:o+n]) {
		return -1
	}
	return o + n
}

func (d *bsii) measureID(o int) int {
	if o >= len(d.b) {
		return -1
	}
	parts := int(d.b[o])
	o++
	if parts == 0xFF {
		if o > len(d.b)-8 {
			return -1
		}
		return o + 8
	}
	if parts > 12 || parts*8 > len(d.b)-o {
		return -1
	}
	for i := 0; i < parts; i++ {
		if !tokenOK(d.u64(o + 8*i)) {
			return -1
		}
	}
	return o + 8*parts
}

func tokenOK(v uint64) bool {
	for ; v != 0; v /= 38 {
		if v%38 == 0 {
			return false
		}
	}
	return true
}

func token(v uint64) string {
	const table = "0123456789abcdefghijklmnopqrstuvwxyz_"
	var s []byte
	for ; v != 0; v /= 38 {
		if c := v % 38; c > 0 {
			s = append(s, table[c-1])
		}
	}
	return string(s)
}

func (d *bsii) id(o int) string {
	parts := int(d.b[o])
	o++
	if parts == 0 {
		return "null"
	}
	if parts == 0xFF {
		// Groups of 16 bits from the top. The two top groups lose their leading zeros; empty groups vanish.
		v := d.u64(o)
		var groups []string
		for i := 3; i >= 0; i-- {
			g := fmt.Sprintf("%04x", uint16(v>>(16*i)))
			if i >= 2 {
				g = strings.TrimLeft(g, "0")
			}
			if g != "" {
				groups = append(groups, g)
			}
		}
		return "_nameless." + strings.Join(groups, ".")
	}
	names := make([]string, parts)
	for i := range names {
		names[i] = token(d.u64(o + 8*i))
	}
	return strings.Join(names, ".")
}

func siiFloat(v float32) string {
	if float64(v) != math.Trunc(float64(v)) || v >= 1e7 || v != v {
		return fmt.Sprintf("&%08x", math.Float32bits(v))
	}
	return strconv.Itoa(int(int32(v)))
}

func siiString(s string) string {
	if s == "" {
		return `""`
	}
	for _, c := range s {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c == '_') {
			if _, err := strconv.ParseInt(strings.TrimSpace(s), 10, 32); err == nil {
				return s
			}
			return `"` + s + `"`
		}
	}
	return s
}

func (d *bsii) f(o int) float32 { return math.Float32frombits(d.u32(o)) }

func (d *bsii) floats(o, n int) string {
	parts := make([]string, n)
	for i := range parts {
		parts[i] = siiFloat(d.f(o + 4*i))
	}
	return strings.Join(parts, ", ")
}

// scalar formats one value the way the game writes it in a text save.
func (d *bsii) scalar(kind uint32, o int, ordinals map[uint32]string) string {
	switch kind {
	case 0x01:
		return siiString(strings.ToValidUTF8(string(d.b[o+4:o+4+int(d.u32(o))]), "\uFFFD"))
	case 0x03:
		return token(d.u64(o))
	case 0x05:
		return siiFloat(d.f(o))
	case 0x07:
		return "(" + d.floats(o, 2) + ")"
	case 0x09:
		return "(" + d.floats(o, 3) + ")"
	case 0x11:
		return fmt.Sprintf("(%d, %d, %d)", int32(d.u32(o)), int32(d.u32(o+4)), int32(d.u32(o+8)))
	case 0x17:
		return "(" + siiFloat(d.f(o)) + "; " + d.floats(o+4, 3) + ")"
	case 0x19:
		if d.version == 1 {
			return "(" + d.floats(o, 3) + ") (" + siiFloat(d.f(o+12)) + "; " + d.floats(o+16, 2) + ")"
		}
		// The fourth value packs the map sector of the position.
		bias := int64(int32(d.f(o + 12)))
		x := d.f(o) + float32((bias&0xFFF-2048)<<9)
		z := d.f(o+8) + float32((bias>>12&0xFFF-2048)<<9)
		return "(" + siiFloat(x) + ", " + siiFloat(d.f(o+4)) + ", " + siiFloat(z) + ") (" + siiFloat(d.f(o+16)) + "; " + d.floats(o+20, 3) + ")"
	case 0x25:
		return strconv.Itoa(int(int32(d.u32(o))))
	case 0x27, 0x2F:
		return strconv.FormatUint(uint64(d.u32(o)), 10)
	case 0x29:
		return strconv.Itoa(int(int16(binary.LittleEndian.Uint16(d.b[o:]))))
	case 0x2B:
		return strconv.Itoa(int(binary.LittleEndian.Uint16(d.b[o:])))
	case 0x31:
		return strconv.FormatInt(int64(d.u64(o)), 10)
	case 0x33:
		return strconv.FormatUint(d.u64(o), 10)
	case 0x35:
		return strconv.FormatBool(d.b[o] != 0)
	case 0x37:
		return ordinals[d.u32(o)]
	case 0x39, 0x3B, 0x3D:
		return d.id(o)
	case 0x41:
		return fmt.Sprintf("(%d, %d)", int32(d.u32(o)), int32(d.u32(o+4)))
	}
	return ""
}

func (d *bsii) write(out *bytes.Buffer, block *bsiiBlock) {
	id := d.id(block.start + 4)
	out.WriteString(block.def.name + " : " + id + " {\n")
	for i, f := range block.def.fields {
		o, shape := block.offsets[i], d.shapes[f.kind]
		if shape < shapeArray {
			value := d.scalar(f.kind, o, f.ordinals)
			switch {
			case f.kind == 0x03 && value == "":
				value = `""`
			case (f.kind == 0x27 || f.kind == 0x2F) && d.u32(o) == math.MaxUint32, f.kind == 0x2B && value == "65535", f.kind == 0x29 && value == "32767":
				value = "nil"
			}
			out.WriteString(" " + f.name + ": " + value + "\n")
			continue
		}
		n := int(d.u32(o))
		o += 4
		out.WriteString(" " + f.name + ": " + strconv.Itoa(n) + "\n")
		for k := 0; k < n; k++ {
			out.WriteString(" " + f.name + "[" + strconv.Itoa(k) + "]: " + d.scalar(f.kind-1, o, nil) + "\n")
			o = d.measure(o, shape-shapeArray, f.kind)
		}
	}
	out.WriteString("}\n\n")
}
