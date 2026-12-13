//go:build unix

package copier

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

func TestSpecialFiles(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "src")
	write(t, filepath.Join(src, "file"), "f")
	if err := syscall.Mkfifo(filepath.Join(src, "fifo"), 0o666); err != nil {
		t.Skipf("mkfifo: %v", err)
	}

	dst := filepath.Join(dir, "dst")
	code, stderr := cp(t, Options{Recursive: true}, src, dst)
	if code != 0 || !strings.Contains(stderr, "skipped: named pipe") {
		t.Fatalf("exit %d:\n%s", code, stderr)
	}
	equalTree(t, dst, map[string]string{"file": "f"})

	code, stderr = cp(t, Options{Recursive: true, Fail: true}, src, filepath.Join(dir, "dst2"))
	expectErr(t, code, stderr, "skipped: named pipe")

	// Without -R, special files are read like cp does.
	mustCopy(t, Options{}, "/dev/null", filepath.Join(dir, "empty"))
	if b, err := os.ReadFile(filepath.Join(dir, "empty")); err != nil || len(b) != 0 {
		t.Errorf("empty = %q, %v", b, err)
	}
}

func TestInvalidUTF8Name(t *testing.T) {
	dir := t.TempDir()
	if !tryWrite(t, filepath.Join(dir, "src"), "\xe9t\xe9.txt", "latin1") {
		t.Skip("host cannot create non-UTF-8 names")
	}
	dst := filepath.Join(dir, "dst")
	code, stderr := cp(t, Options{Recursive: true}, filepath.Join(dir, "src"), dst)
	if code != 0 || !strings.Contains(stderr, `"`) || !strings.Contains(stderr, "not valid UTF-8") {
		t.Fatalf("exit %d:\n%s", code, stderr)
	}
	equalTree(t, dst, map[string]string{"_t_.txt": "latin1"})
}
