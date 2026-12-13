package exfat

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestSanitize(t *testing.T) {
	long := strings.Repeat("a", 300)
	tests := []struct {
		in   string
		want string
		ch   Change
	}{
		{"plain.txt", "plain.txt", 0},
		{".bashrc", ".bashrc", 0},
		{"emoji 😀.png", "emoji 😀.png", 0},
		{"Ünïcödé ß", "Ünïcödé ß", 0},
		{" leading space", " leading space", 0},
		{"a:b?.txt", "a_b_.txt", InvalidChar},
		{`"*/:<>?\|`, "_________", InvalidChar},
		{"tab\there", "tab_here", ControlChar},
		{"nl\nx\x1f", "nl_x_", ControlChar},
		{"del\x7f", "del\x7f", 0},
		{"bad\xffname", "bad_name", InvalidUTF8},
		{"surrogate\xed\xa0\x80", "surrogate___", InvalidUTF8},
		{"notes.", "notes_", TrailingDotSpace},
		{"notes. .", "notes___", TrailingDotSpace},
		{"trailing ", "trailing_", TrailingDotSpace},
		{".", "_", TrailingDotSpace},
		{"..", "__", TrailingDotSpace},
		{"...", "___", TrailingDotSpace},
		{"con", "con_", ReservedName},
		{"CON.txt", "CON_.txt", ReservedName},
		{"nul.tar.gz", "nul_.tar.gz", ReservedName},
		{"Com1", "Com1_", ReservedName},
		{"lpt9.log", "lpt9_.log", ReservedName},
		{"COM¹", "COM¹_", ReservedName},
		{"conout$", "conout$_", ReservedName},
		{"aux .txt", "aux_ .txt", ReservedName},
		{"con:", "con_", InvalidChar},
		{"con.", "con_", TrailingDotSpace},
		{"console", "console", 0},
		{"com10", "com10", 0},
		{"xcon.txt", "xcon.txt", 0},
		{"", "_", InvalidChar},
		{long, long[:255], TooLong},
		{long + ".txt", long[:251] + ".txt", TooLong},
		{strings.Repeat("😀", 128), strings.Repeat("😀", 127), TooLong},
		{"x." + long, ("x." + long)[:255], TooLong},
		{strings.Repeat("a", 254) + ".", strings.Repeat("a", 254) + "_", TrailingDotSpace},
		{strings.Repeat("a", 254) + ". b", strings.Repeat("a", 252) + ". b", TooLong},
		{strings.Repeat("a", 253) + "." + strings.Repeat("b", 20), strings.Repeat("a", 253) + "." + "b", TooLong},
	}
	for _, tt := range tests {
		got, ch := Sanitize(tt.in)
		if got != tt.want || ch != tt.ch {
			t.Errorf("Sanitize(%q) = %q, %v; want %q, %v", tt.in, got, ch, tt.want, tt.ch)
		}
	}
}

func TestKey(t *testing.T) {
	same := [][2]string{
		{"README", "readme"},
		{"Straße", "STRAßE"},
		{"ÄÖÜ", "äöü"},
		{"Σίσυφος", "ΣΊΣΥΦΟΣ"},
		{"σ", "ς"}, // final sigma folds with sigma
		{"k", "K"}, // KELVIN SIGN
		{"ß", "ẞ"}, // LATIN CAPITAL LETTER SHARP S (conservative)
		{"Привет", "пРИВЕТ"},
	}
	for _, p := range same {
		if Key(p[0]) != Key(p[1]) {
			t.Errorf("Key(%q) != Key(%q)", p[0], p[1])
		}
	}
	different := [][2]string{
		{"a", "b"},
		{"straße", "strasse"},        // exFAT does no full case folding
		{"é", "é"},                  // nor normalization
		{"\U00010400", "\U00010428"}, // non-BMP: not covered by the up-case table
	}
	for _, p := range different {
		if Key(p[0]) == Key(p[1]) {
			t.Errorf("Key(%q) == Key(%q)", p[0], p[1])
		}
	}
}

func TestDirUnique(t *testing.T) {
	d := NewDir()
	steps := []struct {
		orig, name string
		isDir      bool
		want       string
	}{
		{"README", "README", false, "README"},
		{"readme", "readme", false, "readme (1)"},
		{"ReadMe", "ReadMe", false, "ReadMe (2)"},
		{"a.txt", "a.txt", false, "a.txt"},
		{"A.TXT", "A.TXT", false, "A (1).TXT"},
		{"v1.2", "v1.2", true, "v1.2"},
		{"V1.2", "V1.2", true, "V1.2 (1)"},
		{"README", "README", false, "README"}, // same entry again
	}
	for _, s := range steps {
		if got := d.Unique(s.orig, s.name, s.isDir); got != s.want {
			t.Errorf("Unique(%q, %q, %v) = %q, want %q", s.orig, s.name, s.isDir, got, s.want)
		}
	}
}

func TestDirUniqueLong(t *testing.T) {
	d := NewDir()
	name := strings.Repeat("a", 251) + ".txt"
	if got := d.Unique("1", name, false); got != name {
		t.Fatalf("first claim = %q", got)
	}
	got := d.Unique("2", strings.ToUpper(name[:251])+".txt", false)
	want := strings.Repeat("A", 247) + " (1).txt"
	if got != want {
		t.Errorf("Unique = %q (%d units), want %q", got, utf16Len(got), want)
	}
}

func TestDirClaim(t *testing.T) {
	d := NewDir()
	if !d.Claim("a_b", "a_b") {
		t.Fatal("first claim failed")
	}
	if d.Claim("a:b", "A_B") {
		t.Error("claim of colliding name succeeded")
	}
	if !d.Claim("a_b", "a_b") {
		t.Error("re-claim by same owner failed")
	}
}

// checkValid fails t if name violates any exFAT / Windows naming rule.
// It is written independently of Sanitize.
func checkValid(t *testing.T, in, name string) {
	t.Helper()
	switch {
	case name == "":
		t.Fatalf("%q: empty result", in)
	case !utf8.ValidString(name):
		t.Fatalf("%q -> %q: invalid UTF-8", in, name)
	case strings.ContainsAny(name, `"*/:<>?\|`):
		t.Fatalf("%q -> %q: forbidden character", in, name)
	case strings.ContainsFunc(name, func(r rune) bool { return r < 0x20 }):
		t.Fatalf("%q -> %q: control character", in, name)
	case strings.HasSuffix(name, ".") || strings.HasSuffix(name, " "):
		t.Fatalf("%q -> %q: trailing dot or space", in, name)
	case utf16Len(name) > MaxNameLen:
		t.Fatalf("%q -> %q: %d UTF-16 units", in, name, utf16Len(name))
	}
	stem, _, _ := strings.Cut(name, ".")
	if isReserved(strings.TrimRight(stem, " ")) {
		t.Fatalf("%q -> %q: reserved device name", in, name)
	}
}

func FuzzSanitize(f *testing.F) {
	for _, s := range []string{"", "a", "a:b", "con.txt", "x. ", "\xff", "😀", strings.Repeat("ab.", 120)} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, in string) {
		out, ch := Sanitize(in)
		checkValid(t, in, out)
		if (ch == 0) != (out == in) {
			t.Fatalf("Sanitize(%q) = %q, %v: change flag mismatch", in, out, ch)
		}
		if again, ch2 := Sanitize(out); again != out || ch2 != 0 {
			t.Fatalf("Sanitize not idempotent: %q -> %q -> %q", in, out, again)
		}
	})
}

func FuzzDirUnique(f *testing.F) {
	f.Add("readme", "README", "ReadMe", false)
	f.Add("a:b", "a_b", "A_B", false)
	f.Add(strings.Repeat("x", 255), strings.Repeat("X", 255), strings.Repeat("x", 254)+"X", true)
	f.Fuzz(func(t *testing.T, a, b, c string, isDir bool) {
		d := NewDir()
		seen := map[string]string{}
		for i, orig := range []string{a, b, c} {
			if _, dup := seen[orig]; dup {
				continue
			}
			s, _ := Sanitize(orig)
			got := d.Unique(orig, s, isDir)
			checkValid(t, orig, got)
			k := Key(got)
			for o, prev := range seen {
				if Key(prev) == k {
					t.Fatalf("entry %d %q got %q, colliding with %q from %q", i, orig, got, prev, o)
				}
			}
			seen[orig] = got
		}
	})
}
