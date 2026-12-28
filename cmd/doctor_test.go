package cmd

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/mars/marspi-cli/internal/config"
	sessionstore "github.com/mars/marspi-cli/internal/session"
	"github.com/mars/marspi-core/llm"
)

func TestDoctorChecksManagedSessions(t *testing.T) {
	root := t.TempDir()
	cfg := &config.Config{
		APIKey:     "fake",
		SessionDir: filepath.Join(root, "session"),
	}
	store := sessionstore.NewStore(cfg.SessionDir)
	id, path, err := store.New()
	if err != nil {
		t.Fatal(err)
	}
	if err := (sessionstore.File{Path: path}).Save([]llm.Message{{"role": "user", "content": id}}); err != nil {
		t.Fatal(err)
	}
	if fails := Doctor(cfg); fails != 0 {
		t.Fatalf("valid managed session reported %d failures", fails)
	}

	if err := os.WriteFile(filepath.Join(store.SessionsDir, "broken.json"), []byte("{broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	if fails := Doctor(cfg); fails != 1 {
		t.Fatalf("corrupt managed session reported %d failures, want 1", fails)
	}
}
