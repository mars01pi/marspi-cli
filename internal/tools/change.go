package tools

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/mars/marspi-cli/internal/i18n"
)

// fileChange is the exact before/after pair used for approval and execution.
type fileChange struct {
	path          string
	before, after string
	info          os.FileInfo // parent directory for creation, existing file otherwise
	create        bool
	digest        [sha256.Size]byte
}

func prepareChange(root, name string, args map[string]any, review bool) (fileChange, error) {
	path, ok := argStr(args, "path")
	if !ok || path == "" || os.IsPathSeparator(path[len(path)-1]) {
		return fileChange{}, errors.New("expected a file path")
	}
	// Use the same cleaned path for validation, reading and writing.
	path = filepath.Clean(path)
	if msg := validateFilePath(root, path); msg != "" {
		return fileChange{}, errors.New(msg)
	}
	change := fileChange{path: path}
	info, err := os.Stat(path)
	if err == nil {
		if !info.Mode().IsRegular() {
			return fileChange{}, errors.New("expected a regular file")
		}
		change.info = info
		if review || name == "edit" {
			if err := change.readBefore(name == "write"); err != nil {
				return fileChange{}, err
			}
		}
	} else {
		if name != "write" || !os.IsNotExist(err) {
			return fileChange{}, err
		}
		if _, err := os.Lstat(path); !os.IsNotExist(err) {
			return fileChange{}, errors.New("invalid file target")
		}
		parent, err := os.Stat(filepath.Dir(path))
		if err != nil {
			return fileChange{}, err
		}
		change.info, change.create = parent, true
	}
	if name == "write" {
		content, ok := argStr(args, "content")
		if !ok {
			return fileChange{}, errors.New("expected content")
		}
		change.after = content
		return change, nil
	}
	old, ok := argStr(args, "old")
	replacement, hasNew := argStr(args, "new")
	if !ok || !hasNew {
		return fileChange{}, errors.New("expected old and new strings")
	}
	count := strings.Count(change.before, old)
	if count == 0 {
		return fileChange{}, errors.New("old_string not found")
	}
	if count > 1 && !argBool(args, "all") {
		return fileChange{}, fmt.Errorf("old_string appears %d times, must be unique (use all=true)", count)
	}
	change.after = strings.ReplaceAll(change.before, old, replacement)
	return change, nil
}

func (c *fileChange) readBefore(overwrite bool) error {
	file, err := os.Open(c.path)
	if err != nil {
		return err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !os.SameFile(info, c.info) {
		return errors.New("file changed before reading")
	}
	// A large overwrite needs only a size and fingerprint for review.
	if overwrite && info.Size() > maxDiffBytes {
		hash := sha256.New()
		if _, err := io.Copy(hash, file); err != nil {
			return err
		}
		copy(c.digest[:], hash.Sum(nil))
		return nil
	}
	data, err := io.ReadAll(file)
	if err != nil {
		return err
	}
	c.before = string(data)
	c.digest = sha256.Sum256(data)
	return nil
}

// Core passes the same per-call map to Confirm and Run. Keep a single-use
// review on that call, never on the shared tool. No file data is stored in
// the review, and JSON arguments cannot construct a value of this Go type.
const reviewKey = "\x00marspi.fileReview"

type fileReview struct {
	path          string
	info          os.FileInfo
	before, after [sha256.Size]byte
	err           error
}

func (c *ctx) confirmChange(name string, args map[string]any, approve func(string) bool) bool {
	if approve == nil || args == nil {
		return false
	}
	delete(args, reviewKey)
	change, err := prepareChange(c.root, name, args, true)
	if err != nil {
		// Core treats false as a user denial. Return a tool failure from
		// Run instead, without ever prompting or attempting a write.
		args[reviewKey] = fileReview{err: err}
		return true
	}
	if !approve(change.prompt(c.root, name)) {
		return false
	}
	args[reviewKey] = fileReview{
		path: change.path, info: change.info,
		before: change.digest, after: sha256.Sum256([]byte(change.after)),
	}
	return true
}

func (review fileReview) matches(c fileChange) bool {
	return review.path == c.path && os.SameFile(review.info, c.info) &&
		review.before == c.digest && review.after == sha256.Sum256([]byte(c.after))
}

func (c *ctx) applyChange(runCtx context.Context, name string, args map[string]any) Result {
	review, reviewed := args[reviewKey].(fileReview)
	if reviewed {
		delete(args, reviewKey)
		if review.err != nil {
			return Fail(name + " error: " + review.err.Error())
		}
	}
	if err := runCtx.Err(); err != nil {
		return Fail(err.Error())
	}
	change, err := prepareChange(c.root, name, args, reviewed)
	if reviewed && (err != nil || !review.matches(change)) {
		return Fail(name + " error: " + i18n.T("diff.stale"))
	}
	if err != nil {
		return Fail(name + " error: " + err.Error())
	}
	// Rechecking a large file can take time after Core last checked the context.
	if err := runCtx.Err(); err != nil {
		return Fail(err.Error())
	}
	if err := change.write(); err != nil {
		return Fail(name + " error: " + err.Error())
	}
	if name == "write" {
		return OK("write " + itoa(len(change.after)) + "byte to " + change.path + " ok")
	}
	return OK("edit " + change.path + " ok")
}

func (c fileChange) write() error {
	flags := os.O_WRONLY
	if c.create {
		flags |= os.O_CREATE | os.O_EXCL
	}
	target := c.path
	if !c.create {
		resolved, err := filepath.EvalSymlinks(c.path)
		if err != nil {
			return err
		}
		target = resolved
	}
	parent, err := os.OpenRoot(filepath.Dir(target))
	if err != nil {
		return err
	}
	defer parent.Close()
	if c.create {
		current, err := parent.Stat(".")
		if err != nil || !os.SameFile(c.info, current) {
			return errors.New("directory changed before writing")
		}
	}
	file, err := parent.OpenFile(filepath.Base(target), flags, 0644)
	if err != nil {
		return err
	}
	if !c.create {
		current, err := file.Stat()
		if err != nil || !os.SameFile(c.info, current) {
			file.Close()
			return errors.New("file changed before writing")
		}
		if err := file.Truncate(0); err != nil {
			file.Close()
			return err
		}
	}
	_, err = file.WriteString(c.after)
	return errors.Join(err, file.Close())
}
