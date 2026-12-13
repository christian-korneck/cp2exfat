package copier

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"time"

	"github.com/christian-korneck/cp2exfat/internal/exfat"
)

// copyFile copies the contents of src to dst, creating or truncating dst.
// A partially written dst is removed.
func (c *copier) copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return fmt.Errorf("cannot open %s for reading: %w", Quote(src), cause(err))
	}
	defer in.Close()
	info, err := in.Stat()
	if err != nil {
		return fmt.Errorf("cannot stat %s: %w", Quote(src), cause(err))
	}
	out, err := create(dst, info.Mode().Perm())
	if err != nil {
		return err
	}
	buf := c.getBuffer()
	defer c.putBuffer(buf)
	// The wrappers hide *os.File's ReadFrom/WriteTo, which would ignore
	// the buffer and copy in 32 KiB chunks between file systems.
	_, err = io.CopyBuffer(writer{out, dst}, reader{c.ctx, in, src}, buf)
	if err := finish(out, dst, err); err != nil {
		return err
	}
	// Use the time of the open source file, i.e. of the data just copied.
	return c.setTime(dst, info.ModTime())
}

// getBuffer returns a copy buffer. Buffers are recycled through a free list
// rather than a sync.Pool: the heap is small, so the garbage collector runs
// often and would keep discarding pooled buffers, making every file pay for
// a fresh 1 MiB allocation.
func (c *copier) getBuffer() []byte {
	select {
	case b := <-c.bufs:
		return b
	default:
		return make([]byte, bufferSize)
	}
}

func (c *copier) putBuffer(b []byte) {
	select {
	case c.bufs <- b:
	default:
	}
}

// writePlaceholder stores a symbolic link as a regular file containing the
// link target, like git does on file systems without symlinks.
func (c *copier) writePlaceholder(dst, target string, mtime time.Time) error {
	out, err := create(dst, 0o666)
	if err != nil {
		return err
	}
	_, err = io.WriteString(writer{out, dst}, target)
	if err := finish(out, dst, err); err != nil {
		return err
	}
	return c.setTime(dst, mtime)
}

// setTime gives path the modification time mtime, limited to exFAT's
// range, if -p was given. The access time is left alone: Go has no
// portable way to read it.
func (c *copier) setTime(path string, mtime time.Time) error {
	if !c.opts.Preserve || mtime.IsZero() {
		return nil
	}
	mtime, _ = exfat.ClampTime(mtime) // the walker has already warned
	if err := os.Chtimes(path, time.Time{}, mtime); err != nil {
		return fmt.Errorf("preserving times for %s: %w", Quote(path), cause(err))
	}
	return nil
}

// restoreDirTimes sets the preserved modification times of the copied
// directories. It must run after all files have been written, because
// writing into a directory changes its modification time.
func (c *copier) restoreDirTimes() {
	for _, d := range c.dirTimes {
		c.report(c.setTime(d.path, d.mtime))
	}
}

func formatTime(t time.Time) string {
	return t.UTC().Format("2006-01-02 15:04:05 MST")
}

func create(path string, perm fs.FileMode) (*os.File, error) {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, perm)
	if err != nil {
		if info, serr := os.Stat(path); serr == nil && info.IsDir() {
			return nil, fmt.Errorf("cannot overwrite directory %s with non-directory", Quote(path))
		}
		return nil, fmt.Errorf("cannot create regular file %s: %w", Quote(path), cause(err))
	}
	return f, nil
}

// finish closes out and removes it if anything went wrong, so that an
// incomplete copy never looks complete.
func finish(out *os.File, path string, err error) error {
	if cerr := out.Close(); err == nil && cerr != nil {
		err = fmt.Errorf("error writing %s: %w", Quote(path), cause(cerr))
	}
	if err != nil {
		os.Remove(path)
	}
	return err
}

func makeDir(path string, perm fs.FileMode) error {
	err := os.Mkdir(path, perm|0o700)
	if err == nil {
		return nil
	}
	if errors.Is(err, fs.ErrExist) {
		if info, serr := os.Stat(path); serr == nil && info.IsDir() {
			return nil // merge into the existing directory
		}
		return fmt.Errorf("cannot overwrite non-directory %s with directory", Quote(path))
	}
	return fmt.Errorf("cannot create directory %s: %w", Quote(path), cause(err))
}

// reader reads from a file until ctx is cancelled.
type reader struct {
	ctx  context.Context
	f    *os.File
	name string
}

func (r reader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	n, err := r.f.Read(p)
	if err != nil && err != io.EOF {
		err = fmt.Errorf("error reading %s: %w", Quote(r.name), cause(err))
	}
	return n, err
}

type writer struct {
	f    *os.File
	name string
}

func (w writer) Write(p []byte) (int, error) {
	n, err := w.f.Write(p)
	if err != nil {
		err = fmt.Errorf("error writing %s: %w", Quote(w.name), cause(err))
	}
	return n, err
}
