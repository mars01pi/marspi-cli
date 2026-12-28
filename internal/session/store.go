package session

import (
	"crypto/rand"
	"encoding/base32"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/mars/marspi-core/llm"
)

const DefaultID = "default"

type Entry struct {
	ID           string    `json:"id"`
	Title        string    `json:"title"`
	Path         string    `json:"-"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
	MessageCount int       `json:"message_count"`
	Corrupt      bool      `json:"corrupt,omitempty"`
}

type metadata struct {
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

type Store struct {
	Dir         string
	LegacyPath  string
	SessionsDir string
	IndexPath   string
}

func NewStore(sessionDir string) Store {
	return Store{
		Dir:         sessionDir,
		LegacyPath:  filepath.Join(sessionDir, "session.json"),
		SessionsDir: filepath.Join(sessionDir, "sessions"),
		IndexPath:   filepath.Join(sessionDir, "index.json"),
	}
}

func (store Store) New() (string, string, error) {
	if err := os.MkdirAll(store.SessionsDir, 0o755); err != nil {
		return "", "", err
	}
	for range 10 {
		id, err := newID()
		if err != nil {
			return "", "", err
		}
		path := filepath.Join(store.SessionsDir, id+".json")
		if _, err := os.Stat(path); err == nil {
			continue
		} else if !errors.Is(err, os.ErrNotExist) {
			return "", "", err
		}
		if err := (File{Path: path}).Save(nil); err != nil {
			return "", "", err
		}
		now := time.Now().UTC()
		if err := writeMetadata(path, now, now); err != nil {
			_ = os.Remove(path)
			return "", "", err
		}
		return id, path, nil
	}
	return "", "", errors.New("could not allocate a unique session id")
}

func (store Store) Path(id string) (string, error) {
	if id == "" || id == DefaultID {
		return store.LegacyPath, nil
	}
	if !validID(id) {
		return "", fmt.Errorf("invalid session id %q", id)
	}
	path := filepath.Join(store.SessionsDir, id+".json")
	if _, err := os.Stat(path); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", fmt.Errorf("session %q not found", id)
		}
		return "", err
	}
	return path, nil
}

func (store Store) List() ([]Entry, error) {
	var entries []Entry
	if _, err := os.Stat(store.LegacyPath); err == nil {
		entry, err := store.entry(DefaultID, store.LegacyPath)
		if err != nil {
			return nil, err
		}
		entries = append(entries, entry)
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	files, err := filepath.Glob(filepath.Join(store.SessionsDir, "*.json"))
	if err != nil {
		return nil, err
	}
	for _, path := range files {
		id := strings.TrimSuffix(filepath.Base(path), ".json")
		if !validID(id) {
			continue
		}
		entry, err := store.entry(id, path)
		if err != nil {
			return nil, err
		}
		entries = append(entries, entry)
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].UpdatedAt.After(entries[j].UpdatedAt) })
	if err := store.writeIndex(entries); err != nil {
		return nil, err
	}
	return entries, nil
}

func (store Store) entry(id, path string) (Entry, error) {
	info, err := os.Stat(path)
	if err != nil {
		return Entry{}, err
	}
	createdAt, updatedAt, err := ensureMetadata(path, info.ModTime())
	if err != nil {
		return Entry{}, err
	}
	entry := Entry{ID: id, Title: "Untitled session", Path: path, CreatedAt: createdAt, UpdatedAt: updatedAt}
	data, err := os.ReadFile(path)
	if err != nil {
		return Entry{}, err
	}
	var messages []llm.Message
	if err := json.Unmarshal(data, &messages); err != nil {
		entry.Corrupt = true
		entry.Title = "Corrupt session"
		return entry, nil
	}
	entry.MessageCount = len(messages)
	entry.Title = sessionTitle(messages)
	return entry, nil
}

func metadataPath(path string) string { return path + ".meta" }

func ensureMetadata(path string, fallback time.Time) (time.Time, time.Time, error) {
	data, err := os.ReadFile(metadataPath(path))
	if err == nil {
		var value metadata
		if err := json.Unmarshal(data, &value); err == nil && !value.CreatedAt.IsZero() {
			if value.UpdatedAt.IsZero() {
				value.UpdatedAt = fallback.UTC()
			}
			return value.CreatedAt, value.UpdatedAt, nil
		}
	}
	if !errors.Is(err, os.ErrNotExist) && err != nil {
		return time.Time{}, time.Time{}, err
	}
	createdAt := fallback.UTC()
	if err := writeMetadata(path, createdAt, fallback); err != nil {
		return time.Time{}, time.Time{}, err
	}
	return createdAt, fallback.UTC(), nil
}

func writeMetadata(path string, createdAt, updatedAt time.Time) error {
	data, err := json.Marshal(metadata{CreatedAt: createdAt.UTC(), UpdatedAt: updatedAt.UTC()})
	if err != nil {
		return err
	}
	return os.WriteFile(metadataPath(path), data, 0o600)
}

func (store Store) writeIndex(entries []Entry) error {
	if err := os.MkdirAll(store.Dir, 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(entries, "", "  ")
	if err != nil {
		return err
	}
	temporary := store.IndexPath + ".tmp"
	if err := os.WriteFile(temporary, data, 0o644); err != nil {
		return err
	}
	if err := os.Rename(temporary, store.IndexPath); err != nil {
		return errors.Join(err, os.Remove(temporary))
	}
	return nil
}

func sessionTitle(messages []llm.Message) string {
	for _, message := range messages {
		if role, _ := message["role"].(string); role != "user" {
			continue
		}
		content, _ := message["content"].(string)
		content = strings.TrimSpace(strings.SplitN(content, "\n", 2)[0])
		if content == "" {
			continue
		}
		if content = truncateRunes(content, 60); content != "" {
			return content
		}
	}
	return "Untitled session"
}

func truncateRunes(value string, limit int) string {
	if utf8.RuneCountInString(value) <= limit {
		return value
	}
	runes := []rune(value)
	return string(runes[:limit-1]) + "…"
}

func newID() (string, error) {
	var raw [8]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	return strings.ToLower(base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(raw[:])[:12]), nil
}

func validID(id string) bool {
	if id == "" || len(id) > 64 {
		return false
	}
	for _, r := range id {
		if (r < 'a' || r > 'z') && (r < 'A' || r > 'Z') && (r < '0' || r > '9') && r != '_' && r != '-' {
			return false
		}
	}
	return true
}
