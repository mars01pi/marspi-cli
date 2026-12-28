package cmd

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mars/marspi-cli/internal/config"
	"github.com/mars/marspi-core/llm"
)

func ioTestConfig(root string) *config.Config {
	base := filepath.Join(root, ".marspicli")
	return &config.Config{
		APIKey:      "fake",
		ProjectRoot: root,
		BasePersist: base,
		SessionDir:  filepath.Join(base, "session"),
		MemoryDir:   filepath.Join(base, "memory"),
		LoopsDir:    filepath.Join(base, "loops"),
		Model:       "test",
		MaxContext:  100000,
		MaxIter:     3,
		Permission:  "legacy",
		MCPEnabled:  false,
	}
}

func TestRunSessionUsesInjectedPlainStreams(t *testing.T) {
	root := t.TempDir()
	cfg := ioTestConfig(root)
	input := strings.NewReader("/quit\n")
	var output bytes.Buffer
	app := NewAppWithIO(cfg, input, &output, &output)
	t.Setenv("MARS_PLAIN", "1")

	if err := app.RunSession(filepath.Join(cfg.SessionDir, "session.json")); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(output.String(), "Marspi Cli v") || !strings.Contains(output.String(), "❯") {
		t.Fatalf("plain output=%q", output.String())
	}
}

func TestExecuteUsesInjectedPlainStreams(t *testing.T) {
	root := t.TempDir()
	cfg := ioTestConfig(root)
	var output, diagnostics bytes.Buffer
	t.Setenv("MARS_PLAIN", "1")

	if code := Execute(cfg, nil, strings.NewReader("/quit\n"), &output, &diagnostics); code != 0 {
		t.Fatalf("exit=%d output=%q diagnostics=%q", code, output.String(), diagnostics.String())
	}
	if !strings.Contains(output.String(), "Marspi Cli v") || !strings.Contains(output.String(), "❯") {
		t.Fatalf("plain output=%q", output.String())
	}
	if diagnostics.Len() != 0 {
		t.Fatalf("diagnostics=%q", diagnostics.String())
	}
}

func TestRunSessionContextCancelsTaskAndReleasesLock(t *testing.T) {
	root := t.TempDir()
	cfg := ioTestConfig(root)
	var output bytes.Buffer
	app := NewAppWithIO(cfg, strings.NewReader("hello\n"), &output, &output)
	started := make(chan struct{})
	app.runner.Model = llm.ModelFunc(func(ctx context.Context, _ llm.GenerateRequest, _ llm.StreamHandler) (llm.Response, error) {
		close(started)
		<-ctx.Done()
		return llm.Response{}, ctx.Err()
	})
	path := filepath.Join(cfg.SessionDir, "session.json")
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	t.Setenv("MARS_PLAIN", "1")
	go func() { done <- app.RunSessionContext(ctx, path) }()

	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("model was not started")
	}
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("session error=%v, want context.Canceled", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("session did not stop after context cancellation")
	}
	if _, err := os.Stat(path + ".lock"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("session lock remains after cancellation: %v", err)
	}
}
