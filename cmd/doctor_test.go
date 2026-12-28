package cmd

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mars/marspi-cli/internal/config"
	sessionstore "github.com/mars/marspi-cli/internal/session"
	"github.com/mars/marspi-cli/internal/ui"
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
	var output bytes.Buffer
	printer := ui.NewPrinterWithIO(strings.NewReader(""), &output)
	if fails := DoctorWithPrinter(cfg, printer); fails != 0 {
		t.Fatalf("valid managed session reported %d failures", fails)
	}
	if !strings.Contains(output.String(), "session: 1 file(s)") {
		t.Fatalf("doctor output=%q", output.String())
	}

	if err := os.WriteFile(filepath.Join(store.SessionsDir, "broken.json"), []byte("{broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	if fails := DoctorWithPrinter(cfg, printer); fails != 1 {
		t.Fatalf("corrupt managed session reported %d failures, want 1", fails)
	}
}
