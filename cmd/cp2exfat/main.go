// Command cp2exfat copies files and directory trees like cp(1), making sure
// that the result can be stored on an exFAT file system.
//
// Anything exFAT cannot represent is adapted automatically and reported as a
// warning on stderr: invalid characters in names are replaced, names that
// collide case-insensitively are made unique, symbolic links are stored as
// text files containing their target, special files are skipped, and so on.
// With --fail, the copy stops with an error at the first such item instead.
//
// Usage:
//
//	cp2exfat [-R] [-p] [--fail] SOURCE DEST
//	cp2exfat [-R] [-p] [--fail] SOURCE... DIRECTORY
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"os/signal"

	"github.com/christian-korneck/cp2exfat/internal/copier"
)

const usage = `Usage: cp2exfat [-R] [-p] [--fail] SOURCE DEST
       cp2exfat [-R] [-p] [--fail] SOURCE... DIRECTORY

Copy SOURCE to DEST, or multiple SOURCEs into DIRECTORY, like cp(1), making
sure the result can be stored on an exFAT file system. Anything exFAT cannot
store (invalid characters in names, names that differ only in case, symbolic
links, special files, ...) is adapted automatically and reported as a warning.

Options:
  -R, -r    copy directories recursively
  -p        preserve modification times (exFAT cannot store owners or
            permissions; times outside 1980-2107 are clamped)
  --fail    stop with an error instead of adapting anything
`

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	go func() {
		<-ctx.Done()
		stop() // a second interrupt terminates immediately
	}()
	os.Exit(run(ctx, os.Args[1:], os.Stderr))
}

// run executes the command with the given arguments and returns the exit
// status: 0 on success (even with warnings), 1 on errors, 130 if ctx was
// cancelled.
func run(ctx context.Context, args []string, stderr io.Writer) int {
	logger := log.New(stderr, "cp2exfat: ", 0)
	opts, operands, err := parseArgs(args, stderr)
	if errors.Is(err, flag.ErrHelp) {
		return 0
	}
	if err != nil {
		return 1
	}
	if len(operands) < 2 {
		if len(operands) == 0 {
			logger.Print("missing file operand")
		} else {
			logger.Printf("missing destination file operand after %s", copier.Quote(operands[0]))
		}
		fmt.Fprintln(stderr, "Try 'cp2exfat -h' for more information.")
		return 1
	}

	err = copier.Copy(ctx, operands[:len(operands)-1], operands[len(operands)-1], opts, logger)
	switch {
	case ctx.Err() != nil:
		logger.Print("interrupted")
		return 130
	case err != nil:
		return 1
	}
	return 0
}

// parseArgs parses flags and operands. Like GNU cp, flags may appear
// anywhere unless they follow "--".
func parseArgs(args []string, stderr io.Writer) (copier.Options, []string, error) {
	var opts copier.Options
	fs := flag.NewFlagSet("cp2exfat", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() { fmt.Fprint(fs.Output(), usage) }
	fs.BoolVar(&opts.Recursive, "R", false, "copy directories recursively")
	fs.BoolVar(&opts.Recursive, "r", false, "same as -R")
	fs.BoolVar(&opts.Fail, "fail", false, "stop with an error instead of adapting anything")
	fs.BoolVar(&opts.Preserve, "p", false, "preserve modification times")

	var operands []string
	for {
		if err := fs.Parse(args); err != nil {
			return opts, nil, err
		}
		rest := fs.Args()
		if n := len(args) - len(rest); n > 0 && args[n-1] == "--" {
			return opts, append(operands, rest...), nil
		}
		if len(rest) == 0 {
			return opts, operands, nil
		}
		operands = append(operands, rest[0])
		args = rest[1:]
	}
}
