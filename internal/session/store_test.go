package session

import (
	"encoding/json"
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
	createdAt := entries[0].CreatedAt
	if err := (File{Path: path}).Save([]llm.Message{{"role": "user", "content": "updated"}}); err != nil {
		t.Fatal(err)
	}
	updated, err := store.List()
	if err != nil || len(updated) != 2 || !updated[0].CreatedAt.Equal(createdAt) {
		t.Fatalf("created time changed after save: initial=%v updated=%v err=%v", createdAt, updated, err)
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

func TestStoreKeepsLegacyCreationTimeStable(t *testing.T) {
	store := NewStore(filepath.Join(t.TempDir(), "session"))
	if err := os.MkdirAll(store.Dir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := store.LegacyPath
	if err := os.WriteFile(path, []byte(`[{"role":"user","content":"first"}]`), 0o600); err != nil {
		t.Fatal(err)
	}
	first, err := store.List()
	if err != nil || len(first) != 1 {
		t.Fatalf("first list=%v err=%v", first, err)
	}
	if err := (File{Path: path}).Save([]llm.Message{{"role": "user", "content": "second"}}); err != nil {
		t.Fatal(err)
	}
	second, err := store.List()
	if err != nil || len(second) != 1 || !second[0].CreatedAt.Equal(first[0].CreatedAt) {
		t.Fatalf("creation time changed: first=%v second=%v err=%v", first, second, err)
	}
}

func TestEntryJSONOmitsLocalPath(t *testing.T) {
	data, err := json.Marshal(Entry{ID: "abc", Path: "/private/project/session.json"})
	if err != nil || strings.Contains(string(data), "private/project") {
		t.Fatalf("entry JSON leaked path: %s err=%v", data, err)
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
