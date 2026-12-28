package cmd

import (
	"bytes"
	"encoding/json"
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

func TestSessionListJSONAndResumeLast(t *testing.T) {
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
	store := sessionstore.NewStore(cfg.SessionDir)
	firstID, firstPath, err := store.New()
	if err != nil {
		t.Fatal(err)
	}
	if err := (sessionstore.File{Path: firstPath}).Save([]llm.Message{{"role": "user", "content": "first"}}); err != nil {
		t.Fatal(err)
	}
	_, secondPath, err := store.New()
	if err != nil {
		t.Fatal(err)
	}
	if err := (sessionstore.File{Path: secondPath}).Save([]llm.Message{{"role": "user", "content": "second"}}); err != nil {
		t.Fatal(err)
	}
	_ = firstID

	var output, diagnostics bytes.Buffer
	if code := Execute(cfg, []string{"session", "list", "--json"}, strings.NewReader(""), &output, &diagnostics); code != 0 {
		t.Fatalf("list exit=%d output=%q diagnostics=%q", code, output.String(), diagnostics.String())
	}
	var entries []sessionstore.Entry
	if err := json.Unmarshal(output.Bytes(), &entries); err != nil || len(entries) != 2 || entries[0].Path != "" {
		t.Fatalf("json entries=%v err=%v output=%q", entries, err, output.String())
	}

	output.Reset()
	diagnostics.Reset()
	t.Setenv("MARS_PLAIN", "1")
	if code := Execute(cfg, []string{"resume", "--last"}, strings.NewReader("/quit\n"), &output, &diagnostics); code != 0 || diagnostics.Len() != 0 {
		t.Fatalf("resume last exit=%d output=%q diagnostics=%q", code, output.String(), diagnostics.String())
	}
	if !strings.Contains(output.String(), "Marspi Cli v") || !strings.Contains(output.String(), "❯") {
		t.Fatalf("resume last output=%q", output.String())
	}
}

func TestResumeInteractiveSelectionSkipsCorruptSession(t *testing.T) {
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
	store := sessionstore.NewStore(cfg.SessionDir)
	_, path, err := store.New()
	if err != nil {
		t.Fatal(err)
	}
	if err := (sessionstore.File{Path: path}).Save([]llm.Message{{"role": "user", "content": "recoverable"}}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(store.SessionsDir, "broken.json"), []byte("{broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("MARS_PLAIN", "1")
	code, output, diagnostics := invoke(cfg, "1\n/quit\n", "resume")
	if code != 0 || diagnostics != "" || !strings.Contains(output, "recoverable") || strings.Contains(output, "broken") {
		t.Fatalf("resume selection exit=%d output=%q diagnostics=%q", code, output, diagnostics)
	}
}
