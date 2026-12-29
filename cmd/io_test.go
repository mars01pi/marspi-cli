package cmd

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mars/marspi-cli/internal/config"
	"github.com/mars/marspi-cli/internal/session"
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

func TestExecuteContextAlreadyCanceled(t *testing.T) {
	cfg := ioTestConfig(t.TempDir())
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	for _, args := range [][]string{nil, {"session", "new"}, {"resume", "default"}, {"run", "--json", "task"}} {
		var output, diagnostics bytes.Buffer
		if code := ExecuteContext(ctx, cfg, args, strings.NewReader(""), &output, &diagnostics); code != 130 || output.Len() != 0 {
			t.Fatalf("%v exit=%d output=%q diagnostics=%q", args, code, output.String(), diagnostics.String())
		}
	}
	if _, err := os.Stat(cfg.SessionDir); !os.IsNotExist(err) {
		t.Fatalf("canceled command initialized session storage: %v", err)
	}
}

func pipeInput(t *testing.T) (*os.File, *os.File) {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		w.Close()
		r.Close()
	})
	return r, w
}

func awaitExit(t *testing.T, done <-chan int, want int) {
	t.Helper()
	select {
	case code := <-done:
		if code != want {
			t.Fatalf("exit=%d, want %d", code, want)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("command still blocked after cancellation")
	}
}

func TestRunDeadlineWhileReadingPipe(t *testing.T) {
	r, _ := pipeInput(t)
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	cfg := ioTestConfig(t.TempDir())
	var output bytes.Buffer
	done := make(chan int, 1)
	go func() {
		done <- ExecuteContext(ctx, cfg, []string{"run", "--stream-json", "review"}, r, &output, io.Discard)
	}()
	awaitExit(t, done, 124)
	if output.Len() != 0 {
		t.Fatalf("unexpected events before EOF: %q", output.String())
	}
}

func TestRunCanceledDuringInjectedRead(t *testing.T) {
	cfg := ioTestConfig(t.TempDir())
	r, w := io.Pipe()
	defer r.Close()
	defer w.Close()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan int, 1)
	var output bytes.Buffer
	go func() {
		done <- ExecuteContext(ctx, cfg, []string{"run", "--json"}, r, &output, io.Discard)
	}()
	if _, err := w.Write([]byte("partial prompt")); err != nil {
		t.Fatal(err)
	}
	cancel()
	awaitExit(t, done, 130)
	if output.Len() != 0 {
		t.Fatalf("unexpected result for partial prompt: %q", output.String())
	}
}

func TestCancelIdlePlainReleasesSession(t *testing.T) {
	cfg := ioTestConfig(t.TempDir())
	store := session.NewStore(cfg.SessionDir)
	id, path, err := store.New()
	if err != nil {
		t.Fatal(err)
	}
	r, w := pipeInput(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan int, 1)
	go func() {
		done <- ExecuteContext(ctx, cfg, []string{"resume", id}, r, cancelOnText{"❯", cancel}, io.Discard)
	}()
	awaitExit(t, done, 130)
	release, err := (session.File{Path: path}).Lock()
	if err != nil {
		t.Fatal(err)
	}
	release()
	// The CLI borrows the file. No abandoned read may consume the next byte.
	if _, err := w.WriteString("x"); err != nil {
		t.Fatal(err)
	}
	w.Close()
	if data, err := io.ReadAll(r); err != nil || string(data) != "x" {
		t.Fatalf("input after cancellation: %q, %v", data, err)
	}
}

type cancelOnText struct {
	text   string
	cancel context.CancelFunc
}

func (w cancelOnText) Write(p []byte) (int, error) {
	if strings.Contains(string(p), w.text) {
		w.cancel()
	}
	return len(p), nil
}

func TestCancelPlainApprovalPreventsWrite(t *testing.T) {
	cfg := runConfig(t, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"choices":[{"finish_reason":"tool_calls","message":{"role":"assistant","tool_calls":[{"id":"w1","type":"function","function":{"name":"write","arguments":"{\"path\":\"denied.txt\",\"content\":\"blocked\"}"}}]}}]}`)
	})
	cfg.LoopsDir = cfg.BasePersist
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	r, w := pipeInput(t)
	if _, err := w.WriteString("request a write\n"); err != nil {
		t.Fatal(err)
	}
	done := make(chan int, 1)
	go func() {
		args := []string{"session", "new", "--permission", "workspace-write"}
		done <- ExecuteContext(ctx, cfg, args, r, cancelOnText{"[y/n]", cancel}, io.Discard)
	}()
	awaitExit(t, done, 130)
	if _, err := os.Stat(filepath.Join(cfg.ProjectRoot, "denied.txt")); !os.IsNotExist(err) {
		t.Fatalf("canceled tool wrote a file: %v", err)
	}
	entries, err := session.NewStore(cfg.SessionDir).List()
	if err != nil || len(entries) != 1 || entries[0].Corrupt || entries[0].MessageCount == 0 {
		t.Fatalf("session after cancellation: %+v err=%v", entries, err)
	}
	if code, _, diagnostics := invoke(cfg, "/quit\n", "--session", entries[0].ID); code != 0 {
		t.Fatalf("reopen exit=%d diagnostics=%q", code, diagnostics)
	}
}

func TestPlainSlashHelpAndLiteralPrompts(t *testing.T) {
	t.Setenv("MARS_PLAIN", "1")
	cfg := ioTestConfig(t.TempDir())
	var out bytes.Buffer
	input := strings.NewReader("/h\n/s\n/goal old\n/new project\n/unknown\n/q\n")
	app := NewAppWithIO(cfg, input, &out, &out)
	defer app.Close()
	var prompts []string
	app.runner.Model = llm.ModelFunc(func(_ context.Context, req llm.GenerateRequest, _ llm.StreamHandler) (llm.Response, error) {
		msg := req.Messages[len(req.Messages)-1]["content"].(string)
		prompt, _, _ := strings.Cut(msg, ", Current date:")
		prompts = append(prompts, prompt)
		return llm.Response{Content: "done", FinishReason: "stop"}, nil
	})
	if err := app.RunSession(""); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"/h or /help", "/s or /stop", "/sv or /supervise", "No task running.", "/goal is deprecated."} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("missing %q in %q", want, out.String())
		}
	}
	if len(prompts) != 2 || prompts[0] != "/new project" || prompts[1] != "/unknown" {
		t.Fatalf("literal prompts=%q", prompts)
	}
}
