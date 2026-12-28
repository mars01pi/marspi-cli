//go:build darwin || linux

package cmd

import (
	"bytes"
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/charmbracelet/x/term"
	"github.com/creack/pty"
	"golang.org/x/sys/unix"

	"github.com/mars/marspi-cli/internal/session"
)

// Give the child its own controlling terminal and foreground process group.
func TestTerminalExit(t *testing.T) {
	if os.Getenv("MARS_TEST_TERMINAL_CHILD") == "1" {
		before, err := term.GetState(os.Stdin.Fd())
		if err != nil {
			t.Fatal(err)
		}
		code := Execute(ioTestConfig("."), nil, os.Stdin, os.Stdout, os.Stderr)
		// macOS revokes the controlling terminal when its session leader exits.
		after, err := term.GetState(os.Stdin.Fd())
		if err != nil {
			t.Fatal(err)
		}
		// macOS sets PENDIN on the switch back to canonical mode.
		before.Lflag &^= unix.PENDIN
		after.Lflag &^= unix.PENDIN
		if *before != *after {
			t.Fatalf("terminal not restored: before=%+v after=%+v", before, after)
		}
		os.Exit(code)
	}
	for _, tc := range []struct {
		name, plain, ready string
		terminate          bool
		want               int
	}{
		{"Plain Ctrl+C", "1", "❯", false, 130},
		{"TUI Ctrl+C", "0", "Marspi Cli", false, 0},
		{"TUI SIGTERM", "0", "Marspi Cli", true, 130},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			child := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestTerminalExit$")
			child.Dir = t.TempDir()
			child.Env = append(os.Environ(), "MARS_TEST_TERMINAL_CHILD=1", "MARS_PLAIN="+tc.plain, "GORACE=atexit_sleep_ms=0")
			master, err := pty.StartWithSize(child, &pty.Winsize{Rows: 30, Cols: 120})
			if err != nil {
				t.Fatal(err)
			}
			defer master.Close()
			var output bytes.Buffer
			b := make([]byte, 4096)
			for !bytes.Contains(output.Bytes(), []byte(tc.ready)) {
				n, readErr := master.Read(b)
				output.Write(b[:n])
				if readErr != nil {
					break
				}
			}
			if tc.terminate {
				err = child.Process.Signal(syscall.SIGTERM)
			} else {
				_, err = master.Write([]byte{3})
			}
			if err != nil {
				t.Error(err)
				cancel()
			}
			// The PTY reports EOF on macOS and EIO on Linux after the child exits.
			_, _ = io.Copy(&output, master)
			waitErr := child.Wait()
			if got := child.ProcessState.ExitCode(); got != tc.want || !bytes.Contains(output.Bytes(), []byte(tc.ready)) {
				t.Fatalf("exit=%d want=%d err=%v terminal=%q", got, tc.want, waitErr, output.String())
			}
			path := filepath.Join(child.Dir, ".marspicli", "session", "session.json")
			release, err := (session.File{Path: path}).Lock()
			if err != nil {
				t.Fatal(err)
			}
			release()
		})
	}
}
