package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/christian-korneck/cp2exfat/internal/copier"
)

func TestParseArgs(t *testing.T) {
	tests := []struct {
		args     []string
		want     copier.Options
		operands []string
	}{
		{[]string{"a", "b"}, copier.Options{}, []string{"a", "b"}},
		{[]string{"-R", "a", "b"}, copier.Options{Recursive: true}, []string{"a", "b"}},
		{[]string{"a", "-r", "b", "--fail"}, copier.Options{Recursive: true, Fail: true}, []string{"a", "b"}},
		{[]string{"a", "b", "-p"}, copier.Options{Preserve: true}, []string{"a", "b"}},
		{[]string{"-fail", "a", "--", "-R", "b"}, copier.Options{Fail: true}, []string{"a", "-R", "b"}},
		{[]string{"--", "--fail"}, copier.Options{}, []string{"--fail"}},
	}
	for _, tt := range tests {
		opts, ops, err := parseArgs(tt.args, &bytes.Buffer{})
		if err != nil || opts != tt.want || strings.Join(ops, "|") != strings.Join(tt.operands, "|") {
			t.Errorf("parseArgs(%q) = %+v, %q, %v", tt.args, opts, ops, err)
		}
	}
}

func TestUsageErrors(t *testing.T) {
	tests := []struct {
		args []string
		code int
		msg  string
	}{
		{nil, 1, "missing file operand"},
		{[]string{"a"}, 1, "missing destination file operand after 'a'"},
		{[]string{"-x", "a", "b"}, 1, "flag provided but not defined"},
		{[]string{"-h"}, 0, "Usage: cp2exfat"},
	}
	for _, tt := range tests {
		var stderr bytes.Buffer
		code := run(context.Background(), tt.args, &stderr)
		if code != tt.code || !strings.Contains(stderr.String(), tt.msg) {
			t.Errorf("run(%q) = %d, stderr:\n%s\nwant %d with %q", tt.args, code, stderr.String(), tt.code, tt.msg)
		}
	}
}

func TestRun(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "src")
	if err := os.MkdirAll(filepath.Join(src, "sub"), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "sub", "f"), []byte("f"), 0o666); err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(dir, "dst")
	ctx := context.Background()

	// Flags may follow the operands, like with GNU cp.
	var stderr bytes.Buffer
	if code := run(ctx, []string{src, dst, "-R", "-p"}, &stderr); code != 0 || stderr.Len() != 0 {
		t.Fatalf("exit %d, stderr:\n%s", code, stderr.String())
	}
	if b, err := os.ReadFile(filepath.Join(dst, "sub", "f")); err != nil || string(b) != "f" {
		t.Errorf("copy = %q, %v", b, err)
	}

	stderr.Reset()
	if code := run(ctx, []string{filepath.Join(dir, "missing"), dst}, &stderr); code != 1 ||
		!strings.Contains(stderr.String(), "cannot stat") {
		t.Errorf("missing source: exit %d, stderr:\n%s", code, stderr.String())
	}

	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	stderr.Reset()
	if code := run(cancelled, []string{"-R", src, filepath.Join(dir, "dst2")}, &stderr); code != 130 ||
		!strings.Contains(stderr.String(), "interrupted") {
		t.Errorf("interrupted: exit %d, stderr:\n%s", code, stderr.String())
	}
}
