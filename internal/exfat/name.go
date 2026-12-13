// Package exfat implements the file name rules of the exFAT file system,
// together with the Windows conventions that apply to files stored on it
// (exFAT is an interchange format, so names Windows cannot open are treated
// as invalid too).
//
// All functions are pure: they never touch the file system.
package exfat

import (
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// MaxNameLen is the maximum length of an exFAT file name in UTF-16 code units.
const MaxNameLen = 255

// maxExtLen is the longest extension (including the dot, in UTF-16 code
// units) that is preserved when a name has to be shortened.
const maxExtLen = 16

// Change is a set of reasons why a name had to be adapted.
type Change uint8

const (
	// InvalidChar: one of " * / : < > ? \ | (or an empty name).
	InvalidChar Change = 1 << iota
	// ControlChar: a character in the range U+0000–U+001F.
	ControlChar
	// InvalidUTF8: bytes that do not form valid UTF-8 and therefore cannot
	// be stored as UTF-16.
	InvalidUTF8
	// TrailingDotSpace: the name ends in '.' or ' '. Linux strips trailing
	// dots on exFAT and Windows strips both, so such names collide or
	// become inaccessible.
	TrailingDotSpace
	// ReservedName: a Windows device name such as CON, NUL or COM1,
	// with or without an extension.
	ReservedName
	// TooLong: longer than MaxNameLen UTF-16 code units.
	TooLong
	// Collision: another entry in the same directory already has a name
	// that exFAT considers equal (exFAT compares names case-insensitively).
	Collision
)

var changeText = [...]struct {
	c Change
	s string
}{
	{InvalidChar, `contains characters not allowed on exFAT (" * / : < > ? \ |)`},
	{ControlChar, "contains control characters"},
	{InvalidUTF8, "is not valid UTF-8"},
	{TrailingDotSpace, "ends with a dot or space"},
	{ReservedName, "is a reserved Windows device name"},
	{TooLong, "is longer than 255 UTF-16 code units"},
	{Collision, "collides with another name (exFAT names are case-insensitive)"},
}

// String describes the reasons in c, separated by commas.
func (c Change) String() string {
	var parts []string
	for _, t := range changeText {
		if c&t.c != 0 {
			parts = append(parts, t.s)
		}
	}
	return strings.Join(parts, ", ")
}

// Sanitize returns a version of name that is a valid exFAT file name and
// can also be opened on Windows, together with the reasons it had to be
// changed. If the returned Change is zero, the name is returned unchanged.
//
// Forbidden characters, control characters, invalid UTF-8 bytes and every
// character of a trailing run of dots and spaces are replaced by '_'.
// Reserved device names get '_' appended to their stem ("con.txt" becomes
// "con_.txt"), and names that are too long are shortened, keeping a short
// extension.
func Sanitize(name string) (string, Change) {
	if name == "" {
		return "_", InvalidChar
	}
	s, ch := replaceChars(name)
	for {
		prev := s
		if t := truncate(s, MaxNameLen); t != s {
			s, ch = t, ch|TooLong
		}
		if t := fixTrailing(s); t != s {
			s, ch = t, ch|TrailingDotSpace
		}
		if t := fixReserved(s); t != s {
			s, ch = t, ch|ReservedName
		}
		if s == prev {
			return s, ch
		}
	}
}

// Valid reports whether name can be stored on exFAT and opened on Windows
// without being changed, i.e. whether Sanitize would return it unchanged.
func Valid(name string) bool {
	_, ch := Sanitize(name)
	return ch == 0
}

func isForbidden(r rune) bool {
	switch r {
	case '"', '*', '/', ':', '<', '>', '?', '\\', '|':
		return true
	}
	return r < 0x20
}

// replaceChars replaces every forbidden character, control character and
// invalid UTF-8 byte in s by '_'.
func replaceChars(s string) (string, Change) {
	// Fast path: most names need no change.
	i := 0
	for i < len(s) {
		r, size := utf8.DecodeRuneInString(s[i:])
		if (r == utf8.RuneError && size == 1) || isForbidden(r) {
			break
		}
		i += size
	}
	if i == len(s) {
		return s, 0
	}

	var (
		b  strings.Builder
		ch Change
	)
	b.Grow(len(s))
	b.WriteString(s[:i])
	for i < len(s) {
		r, size := utf8.DecodeRuneInString(s[i:])
		switch {
		case r == utf8.RuneError && size == 1:
			b.WriteByte('_')
			ch |= InvalidUTF8
		case r < 0x20:
			b.WriteByte('_')
			ch |= ControlChar
		case isForbidden(r):
			b.WriteByte('_')
			ch |= InvalidChar
		default:
			b.WriteString(s[i : i+size])
		}
		i += size
	}
	return b.String(), ch
}

// fixTrailing replaces each character of a trailing run of dots and spaces
// by '_'.
func fixTrailing(s string) string {
	i := len(s)
	for i > 0 && (s[i-1] == '.' || s[i-1] == ' ') {
		i--
	}
	if i == len(s) {
		return s
	}
	return s[:i] + strings.Repeat("_", len(s)-i)
}

// fixReserved appends '_' to the stem of s if the stem is a Windows device
// name.
func fixReserved(s string) string {
	stem, rest := s, ""
	if i := strings.IndexByte(s, '.'); i >= 0 {
		stem, rest = s[:i], s[i:]
	}
	dev := strings.TrimRight(stem, " ")
	if !isReserved(dev) {
		return s
	}
	return dev + "_" + stem[len(dev):] + rest
}

// isReserved reports whether stem is a Windows device name. The comparison
// is deliberately generous (Unicode upper-casing): a false positive only
// costs an extra '_'.
func isReserved(stem string) bool {
	if len(stem) < 3 || len(stem) > 7 {
		return false
	}
	u := strings.ToUpper(stem)
	switch u {
	case "CON", "PRN", "AUX", "NUL", "CONIN$", "CONOUT$":
		return true
	}
	if !strings.HasPrefix(u, "COM") && !strings.HasPrefix(u, "LPT") {
		return false
	}
	switch u[3:] {
	case "0", "1", "2", "3", "4", "5", "6", "7", "8", "9", "¹", "²", "³":
		return true
	}
	return false
}

// utf16Len returns the length of s in UTF-16 code units.
func utf16Len(s string) int {
	n := 0
	for _, r := range s {
		n += runeLen(r)
	}
	return n
}

func runeLen(r rune) int {
	if r >= 0x10000 {
		return 2 // surrogate pair
	}
	return 1
}

// cut returns the longest prefix of s that is at most units UTF-16 code
// units long. It never splits a rune (and thus never a surrogate pair).
func cut(s string, units int) string {
	n := 0
	for i, r := range s {
		if n+runeLen(r) > units {
			return s[:i]
		}
		n += runeLen(r)
	}
	return s
}

// splitExt splits name into stem and extension (including the dot).
// A leading dot does not start an extension (".profile" has none).
func splitExt(name string) (stem, ext string) {
	i := strings.LastIndexByte(name, '.')
	if i <= 0 {
		return name, ""
	}
	return name[:i], name[i:]
}

// truncate shortens s to at most limit UTF-16 code units, keeping a short
// extension if possible.
func truncate(s string, limit int) string {
	if utf16Len(s) <= limit {
		return s
	}
	stem, ext := splitExt(s)
	if el := utf16Len(ext); el <= maxExtLen && el < limit {
		if t := cut(stem, limit-el); t != "" {
			return t + ext
		}
	}
	return cut(s, limit)
}

// Key returns the form of name that exFAT uses to decide whether two names
// are equal. exFAT compares names case-insensitively through the volume's
// up-case table, which covers the Basic Multilingual Plane only and follows
// Unicode simple case mappings.
//
// Key maps every BMP rune to the smallest rune of its Unicode simple case
// folding orbit. That is a superset of exFAT's equality: two names exFAT
// considers equal always get the same key, so files never overwrite each
// other; at worst, a name is renamed that exFAT would have accepted.
func Key(name string) string {
	ascii := true
	for i := 0; i < len(name); i++ {
		if name[i] >= utf8.RuneSelf {
			ascii = false
			break
		}
	}
	if ascii {
		// The smallest member of an ASCII letter's orbit is its upper case
		// form ('k' → {'K', 'k', U+212A KELVIN SIGN}).
		return strings.ToUpper(name)
	}
	var b strings.Builder
	b.Grow(len(name))
	for _, r := range name {
		b.WriteRune(fold(r))
	}
	return b.String()
}

func fold(r rune) rune {
	if r > 0xFFFF {
		return r // the up-case table only covers the BMP
	}
	m := r
	for f := unicode.SimpleFold(r); f != r; f = unicode.SimpleFold(f) {
		if f < m {
			m = f
		}
	}
	return m
}

// Dir tracks the names used in one destination directory and resolves
// names that exFAT would consider equal. The zero value is not usable; use
// NewDir.
type Dir struct {
	owner map[string]string // Key(name) → original name of the entry holding it
}

// NewDir returns an empty Dir.
func NewDir() *Dir {
	return &Dir{owner: make(map[string]string)}
}

// Claim reserves name for the entry originally called orig. It reports
// false if a different entry already holds a name exFAT considers equal.
// Claiming a name again for the same orig succeeds.
func (d *Dir) Claim(orig, name string) bool {
	k := Key(name)
	if o, ok := d.owner[k]; ok {
		return o == orig
	}
	d.owner[k] = orig
	return true
}

// Unique claims and returns name for the entry orig if possible, or else
// the first free variant "name (1)", "name (2)", ... For files the counter
// goes before the extension ("a (1).txt"). Variants are kept valid and
// within MaxNameLen. name must already be sanitized.
func (d *Dir) Unique(orig, name string, isDir bool) string {
	if d.Claim(orig, name) {
		return name
	}
	stem, ext := name, ""
	if !isDir {
		stem, ext = splitExt(name)
		if utf16Len(ext) > maxExtLen {
			stem, ext = name, ""
		}
	}
	for n := 1; ; n++ {
		suffix := " (" + strconv.Itoa(n) + ")" + ext
		cand := cut(stem, MaxNameLen-utf16Len(suffix)) + suffix
		cand, _ = Sanitize(cand) // e.g. re-check a stem that became reserved
		if d.Claim(orig, cand) {
			return cand
		}
	}
}
