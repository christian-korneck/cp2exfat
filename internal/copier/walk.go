package copier

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/christian-korneck/cp2exfat/internal/exfat"
)

// run copies srcs to dest with cp semantics.
func (c *copier) run(srcs []string, dest string) {
	info, err := os.Stat(dest)
	switch {
	case err == nil && info.IsDir():
		c.copyInto(srcs, dest)
	case err != nil && !errors.Is(err, fs.ErrNotExist) && exfat.Valid(filepath.Base(trimSep(dest))):
		// A name exFAT cannot store is created under an adapted name, so a
		// stat error caused by it (Windows reports "a:b" as an invalid name,
		// not as missing) just means that it does not exist yet.
		c.errorf("cannot stat %s: %v", Quote(dest), cause(err))
	case len(srcs) > 1:
		c.errorf("target %s is not a directory", Quote(dest))
	default:
		c.copyTo(srcs[0], dest, err == nil)
	}
}

// copyTo copies a single operand to dest, which is not a directory.
func (c *copier) copyTo(src, dest string, exists bool) {
	e, ok := c.operand(src)
	if !ok {
		return
	}
	target := dest
	if !exists {
		trimmed := trimSep(dest)
		if trimmed != dest && e.kind != kindDir {
			c.errorf("cannot create regular file %s: not a directory", Quote(dest))
			return
		}
		// Only the new last component is ours to name; its parents exist.
		parent, name := filepath.Split(trimmed)
		e.final, e.change = exfat.Sanitize(name)
		target = parent + e.final
	}
	c.copyOperand(e, target)
}

// copyInto copies operands into the existing directory dir.
func (c *copier) copyInto(srcs []string, dir string) {
	var entries []*entry
	for _, src := range srcs {
		if e, ok := c.operand(src); ok {
			entries = append(entries, e)
		}
	}
	assignNames(exfat.NewDir(), entries)

	created := make(map[string]kind) // final name → kind of the entry copied there
	for _, e := range entries {
		target := dir
		if !e.contents && e.kind != kindSpecial {
			target = filepath.Join(dir, e.final)
			if prev, dup := created[e.final]; dup && (prev != kindDir || e.kind != kindDir) {
				c.errorf("will not overwrite just-created %s with %s", Quote(target), Quote(e.src))
				continue
			}
			created[e.final] = e.kind
		}
		if err := c.copyOperand(e, target); err != nil {
			return
		}
	}
}

// operand stats and classifies a command line source.
func (c *copier) operand(src string) (*entry, bool) {
	var (
		info fs.FileInfo
		err  error
	)
	if c.opts.Recursive {
		info, err = os.Lstat(src) // cp -R does not follow symlink operands
	} else {
		info, err = os.Stat(src)
	}
	if err != nil {
		c.errorf("cannot stat %s: %v", Quote(src), cause(err))
		return nil, false
	}
	e := &entry{src: src, info: info, perm: info.Mode().Perm(), size: info.Size(), mtime: info.ModTime()}
	e.name, e.contents = baseName(src)

	t := info.Mode().Type()
	switch {
	case t&fs.ModeSymlink != 0 || (t&fs.ModeIrregular != 0 && c.opts.Recursive):
		if target, err := os.Readlink(src); err == nil {
			e.kind, e.link = kindLink, target
		} else if t&fs.ModeSymlink != 0 {
			c.errorf("cannot read symbolic link %s: %v", Quote(src), cause(err))
			return nil, false
		} else if info.IsDir() {
			e.kind = kindDir
		}
	case info.IsDir():
		e.kind = kindDir
	case t&(fs.ModeNamedPipe|fs.ModeSocket|fs.ModeDevice|fs.ModeCharDevice) != 0 && c.opts.Recursive:
		e.kind, e.special = kindSpecial, describe(t)
	}
	if e.kind == kindDir && !c.opts.Recursive {
		c.errorf("-r not specified; omitting directory %s", Quote(src))
		return nil, false
	}
	return e, true
}

// copyOperand performs the checks cp does for command line operands and
// copies e to target.
func (c *copier) copyOperand(e *entry, target string) error {
	switch e.kind {
	case kindDir:
		if inside(e.info, target) {
			c.errorf("cannot copy a directory, %s, into itself, %s", Quote(e.src), Quote(target))
			return nil
		}
	case kindFile, kindLink:
		if sameFile(e.info, target) {
			c.errorf("%s and %s are the same file", Quote(e.src), Quote(target))
			return nil
		}
	}
	return c.copyEntry(e, target)
}

// copyEntry copies e to target. It returns an error only if copying must
// stop (--fail or interruption); other errors are reported and skipped.
func (c *copier) copyEntry(e *entry, target string) error {
	if e.kind == kindSpecial {
		return c.adapt("%s: skipped: %s (exFAT cannot store special files)", Quote(e.src), e.special)
	}
	var notes []string
	if e.change != 0 {
		notes = append(notes, "name "+e.change.String())
	}
	if e.kind == kindLink {
		notes = append(notes, "symbolic link stored as a text file containing its target "+Quote(e.link))
	}
	if c.opts.Preserve && !e.mtime.IsZero() {
		if t, clamped := exfat.ClampTime(e.mtime); clamped {
			notes = append(notes, fmt.Sprintf("modification time %s is outside exFAT's range, stored as %s",
				formatTime(e.mtime), formatTime(t)))
			e.mtime = t
		}
	}
	if len(notes) > 0 {
		if err := c.adapt("%s -> %s: %s", Quote(e.src), Quote(target), strings.Join(notes, "; ")); err != nil {
			return err
		}
	}

	switch e.kind {
	case kindDir:
		if err := makeDir(target, e.perm); err != nil {
			c.errorf("%v", err)
			return nil
		}
		if c.opts.Preserve {
			c.dirTimes = append(c.dirTimes, dirTime{target, e.mtime})
		}
		return c.copyDir(e.src, target)
	case kindLink:
		return c.enqueue(c.small, job{dst: target, link: e.link, isLink: true, mtime: e.mtime})
	default:
		queue := c.small
		if e.size >= largeFileSize {
			queue = c.large
		}
		return c.enqueue(queue, job{src: e.src, dst: target})
	}
}

// copyDir copies the contents of directory src into the existing
// directory dst.
func (c *copier) copyDir(src, dst string) error {
	des, err := os.ReadDir(src) // sorted: names are assigned deterministically
	if err != nil {
		c.errorf("cannot read directory %s: %v", Quote(src), cause(err))
	}
	entries := make([]*entry, 0, len(des))
	for _, de := range des {
		if e, ok := c.classify(filepath.Join(src, de.Name()), de); ok {
			entries = append(entries, e)
		}
	}
	assignNames(exfat.NewDir(), entries)
	for _, e := range entries {
		if err := c.ctx.Err(); err != nil {
			return err
		}
		if err := c.copyEntry(e, filepath.Join(dst, e.final)); err != nil {
			return err
		}
	}
	return nil
}

// classify turns a directory entry into an entry. Symbolic links are never
// followed.
func (c *copier) classify(path string, de fs.DirEntry) (*entry, bool) {
	e := &entry{src: path, name: de.Name()}
	t := de.Type()
	switch {
	case t&fs.ModeSymlink != 0:
		target, err := os.Readlink(path)
		if err != nil {
			c.errorf("cannot read symbolic link %s: %v", Quote(path), cause(err))
			return nil, false
		}
		e.kind, e.link = kindLink, target
		c.linkTime(e, de)
		return e, true
	case t&fs.ModeIrregular != 0:
		// Windows reports junctions and other reparse points as irregular.
		// Treat those that resolve like links as links, and the rest (such
		// as cloud placeholder files) by what they claim to be.
		if target, err := os.Readlink(path); err == nil {
			e.kind, e.link = kindLink, target
			c.linkTime(e, de)
			return e, true
		}
		if t.IsDir() {
			e.kind = kindDir
		}
	case t.IsDir():
		e.kind = kindDir
	case t&(fs.ModeNamedPipe|fs.ModeSocket|fs.ModeDevice|fs.ModeCharDevice) != 0:
		e.kind, e.special = kindSpecial, describe(t)
		return e, true
	}
	info, err := de.Info()
	if err != nil {
		c.errorf("cannot stat %s: %v", Quote(path), cause(err))
		return nil, false
	}
	e.perm, e.size, e.mtime = info.Mode().Perm(), info.Size(), info.ModTime()
	return e, true
}

// linkTime records the modification time of the link itself (not its
// target) for -p.
func (c *copier) linkTime(e *entry, de fs.DirEntry) {
	if !c.opts.Preserve {
		return
	}
	if info, err := de.Info(); err == nil {
		e.mtime = info.ModTime()
	}
}

// assignNames sets final and change for each entry, all of which go into
// the same destination directory d. Names that are valid as they are get
// priority, so an existing "a_b" keeps its name even if "a:b" (which
// becomes "a_b") sorts first.
func assignNames(d *exfat.Dir, entries []*entry) {
	var pending []*entry
	for _, e := range entries {
		if e.kind == kindSpecial || e.contents {
			continue
		}
		e.final, e.change = exfat.Sanitize(e.name)
		if e.change != 0 || !d.Claim(e.name, e.final) {
			pending = append(pending, e)
		}
	}
	for _, e := range pending {
		if final := d.Unique(e.name, e.final, e.kind == kindDir); final != e.final {
			e.final, e.change = final, e.change|exfat.Collision
		}
	}
}

// sameFile reports whether target exists and is the file described by info.
func sameFile(info fs.FileInfo, target string) bool {
	if ti, err := os.Stat(target); err == nil && os.SameFile(info, ti) {
		return true
	}
	if ti, err := os.Lstat(target); err == nil && os.SameFile(info, ti) {
		return true
	}
	return false
}

// inside reports whether target is the directory described by dir or lies
// inside it.
func inside(dir fs.FileInfo, target string) bool {
	p, err := filepath.Abs(target)
	if err != nil {
		return false
	}
	for {
		if info, err := os.Stat(p); err == nil && os.SameFile(dir, info) {
			return true
		}
		parent := filepath.Dir(p)
		if parent == p {
			return false
		}
		p = parent
	}
}

// trimSep removes trailing path separators from p, keeping a root.
func trimSep(p string) string {
	vol := len(filepath.VolumeName(p))
	for len(p) > vol+1 && os.IsPathSeparator(p[len(p)-1]) {
		p = p[:len(p)-1]
	}
	return p
}

// baseName returns the last element of operand p. contents is true for
// operands such as ".", ".." or a root, whose contents are copied into the
// destination directory.
func baseName(p string) (name string, contents bool) {
	p = trimSep(p)
	vol := len(filepath.VolumeName(p))
	if len(p) == vol || (len(p) == vol+1 && os.IsPathSeparator(p[vol])) {
		return "", true
	}
	name = filepath.Base(p)
	if name == "." || name == ".." {
		return "", true
	}
	return name, false
}

func describe(t fs.FileMode) string {
	switch {
	case t&fs.ModeNamedPipe != 0:
		return "named pipe"
	case t&fs.ModeSocket != 0:
		return "socket"
	case t&fs.ModeCharDevice != 0:
		return "character device"
	default:
		return "device"
	}
}
