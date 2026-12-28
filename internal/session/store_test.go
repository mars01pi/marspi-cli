package session

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mars/marspi-core/llm"
)

func TestStoreCreatesListsAndResolvesSessions(t *testing.T) {
	store := NewStore(filepath.Join(t.TempDir(), "session"))
	if err := os.MkdirAll(store.Dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := (File{Path: store.LegacyPath}).Save([]llm.Message{{"role": "user", "content": "legacy question"}}); err != nil {
		t.Fatal(err)
	}
	id, path, err := store.New()
	if err != nil || id == "" || !strings.HasSuffix(path, id+".json") {
		t.Fatalf("new session id=%q path=%q err=%v", id, path, err)
	}
	if err := (File{Path: path}).Save([]llm.Message{{"role": "user", "content": "new question\nwith details"}}); err != nil {
		t.Fatal(err)
	}
	entries, err := store.List()
	if err != nil || len(entries) != 2 {
		t.Fatalf("entries=%v err=%v", entries, err)
	}
	if entries[0].ID != id || entries[0].Title != "new question" || entries[0].MessageCount != 1 {
		t.Fatalf("new entry=%+v", entries[0])
	}
	if legacy, err := store.Path(DefaultID); err != nil || legacy != store.LegacyPath {
		t.Fatalf("default path=%q err=%v", legacy, err)
	}
	if resolved, err := store.Path(id); err != nil || resolved != path {
		t.Fatalf("resolved path=%q err=%v", resolved, err)
	}
	if _, err := store.Path("../outside"); err == nil {
		t.Fatal("path traversal session id accepted")
	}
	if _, err := os.Stat(store.IndexPath); err != nil {
		t.Fatalf("index missing: %v", err)
	}
	if err := os.WriteFile(store.IndexPath, []byte("{broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	if entries, err := store.List(); err != nil || len(entries) != 2 {
		t.Fatalf("list after corrupt index=%v err=%v", entries, err)
	}
	index, err := os.ReadFile(store.IndexPath)
	if err != nil || strings.Contains(string(index), "\"path\"") {
		t.Fatalf("index should be rebuilt without absolute paths: %s, err=%v", index, err)
	}
}

func TestStoreListsCorruptSessionWithoutBlockingOthers(t *testing.T) {
	store := NewStore(filepath.Join(t.TempDir(), "session"))
	if err := os.MkdirAll(store.SessionsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(store.SessionsDir, "broken.json"), []byte("{broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	entries, err := store.List()
	if err != nil || len(entries) != 1 || !entries[0].Corrupt {
		t.Fatalf("entries=%v err=%v", entries, err)
	}
}
