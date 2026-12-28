package cmd

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mars/marspi-cli/internal/config"
	sessionstore "github.com/mars/marspi-cli/internal/session"
	"github.com/mars/marspi-core/llm"
)

func TestSessionListCommand(t *testing.T) {
	root := t.TempDir()
	t.Chdir(root)
	cfg := &config.Config{
		ProjectRoot: root, BasePersist: filepath.Join(root, ".marspicli"),
		SessionDir: filepath.Join(root, ".marspicli", "session"),
		MemoryDir:  filepath.Join(root, ".marspicli", "memory"),
		LoopsDir:   filepath.Join(root, ".marspicli", "loops"),
	}
	store := sessionstore.NewStore(cfg.SessionDir)
	if err := os.MkdirAll(store.Dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := (sessionstore.File{Path: store.LegacyPath}).Save([]llm.Message{{"role": "user", "content": "legacy"}}); err != nil {
		t.Fatal(err)
	}
	id, path, err := store.New()
	if err != nil {
		t.Fatal(err)
	}
	if err := (sessionstore.File{Path: path}).Save([]llm.Message{{"role": "user", "content": "new task"}}); err != nil {
		t.Fatal(err)
	}

	var output, diagnostics bytes.Buffer
	if code := Execute(cfg, []string{"session", "list"}, strings.NewReader(""), &output, &diagnostics); code != 0 {
		t.Fatalf("exit=%d output=%q diagnostics=%q", code, output.String(), diagnostics.String())
	}
	if !strings.Contains(output.String(), "default") || !strings.Contains(output.String(), id) || !strings.Contains(output.String(), "new task") {
		t.Fatalf("session list=%q", output.String())
	}
	if diagnostics.Len() != 0 {
		t.Fatalf("diagnostics=%q", diagnostics.String())
	}
}

func TestSessionFlagValidationDoesNotStartAgent(t *testing.T) {
	cfg := &config.Config{APIKey: "fake", SessionDir: filepath.Join(t.TempDir(), "session")}
	for _, args := range [][]string{{"--session", "missing"}, {"run", "--session", "missing", "prompt"}} {
		code, output, diagnostics := invoke(cfg, "", args...)
		if code != 2 || output != "" || diagnostics == "" {
			t.Fatalf("args=%v exit=%d output=%q diagnostics=%q", args, code, output, diagnostics)
		}
	}
}

func TestSessionNewAndResumeCommands(t *testing.T) {
	root := t.TempDir()
	cfg := &config.Config{
		APIKey:      "fake",
		ProjectRoot: root,
		BasePersist: filepath.Join(root, ".marspicli"),
		SessionDir:  filepath.Join(root, ".marspicli", "session"),
		MemoryDir:   filepath.Join(root, ".marspicli", "memory"),
		LoopsDir:    filepath.Join(root, ".marspicli", "loops"),
		APIURL:      "https://example.invalid",
		Model:       "test",
		MaxContext:  100000,
		MaxIter:     3,
		Permission:  "legacy",
	}
	t.Setenv("MARS_PLAIN", "1")

	if code, _, diagnostics := invoke(cfg, "", "session", "new"); code != 0 || diagnostics != "" {
		t.Fatalf("session new exit=%d diagnostics=%q", code, diagnostics)
	}
	entries, err := sessionstore.NewStore(cfg.SessionDir).List()
	if err != nil || len(entries) != 1 || entries[0].ID == sessionstore.DefaultID {
		t.Fatalf("new sessions=%v err=%v", entries, err)
	}

	if code, _, diagnostics := invoke(cfg, "", "resume", entries[0].ID); code != 0 || diagnostics != "" {
		t.Fatalf("resume exit=%d diagnostics=%q", code, diagnostics)
	}
}
