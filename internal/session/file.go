package session

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/mars/marspi-core/llm"
)

var ErrCorrupt = errors.New("session file is corrupted")
var ErrLocked = errors.New("session is locked")

const staleLockGracePeriod = 10 * time.Minute

type File struct {
	Path string
}

type lockRecord struct {
	PID       int    `json:"pid"`
	Host      string `json:"host"`
	CreatedAt string `json:"created_at"`
}

// Lock reserves a session path for one runtime instance. The lock is held
// until the returned release function is called.
func (file File) Lock() (func(), error) {
	if err := os.MkdirAll(filepath.Dir(file.Path), 0o755); err != nil {
		return nil, err
	}
	lockPath := file.Path + ".lock"
	host, _ := os.Hostname()
	record, err := json.Marshal(lockRecord{PID: os.Getpid(), Host: host, CreatedAt: time.Now().UTC().Format(time.RFC3339Nano)})
	if err != nil {
		return nil, err
	}
	handle, err := os.OpenFile(lockPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		if errors.Is(err, os.ErrExist) {
			if removeStaleLock(lockPath) {
				return file.Lock()
			}
			return nil, fmt.Errorf("%w: %s (%s)", ErrLocked, lockPath, lockDescription(lockPath))
		}
		return nil, err
	}
	if _, err := handle.Write(record); err != nil {
		_ = handle.Close()
		_ = os.Remove(lockPath)
		return nil, err
	}
	if err := handle.Close(); err != nil {
		_ = os.Remove(lockPath)
		return nil, err
	}
	var once sync.Once
	return func() { once.Do(func() { _ = os.Remove(lockPath) }) }, nil
}

func removeStaleLock(path string) bool {
	data, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	var record lockRecord
	if err := json.Unmarshal(data, &record); err != nil {
		return false
	}
	host, _ := os.Hostname()
	if record.Host != "" && record.Host != host {
		return false
	}
	createdAt, err := time.Parse(time.RFC3339Nano, record.CreatedAt)
	if err != nil || time.Since(createdAt) < staleLockGracePeriod || processAlive(record.PID) {
		return false
	}
	return os.Remove(path) == nil
}

func lockDescription(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return "lock metadata unavailable"
	}
	var record lockRecord
	if err := json.Unmarshal(data, &record); err != nil {
		return "lock metadata invalid"
	}
	return fmt.Sprintf("pid=%d host=%s created_at=%s", record.PID, record.Host, record.CreatedAt)
}

func (file File) Load() ([]llm.Message, error) {
	messages, primaryErr := read(file.Path)
	if primaryErr == nil {
		return messages, nil
	}
	if !errors.Is(primaryErr, os.ErrNotExist) && !errors.Is(primaryErr, ErrCorrupt) {
		return nil, primaryErr
	}
	messages, temporaryErr := read(file.Path + ".tmp")
	if temporaryErr == nil {
		if err := file.Save(messages); err != nil {
			return nil, fmt.Errorf("recover session: %w", err)
		}
		return messages, nil
	}
	if !errors.Is(temporaryErr, os.ErrNotExist) && !errors.Is(temporaryErr, ErrCorrupt) {
		return nil, temporaryErr
	}
	if errors.Is(primaryErr, os.ErrNotExist) && errors.Is(temporaryErr, os.ErrNotExist) {
		return nil, nil
	}
	corrupt := file
	if errors.Is(primaryErr, os.ErrNotExist) {
		corrupt.Path += ".tmp"
	}
	backup, err := corrupt.Backup()
	if err != nil {
		return nil, fmt.Errorf("back up corrupt session: %w", err)
	}
	return nil, fmt.Errorf("%w; backed up to %s", ErrCorrupt, backup)
}

func (file File) Save(messages []llm.Message) error {
	data, err := json.MarshalIndent(messages, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(file.Path), 0o755); err != nil {
		return err
	}
	temporary := file.Path + ".tmp"
	if err := os.WriteFile(temporary, data, 0o644); err != nil {
		return err
	}
	if err := os.Rename(temporary, file.Path); err != nil {
		return errors.Join(err, os.Remove(temporary))
	}
	if err := touchMetadata(file.Path, time.Now().UTC()); err != nil {
		return fmt.Errorf("update session metadata: %w", err)
	}
	return nil
}

func touchMetadata(path string, updatedAt time.Time) error {
	metadataFile := metadataPath(path)
	data, err := os.ReadFile(metadataFile)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var value metadata
	if err := json.Unmarshal(data, &value); err != nil {
		return err
	}
	if value.CreatedAt.IsZero() {
		value.CreatedAt = updatedAt
	}
	value.UpdatedAt = updatedAt
	return writeMetadata(path, value.CreatedAt, value.UpdatedAt)
}

func (file File) Backup() (string, error) {
	if _, err := os.Stat(file.Path); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", nil
		}
		return "", err
	}
	backup, err := os.CreateTemp(filepath.Dir(file.Path), filepath.Base(file.Path)+".*.backup")
	if err != nil {
		return "", err
	}
	if err := backup.Close(); err != nil {
		return "", errors.Join(err, os.Remove(backup.Name()))
	}
	if err := os.Rename(file.Path, backup.Name()); err != nil {
		return "", errors.Join(err, os.Remove(backup.Name()))
	}
	return backup.Name(), nil
}

func read(path string) ([]llm.Message, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var messages []llm.Message
	if err := json.Unmarshal(data, &messages); err != nil {
		return nil, fmt.Errorf("%w: %s: %v", ErrCorrupt, path, err)
	}
	return messages, nil
}
