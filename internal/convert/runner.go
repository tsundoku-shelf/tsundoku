package convert

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"

	"github.com/tsundoku-shelf/tsundoku/internal/toolenv"
)

// Tools Tsundoku runs.
const (
	toolCalibre = "ebook-convert"
	toolMutool  = "mutool"
)

// Output is what a tool printed.
type Output struct {
	Stdout, Stderr string
}

// Runner runs the external tools of a conversion. It is an interface so that tests do not need
// Calibre or MuPDF.
type Runner interface {
	// Run runs tool with args and waits for it. Stdout and stderr are returned even with an error
	// (tools print their usage on stderr when started without arguments). A tool that is not installed
	// gives an error for which errors.Is(err, ErrToolMissing) holds.
	Run(ctx context.Context, tool string, args ...string) (Output, error)
}

// ErrToolMissing means an external tool is not installed.
var ErrToolMissing = errors.New("tool not found")

// toolHints say where a missing tool comes from.
var toolHints = map[string]string{
	toolCalibre: "it is included in the Docker image",
	toolMutool:  "it is included in the Docker image (package mupdf-tools)",
}

type missingError struct{ tool string }

func (e *missingError) Error() string {
	msg := e.tool + " not found"
	if h := toolHints[e.tool]; h != "" {
		msg += "; " + h
	}
	return msg
}
func (e *missingError) Is(target error) bool { return target == ErrToolMissing }

// maxStderr is how much of a tool's error output goes into an error message.
const maxStderr = 2000

// ExecRunner runs tools as child processes at a low priority.
type ExecRunner struct {
	// Nice is the niceness given to tools through nice(1), if that is installed. 0 means the default (10).
	Nice int
}

// Run implements Runner. The caller bounds the run time with ctx.
func (r ExecRunner) Run(ctx context.Context, tool string, args ...string) (Output, error) {
	path, err := exec.LookPath(tool)
	if err != nil {
		return Output{}, &missingError{tool}
	}
	// RLIMIT_AS only for the light tools: Calibre's Qt WebEngine reserves huge virtual memory.
	name, argv := toolenv.Command(path, args, tool != toolCalibre)
	if nice, err := exec.LookPath("nice"); err == nil {
		n := r.Nice
		if n == 0 {
			n = 10
		}
		name, argv = nice, append([]string{"-n", fmt.Sprint(n), name}, argv...)
	}
	cmd := exec.CommandContext(ctx, name, argv...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &limited{buf: &stdout, max: 1 << 20}
	cmd.Stderr = &limited{buf: &stderr, max: 1 << 20}
	cmd.Env = toolenv.Env()
	cmd.WaitDelay = 5e9
	runErr := cmd.Run()
	out := Output{Stdout: stdout.String(), Stderr: stderr.String()}
	switch {
	case runErr == nil:
		return out, nil
	case ctx.Err() != nil:
		return out, fmt.Errorf("%s stopped: %w", tool, ctx.Err())
	}
	return out, fmt.Errorf("%s failed: %v: %s", tool, runErr, Tail(out.Stderr, maxStderr))
}

// Tail returns the last n bytes of s, trimmed, for error messages.
func Tail(s string, n int) string {
	s = strings.TrimSpace(s)
	if len(s) > n {
		s = "..." + s[len(s)-n:]
	}
	return s
}

// limited keeps roughly the last max bytes of what is written, so a chatty tool cannot fill memory and
// the end of its error output (the part that matters) survives.
type limited struct {
	buf *bytes.Buffer
	max int
}

func (l *limited) Write(p []byte) (int, error) {
	l.buf.Write(p)
	if l.buf.Len() > 2*l.max {
		b := l.buf.Bytes()
		keep := append([]byte(nil), b[len(b)-l.max:]...)
		l.buf.Reset()
		l.buf.Write(keep)
	}
	return len(p), nil
}
