// Package copier copies files and directory trees with the semantics of
// cp(1) while adapting everything exFAT cannot store: names are made valid
// and unique, symbolic links become placeholder files, special files are
// skipped and, with Options.Preserve, timestamps are kept within exFAT's
// range. Each adaptation is reported as a warning.
//
// One goroutine walks the source and makes every decision; a fixed set of
// workers copies file data, with a separate lane for large files.
package copier

import (
	"context"
	"errors"
	"io/fs"
	"log"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/christian-korneck/cp2exfat/internal/exfat"
)

// Options controls how Copy behaves.
type Options struct {
	Recursive bool // copy directories recursively (cp -R)
	Preserve  bool // preserve modification times (cp -p)
	Fail      bool // stop at the first item that would need adapting
}

// ErrFailed is returned by Copy if any error occurred. The errors have
// already been reported to the logger.
var ErrFailed = errors.New("errors occurred")

// Copy copies srcs to dest with the semantics of cp(1): if dest is an
// existing directory, each source is copied into it, otherwise the single
// source is copied to dest. Anything exFAT cannot store is adapted and
// reported to logger as a warning (or, with Options.Fail, stops the copy).
//
// Copy reports every problem to logger as it happens and keeps going, like
// cp. It returns nil on success, ErrFailed if anything went wrong, or
// ctx.Err() if ctx was cancelled.
func Copy(ctx context.Context, srcs []string, dest string, opts Options, logger *log.Logger) error {
	if len(srcs) == 0 {
		return errors.New("no source operand")
	}
	c := newCopier(ctx, opts, logger)
	c.run(srcs, dest)
	c.wait()
	if err := ctx.Err(); err != nil {
		return err
	}
	c.restoreDirTimes() // only once all files are written
	if c.failed.Load() {
		return ErrFailed
	}
	return nil
}

const (
	// numWorkers is the number of files copied concurrently. A few files
	// in flight hide per-file latency (metadata updates, flash write
	// latency, virus scanners); more just contend for the exFAT driver's
	// per-volume lock and turn sequential writes into random ones.
	numWorkers = 4

	// largeFileSize is the size from which files are copied one at a time
	// in their own lane: parallel large writers interleave exFAT's cluster
	// allocation, which fragments the files and is slow on flash media.
	largeFileSize = 16 << 20

	// bufferSize is the size of the copy buffer per worker.
	bufferSize = 1 << 20

	// queueLen is how many files the walker may run ahead of the workers.
	queueLen = 256
)

// errAborted is returned when Options.Fail stops the copy.
var errAborted = errors.New("aborted")

type kind uint8

const (
	kindFile    kind = iota // regular file (or anything else copied as content)
	kindDir                 // directory
	kindLink                // symbolic link, stored as a placeholder file
	kindSpecial             // FIFO, socket or device: skipped
)

// entry is a source item and what to do with it.
type entry struct {
	src      string      // source path
	name     string      // source base name
	contents bool        // operand like "." or "/": copy its contents, not itself
	info     fs.FileInfo // operands only: for same-file checks
	kind     kind
	perm     fs.FileMode // permission bits for the new file or directory
	size     int64       // files: size, used to pick the copy lane
	link     string      // links: the link target
	special  string      // special files: what kind it is
	mtime    time.Time   // modification time (zero if unknown)

	final  string       // destination name
	change exfat.Change // why final differs from name
}

// job is a file for the workers to write: a copy of src, or a placeholder
// containing link.
type job struct {
	src, dst string
	link     string
	isLink   bool
	mtime    time.Time // placeholders: modification time to preserve
}

// dirTime is a directory whose modification time is set once all files
// have been written into it.
type dirTime struct {
	path  string
	mtime time.Time
}

// copier copies operands. The walker runs in the calling goroutine and
// makes every decision (names, adaptations); file data is written by a
// fixed set of workers fed through a queue, so the walker can run ahead
// without a goroutine handoff per file. Large files have their own lane.
type copier struct {
	ctx    context.Context
	opts   Options
	log    *log.Logger
	failed atomic.Bool

	small chan job // queue of the small-file workers
	large chan job // queue of the large-file lane (one file at a time)
	wg    sync.WaitGroup
	bufs  chan []byte // free copy buffers, kept across files

	dirTimes []dirTime // -p: directory times to restore at the end (walker only)
}

func newCopier(ctx context.Context, opts Options, logger *log.Logger) *copier {
	c := &copier{
		ctx:   ctx,
		opts:  opts,
		log:   logger,
		small: make(chan job, queueLen),
		large: make(chan job, queueLen),
		bufs:  make(chan []byte, numWorkers+1),
	}
	for range numWorkers {
		c.wg.Go(func() { c.work(c.small) })
	}
	c.wg.Go(func() { c.work(c.large) })
	return c
}

func (c *copier) work(jobs <-chan job) {
	for j := range jobs {
		if c.ctx.Err() != nil {
			continue // interrupted: drain the queue without starting anything
		}
		var err error
		if j.isLink {
			err = c.writePlaceholder(j.dst, j.link, j.mtime)
		} else {
			err = c.copyFile(j.src, j.dst)
		}
		c.report(err)
	}
}

// wait waits for all queued copies to finish.
func (c *copier) wait() {
	close(c.small)
	close(c.large)
	c.wg.Wait()
}

// enqueue hands j to the workers behind queue, waiting while it is full.
func (c *copier) enqueue(queue chan<- job, j job) error {
	if err := c.ctx.Err(); err != nil {
		return err // don't start anything new once interrupted
	}
	select {
	case queue <- j:
		return nil
	case <-c.ctx.Done():
		return c.ctx.Err()
	}
}

// errorf reports an error; the exit status will be non-zero.
func (c *copier) errorf(format string, args ...any) {
	c.failed.Store(true)
	c.log.Printf(format, args...)
}

// adapt reports that something has to be adapted for exFAT. Normally that
// is a warning and adapt returns nil; with --fail it is an error and adapt
// returns errAborted.
func (c *copier) adapt(format string, args ...any) error {
	if c.opts.Fail {
		c.errorf(format+" (not allowed with --fail, aborting)", args...)
		return errAborted
	}
	c.log.Printf("warning: "+format, args...)
	return nil
}

// report reports err unless it is caused by an interruption.
func (c *copier) report(err error) {
	if err != nil && !errors.Is(err, context.Canceled) {
		c.errorf("%v", err)
	}
}

// cause strips the operation and path from err, which messages already
// show.
func cause(err error) error {
	var pe *fs.PathError
	if errors.As(err, &pe) {
		return pe.Err
	}
	var le *os.LinkError
	if errors.As(err, &le) {
		return le.Err
	}
	var se *os.SyscallError
	if errors.As(err, &se) {
		return se.Err
	}
	return err
}

// Quote quotes a path for messages: 'like this' if it is printable, otherwise
// with Go escapes, so that odd names cannot garble the terminal.
func Quote(s string) string {
	if utf8.ValidString(s) && !strings.ContainsFunc(s, func(r rune) bool {
		return r == '\'' || !unicode.IsPrint(r)
	}) {
		return "'" + s + "'"
	}
	return strconv.Quote(s)
}
