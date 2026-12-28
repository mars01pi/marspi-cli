package tools

import (
	"context"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

func TestBashExitStatus(t *testing.T) {
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("sh unavailable")
	}
	registry := NewRegistry(Options{Root: t.TempDir()})
	defer registry.Close()
	for _, tc := range []struct {
		name, cmd string
		ok        bool
		want      string
	}{
		{"success", "printf 'ok'", true, "exit code: 0\nok"},
		{"failure", "printf 'out\\n'; printf 'err\\n' >&2; exit 7", false, "exit code: 7\nout\nerr"},
		{"silent failure", "exit 1", false, "exit code: 1\n(empty)"},
		{"ordinary exit 124", "exit 124", false, "exit code: 124\n(empty)"},
		{"missing command", "   ", false, "error: bash requires a non-empty command"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, meta := registry.ExecuteQuiet("bash", map[string]any{"cmd": tc.cmd})
			if meta.Success != tc.ok || meta.Canceled || meta.Denied || got != tc.want || strings.Join(meta.PreviewLines, "\n") != tc.want {
				t.Fatalf("content=%q meta=%+v, want success=%t content=%q", got, meta, tc.ok, tc.want)
			}
		})
	}
}

func TestBashStartError(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	got := (&bashTool{}).Run(map[string]any{"cmd": "echo ok"})
	if got.Success || !strings.Contains(got.Content.(string), "sh") || strings.Contains(got.Content.(string), "exit code:") {
		t.Fatalf("start error=%+v", got)
	}
}

func TestBashDeadlinePreservesPartialOutput(t *testing.T) {
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("sh unavailable")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 500*time.Millisecond)
	defer cancel()
	got := (&bashTool{}).RunCtx(ctx, ExecutionMeta{}, map[string]any{"cmd": "printf 'started\\n'; exec sleep 5"})
	if got.Success || got.Content != "error: bash timed out\nstarted" {
		t.Fatalf("timeout result=%+v", got)
	}
}

func TestBashCancelWhileWaitingForChild(t *testing.T) {
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("sh unavailable")
	}
	t.Chdir(t.TempDir())
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan Result, 1)
	go func() {
		done <- (&bashTool{}).RunCtx(ctx, ExecutionMeta{}, map[string]any{
			"cmd": "printf started; sleep 6 & echo ready > ready; wait",
		})
	}()
	deadline := time.After(3 * time.Second)
	for {
		if _, err := os.Stat("ready"); err == nil {
			break
		}
		select {
		case result := <-done:
			t.Fatalf("command exited before cancellation: %+v", result)
		case <-deadline:
			t.Fatal("shell failed to start")
		case <-time.After(10 * time.Millisecond):
		}
	}
	cancel()
	select {
	case got := <-done:
		if got.Success || got.Content != "error: bash canceled\nstarted" {
			t.Fatalf("canceled result=%+v", got)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("child kept output open after cancellation")
	}
}
