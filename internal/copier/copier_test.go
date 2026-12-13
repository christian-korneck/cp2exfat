package copier

import (
	"bytes"
	"context"
	"errors"
	"io"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/christian-korneck/cp2exfat/internal/exfat"
)

// cp copies operands (sources followed by the destination) with opts and
// returns the exit status cp2exfat would have (0 or 1) and what was logged.
func cp(t *testing.T, opts Options, operands ...string) (int, string) {
	t.Helper()
	var stderr bytes.Buffer
	logger := log.New(&stderr, "cp2exfat: ", 0)
	srcs, dest := operands[:len(operands)-1], operands[len(operands)-1]
	if err := Copy(context.Background(), srcs, dest, opts, logger); err != nil {
		return 1, stderr.String()
	}
	return 0, stderr.String()
}

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o666); err != nil {
		t.Fatal(err)
	}
}

// tryWrite creates base/rel (rel is slash-separated) with content. It reports
// whether the host file system stored every new path element under exactly
// the given name: names it cannot store, such as "a:b", "NUL" or "notes." on
// Windows, or a name differing only in case from an existing one on a
// case-insensitive file system, make it return false, and whatever it created
// under another name is removed again.
func tryWrite(t *testing.T, base, rel, content string) bool {
	t.Helper()
	if err := os.MkdirAll(base, 0o777); err != nil {
		t.Fatal(err)
	}
	before := names(t, base)
	dir := base
	elems := strings.Split(rel, "/")
	for i, name := range elems {
		p := filepath.Join(dir, name)
		if filepath.Base(p) != name || filepath.Dir(p) != filepath.Clean(dir) {
			return false // not a single path element on this system
		}
		var err error
		if i < len(elems)-1 {
			if err = os.Mkdir(p, 0o777); errors.Is(err, fs.ErrExist) {
				err = nil
			}
		} else {
			err = os.WriteFile(p, []byte(content), 0o666)
		}
		if err != nil || !names(t, dir)[name] {
			for n := range names(t, base) {
				if !before[n] {
					os.RemoveAll(filepath.Join(base, n))
				}
			}
			return false
		}
		dir = p
	}
	return true
}

// names returns the set of entry names in dir.
func names(t *testing.T, dir string) map[string]bool {
	t.Helper()
	des, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	m := make(map[string]bool, len(des))
	for _, de := range des {
		m[de.Name()] = true
	}
	return m
}

// tree returns the files below root as relative slash path → content
// ("/" for directories).
func tree(t *testing.T, root string) map[string]string {
	t.Helper()
	m := map[string]string{}
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		if rel == "." {
			return nil
		}
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			m[rel] = "/"
			return nil
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		m[rel] = string(b)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func equalTree(t *testing.T, root string, want map[string]string) {
	t.Helper()
	got := tree(t, root)
	for k, v := range want {
		if g, ok := got[k]; !ok {
			t.Errorf("missing %q", k)
		} else if g != v {
			t.Errorf("%q = %q, want %q", k, g, v)
		}
	}
	for k := range got {
		if _, ok := want[k]; !ok {
			t.Errorf("unexpected %q", k)
		}
	}
}

// assertExFAT checks that everything below root could be stored on exFAT:
// only regular files and directories, valid names, and no two names per
// directory that exFAT considers equal.
func assertExFAT(t *testing.T, root string) {
	t.Helper()
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.Type().IsRegular() && !d.IsDir() {
			t.Errorf("%q: type %v cannot be stored on exFAT", path, d.Type())
		}
		if !d.IsDir() {
			return nil
		}
		des, err := os.ReadDir(path)
		if err != nil {
			return err
		}
		keys := map[string]string{}
		for _, de := range des {
			if !exfat.Valid(de.Name()) {
				t.Errorf("%q: invalid exFAT name %q", path, de.Name())
			}
			k := exfat.Key(de.Name())
			if prev, dup := keys[k]; dup {
				t.Errorf("%q: %q and %q are the same name on exFAT", path, prev, de.Name())
			}
			keys[k] = de.Name()
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func expectOK(t *testing.T, code int, stderr string) {
	t.Helper()
	if code != 0 || stderr != "" {
		t.Fatalf("exit %d, stderr:\n%s", code, stderr)
	}
}

// mustCopy copies with opts and expects success without any output.
func mustCopy(t *testing.T, opts Options, operands ...string) {
	t.Helper()
	code, stderr := cp(t, opts, operands...)
	expectOK(t, code, stderr)
}

func expectErr(t *testing.T, code int, stderr, msg string) {
	t.Helper()
	if code != 1 || !strings.Contains(stderr, msg) {
		t.Fatalf("exit %d, want 1 with %q; stderr:\n%s", code, msg, stderr)
	}
}

func TestCopyFile(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "a.txt")
	write(t, src, "hello")

	mustCopy(t, Options{}, src, filepath.Join(dir, "b.txt"))
	os.Mkdir(filepath.Join(dir, "d"), 0o777)
	mustCopy(t, Options{}, src, filepath.Join(dir, "d"))
	write(t, filepath.Join(dir, "old"), "a much longer old content")
	mustCopy(t, Options{}, src, filepath.Join(dir, "old")) // overwrite, truncating

	equalTree(t, dir, map[string]string{
		"a.txt": "hello", "b.txt": "hello", "d": "/", "d/a.txt": "hello", "old": "hello",
	})
}

func TestCopyLargeFile(t *testing.T) {
	dir := t.TempDir()
	data := bytes.Repeat([]byte("0123456789abcdef"), (largeFileSize+bufferSize+123)/16)
	src := filepath.Join(dir, "big")
	if err := os.WriteFile(src, data, 0o666); err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(dir, "copy")
	mustCopy(t, Options{}, src, dst)
	got, err := os.ReadFile(dst)
	if err != nil || !bytes.Equal(got, data) {
		t.Fatalf("copy differs (len %d, want %d, err %v)", len(got), len(data), err)
	}
}

func TestCopyMultipleIntoDir(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "x/1"), "1")
	write(t, filepath.Join(dir, "x/2"), "2")
	os.Mkdir(filepath.Join(dir, "d"), 0o777)
	mustCopy(t, Options{}, filepath.Join(dir, "x/1"), filepath.Join(dir, "x/2"), filepath.Join(dir, "d"))
	equalTree(t, filepath.Join(dir, "d"), map[string]string{"1": "1", "2": "2"})
}

func TestCopyErrors(t *testing.T) {
	dir := t.TempDir()
	a := filepath.Join(dir, "a")
	sub := filepath.Join(dir, "sub")
	write(t, a, "a")
	write(t, filepath.Join(sub, "f"), "f")
	out := filepath.Join(dir, "out")
	os.Mkdir(out, 0o777)

	code, stderr := cp(t, Options{}, sub, a, out)
	expectErr(t, code, stderr, "-r not specified; omitting directory")
	equalTree(t, out, map[string]string{"a": "a"}) // the other operand is still copied

	code, stderr = cp(t, Options{}, a, sub, filepath.Join(dir, "nope"))
	expectErr(t, code, stderr, "is not a directory")
	code, stderr = cp(t, Options{}, a, a)
	expectErr(t, code, stderr, "are the same file")
	code, stderr = cp(t, Options{Recursive: true}, sub, filepath.Join(sub, "inner"))
	expectErr(t, code, stderr, "into itself")
	code, stderr = cp(t, Options{Recursive: true}, sub, sub)
	expectErr(t, code, stderr, "into itself")
	code, stderr = cp(t, Options{}, filepath.Join(dir, "missing"), out)
	expectErr(t, code, stderr, "cannot stat")
	code, stderr = cp(t, Options{}, a, filepath.Join(dir, "newdir")+string(filepath.Separator))
	expectErr(t, code, stderr, "not a directory")
	code, stderr = cp(t, Options{Recursive: true}, sub, a)
	expectErr(t, code, stderr, "cannot overwrite non-directory")
	code, stderr = cp(t, Options{Recursive: true}, a, out) // out/a exists as file: fine
	expectOK(t, code, stderr)
	os.Mkdir(filepath.Join(out, "sub2"), 0o777)
	write(t, filepath.Join(dir, "sub2"), "file")
	code, stderr = cp(t, Options{}, filepath.Join(dir, "sub2"), out)
	expectErr(t, code, stderr, "cannot overwrite directory")
}

func TestJustCreated(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "a/x"), "a")
	write(t, filepath.Join(dir, "b/x"), "b")
	write(t, filepath.Join(dir, "a/d/1"), "1")
	write(t, filepath.Join(dir, "b/d/2"), "2")
	out := filepath.Join(dir, "out")
	os.Mkdir(out, 0o777)

	code, stderr := cp(t, Options{Recursive: true}, filepath.Join(dir, "a/x"), filepath.Join(dir, "b/x"), filepath.Join(dir, "a/d"), filepath.Join(dir, "b/d"), out)
	expectErr(t, code, stderr, "will not overwrite just-created")
	equalTree(t, out, map[string]string{"x": "a", "d": "/", "d/1": "1", "d/2": "2"})
}

func TestRecursive(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "src")
	write(t, filepath.Join(src, "f"), "f")
	write(t, filepath.Join(src, "a/b/c"), "c")
	os.Mkdir(filepath.Join(src, "empty"), 0o777)
	want := map[string]string{"f": "f", "a": "/", "a/b": "/", "a/b/c": "c", "empty": "/"}

	// New destination: becomes a copy of src.
	dst := filepath.Join(dir, "dst")
	mustCopy(t, Options{Recursive: true}, src, dst)
	equalTree(t, dst, want)

	// Existing destination: src is copied into it, also with flags last.
	mustCopy(t, Options{Recursive: true}, src, dst)
	want["src"] = "/"
	for k, v := range map[string]string{"f": "f", "a": "/", "a/b": "/", "a/b/c": "c", "empty": "/"} {
		want["src/"+k] = v
	}
	equalTree(t, dst, want)

	// "src/." copies the contents into an existing directory.
	dot := filepath.Join(dir, "dot")
	os.Mkdir(dot, 0o777)
	write(t, filepath.Join(dot, "keep"), "keep")
	mustCopy(t, Options{Recursive: true}, src+string(filepath.Separator)+".", dot)
	equalTree(t, dot, map[string]string{"keep": "keep", "f": "f", "a": "/", "a/b": "/", "a/b/c": "c", "empty": "/"})

	// Trailing separator on a new destination directory.
	mustCopy(t, Options{Recursive: true}, src, filepath.Join(dir, "slash")+string(filepath.Separator))
	equalTree(t, filepath.Join(dir, "slash"), map[string]string{"f": "f", "a": "/", "a/b": "/", "a/b/c": "c", "empty": "/"})
}

func TestNameAdaptations(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "src")
	files := map[string]string{ // source name → expected destination name
		"plain.txt":    "plain.txt",
		"a:b?.txt":     "a_b_.txt",
		"a*b|c\"d<e>f": "a_b_c_d_e_f",
		"back\\slash":  "back_slash",
		"tab\there":    "tab_here",
		"notes.":       "notes_",
		"space ":       "space_",
		"con.txt":      "con_.txt",
		"NUL":          "NUL_",
		"bad\xffutf8":  "bad_utf8",
		"emoji 😀":      "emoji 😀",
	}
	want := map[string]string{}
	var created int
	for name, dst := range files {
		if tryWrite(t, src, name, name) {
			want[dst] = name
			if name != dst {
				created++
			}
		}
	}
	if tryWrite(t, src, "dir:x/inner?", "inner") {
		want["dir_x"] = "/"
		want["dir_x/inner_"] = "inner"
		created += 2
	}

	dst := filepath.Join(dir, "dst")
	code, stderr := cp(t, Options{Recursive: true}, src, dst)
	if code != 0 {
		t.Fatalf("exit %d:\n%s", code, stderr)
	}
	if n := strings.Count(stderr, "warning:"); n != created {
		t.Errorf("%d warnings, want %d:\n%s", n, created, stderr)
	}
	equalTree(t, dst, want)
	assertExFAT(t, dst)

	// Re-running is idempotent: same names, nothing new.
	if code, _ := cp(t, Options{Recursive: true}, src+string(filepath.Separator)+".", dst); code != 0 {
		t.Fatalf("second run: exit %d", code)
	}
	equalTree(t, dst, want)
}

func TestDestinationNameAdapted(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "a"), "a")
	code, stderr := cp(t, Options{}, filepath.Join(dir, "a"), filepath.Join(dir, "new:name."))
	if code != 0 || !strings.Contains(stderr, "warning:") {
		t.Fatalf("exit %d:\n%s", code, stderr)
	}
	equalTree(t, dir, map[string]string{"a": "a", "new_name_": "a"})
}

func TestCollisions(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "src")
	write(t, filepath.Join(src, "README"), "upper")
	if !tryWrite(t, src, "readme", "lower") {
		t.Skip("host file system is case-insensitive")
	}
	write(t, filepath.Join(src, "Photo.JPG"), "1")
	write(t, filepath.Join(src, "photo.jpg"), "2")
	write(t, filepath.Join(src, "a_b"), "real a_b")
	write(t, filepath.Join(src, "Dir/x"), "x1")
	write(t, filepath.Join(src, "dir/x"), "x2")
	want := map[string]string{
		"README": "upper", "readme (1)": "lower",
		"Photo.JPG": "1", "photo (1).jpg": "2",
		"a_b": "real a_b",
		"Dir": "/", "Dir/x": "x1",
		"dir (1)": "/", "dir (1)/x": "x2",
	}
	// "a:b" sorts before "a_b" but must not take its name.
	if tryWrite(t, src, "a:b", "colon") {
		want["a_b (1)"] = "colon"
	}

	dst := filepath.Join(dir, "dst")
	code, stderr := cp(t, Options{Recursive: true}, src, dst)
	if code != 0 {
		t.Fatalf("exit %d:\n%s", code, stderr)
	}
	if !strings.Contains(stderr, "case-insensitive") {
		t.Errorf("no collision warning:\n%s", stderr)
	}
	equalTree(t, dst, want)
	assertExFAT(t, dst)

	// Colliding operands copied into one directory.
	out := filepath.Join(dir, "out")
	os.Mkdir(out, 0o777)
	code, stderr = cp(t, Options{}, filepath.Join(src, "readme"), filepath.Join(src, "README"), out)
	if code != 0 {
		t.Fatalf("exit %d:\n%s", code, stderr)
	}
	// Both names are valid, so the first in argument order keeps its name.
	equalTree(t, out, map[string]string{"readme": "lower", "README (1)": "upper"})
}

func TestLongNames(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "src")
	long := strings.Repeat("a", 251) + ".txt"
	write(t, filepath.Join(src, long), "lower")
	if !tryWrite(t, src, strings.ToUpper(long), "upper") {
		t.Skip("host file system is case-insensitive")
	}
	dst := filepath.Join(dir, "dst")
	if code, stderr := cp(t, Options{Recursive: true}, src, dst); code != 0 {
		t.Fatalf("exit %d:\n%s", code, stderr)
	}
	equalTree(t, dst, map[string]string{
		strings.ToUpper(long):                 "upper",
		strings.Repeat("a", 247) + " (1).txt": "lower",
	})
	assertExFAT(t, dst)
}

func TestSymlinks(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "src")
	write(t, filepath.Join(src, "file"), "content")
	if err := os.Symlink("file", filepath.Join(src, "link")); err != nil {
		t.Skipf("cannot create symlinks: %v", err)
	}
	os.Symlink("../nowhere", filepath.Join(src, "dangling"))
	os.Mkdir(filepath.Join(src, "d"), 0o777)
	os.Symlink("..", filepath.Join(src, "d", "loop"))
	if err := os.Symlink("src", filepath.Join(dir, "srclink")); err != nil {
		t.Fatal(err)
	}

	dst := filepath.Join(dir, "dst")
	code, stderr := cp(t, Options{Recursive: true}, src, dst)
	if code != 0 || strings.Count(stderr, "symbolic link stored as a text file") != 3 {
		t.Fatalf("exit %d:\n%s", code, stderr)
	}
	equalTree(t, dst, map[string]string{
		"file": "content", "link": "file", "dangling": filepath.FromSlash("../nowhere"), "d": "/", "d/loop": "..",
	})
	assertExFAT(t, dst)

	// -R does not follow a symlink operand (like cp -R) ...
	out := filepath.Join(dir, "out")
	os.Mkdir(out, 0o777)
	code, stderr = cp(t, Options{Recursive: true}, filepath.Join(dir, "srclink"), out)
	if code != 0 || !strings.Contains(stderr, "symbolic link stored") {
		t.Fatalf("exit %d:\n%s", code, stderr)
	}
	equalTree(t, out, map[string]string{"srclink": "src"})

	// ... and without -R symlinks are followed silently.
	mustCopy(t, Options{}, filepath.Join(src, "link"), filepath.Join(out, "followed"))
	if b, _ := os.ReadFile(filepath.Join(out, "followed")); string(b) != "content" {
		t.Errorf("followed = %q", b)
	}
	code, stderr = cp(t, Options{}, filepath.Join(src, "dangling"), out)
	expectErr(t, code, stderr, "cannot stat")
}

func TestFail(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "src")
	write(t, filepath.Join(src, "1-ok"), "1")
	write(t, filepath.Join(src, "3-ok"), "3")
	if !tryWrite(t, src, "2-bad.", "2") {
		t.Skip("host cannot create trailing-dot names")
	}

	dst := filepath.Join(dir, "dst")
	code, stderr := cp(t, Options{Recursive: true, Fail: true}, src, dst)
	expectErr(t, code, stderr, "not allowed with --fail")
	if strings.Contains(stderr, "warning:") {
		t.Errorf("warning in --fail mode:\n%s", stderr)
	}
	// Everything before the offending entry is copied, nothing after it.
	equalTree(t, dst, map[string]string{"1-ok": "1"})

	os.Remove(filepath.Join(src, "2-bad."))
	clean := filepath.Join(dir, "clean")
	mustCopy(t, Options{Recursive: true, Fail: true}, src, clean)
	equalTree(t, clean, map[string]string{"1-ok": "1", "3-ok": "3"})
}

func TestCancel(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "src")
	write(t, src, strings.Repeat("x", 3*bufferSize))
	dst := filepath.Join(dir, "dst")
	write(t, dst, "previous")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	// Once interrupted, nothing new is started: dst stays as it was.
	logger := log.New(io.Discard, "", 0)
	if err := Copy(ctx, []string{src}, dst, Options{}, logger); !errors.Is(err, context.Canceled) {
		t.Errorf("Copy error = %v, want context.Canceled", err)
	}
	if b, _ := os.ReadFile(dst); string(b) != "previous" {
		t.Errorf("dst = %q, want it untouched", b)
	}

	// A copy interrupted after dst was truncated removes the partial file.
	c := newCopier(ctx, Options{}, logger)
	err := c.copyFile(src, dst)
	c.wait()
	if !errors.Is(err, context.Canceled) {
		t.Errorf("copyFile error = %v, want context.Canceled", err)
	}
	if _, err := os.Stat(dst); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("partial file left behind: %v", err)
	}
}

func mtime(t *testing.T, path string) time.Time {
	t.Helper()
	info, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	return info.ModTime()
}

func TestPreserve(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "src")
	write(t, filepath.Join(src, "f"), "f")
	write(t, filepath.Join(src, "sub/g"), "g")
	write(t, filepath.Join(src, "sub/deeper/h"), "h")
	stamp := time.Date(2001, 2, 3, 4, 5, 6, 789_000_000, time.UTC)
	paths := []string{"sub/deeper/h", "sub/deeper", "sub/g", "sub", "f", "."} // children first
	for _, p := range paths {
		if err := os.Chtimes(filepath.Join(src, p), stamp, stamp); err != nil {
			t.Fatal(err)
		}
	}

	// Files and directories, including directories whose files are written
	// asynchronously by the workers.
	dst := filepath.Join(dir, "dst")
	mustCopy(t, Options{Recursive: true, Preserve: true}, src, dst)
	for _, p := range paths {
		if got := mtime(t, filepath.Join(dst, p)); !got.Equal(stamp) {
			t.Errorf("%s: mtime %v, want %v", p, got, stamp)
		}
	}

	// A single file, with -p after the operands.
	single := filepath.Join(dir, "single")
	mustCopy(t, Options{Preserve: true}, filepath.Join(src, "f"), single)
	if got := mtime(t, single); !got.Equal(stamp) {
		t.Errorf("single: mtime %v, want %v", got, stamp)
	}

	// Without -p, copies get the current time, like cp.
	plain := filepath.Join(dir, "plain")
	mustCopy(t, Options{Recursive: true}, src, plain)
	for _, p := range []string{"f", "sub"} {
		if got := mtime(t, filepath.Join(plain, p)); got.Equal(stamp) {
			t.Errorf("%s: mtime preserved without -p", p)
		}
	}
}

func TestPreserveOutOfRange(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "old")
	write(t, src, "x")
	if err := os.Chtimes(src, time.Unix(0, 0), time.Unix(0, 0)); err != nil {
		t.Fatal(err)
	}

	cp1 := filepath.Join(dir, "copy")
	code, stderr := cp(t, Options{Preserve: true}, src, cp1)
	if code != 0 || !strings.Contains(stderr, "warning:") ||
		!strings.Contains(stderr, "outside exFAT's range, stored as 1980-01-01 00:00:00 UTC") {
		t.Fatalf("exit %d:\n%s", code, stderr)
	}
	if got := mtime(t, cp1); !got.Equal(exfat.MinTime) {
		t.Errorf("mtime %v, want %v", got, exfat.MinTime)
	}

	cp2 := filepath.Join(dir, "copy2")
	code, stderr = cp(t, Options{Preserve: true, Fail: true}, src, cp2)
	expectErr(t, code, stderr, "outside exFAT's range")
	if _, err := os.Stat(cp2); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("file created despite --fail: %v", err)
	}

	// Times only matter with -p.
	mustCopy(t, Options{}, src, filepath.Join(dir, "copy3"))
}

func TestPreserveSymlink(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "src")
	write(t, filepath.Join(src, "file"), "content")
	link := filepath.Join(src, "link")
	if err := os.Symlink("file", link); err != nil {
		t.Skipf("cannot create symlinks: %v", err)
	}
	dst := filepath.Join(dir, "dst")
	if code, stderr := cp(t, Options{Recursive: true, Preserve: true}, src, dst); code != 0 {
		t.Fatalf("exit %d:\n%s", code, stderr)
	}
	// The placeholder gets the time of the link itself, not of its target.
	if got, want := mtime(t, filepath.Join(dst, "link")), mtime(t, link); !got.Equal(want) {
		t.Errorf("placeholder mtime %v, want %v", got, want)
	}
}

func TestBaseName(t *testing.T) {
	sep := string(filepath.Separator)
	tests := []struct {
		in       string
		name     string
		contents bool
	}{
		{"a", "a", false},
		{"x" + sep + "a" + sep, "a", false},
		{"x" + sep + "a" + sep + sep, "a", false},
		{".", "", true},
		{"x" + sep + ".", "", true},
		{"..", "", true},
		{sep, "", true},
	}
	for _, tt := range tests {
		name, contents := baseName(tt.in)
		if name != tt.name || contents != tt.contents {
			t.Errorf("baseName(%q) = %q, %v", tt.in, name, contents)
		}
	}
}
