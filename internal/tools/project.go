package tools

import (
	"io/fs"
	"os"
	"path/filepath"
)

// The interactive CLI keeps its existing host paths. For run, convert even
// absolute project paths to relative names and let os.Root resolve symlinks.
func (c *ctx) readPath(path string) (string, error) {
	if c.readRoot == nil {
		return path, nil
	}
	if filepath.IsAbs(path) {
		rel, err := filepath.Rel(c.root, path)
		if err != nil {
			return "", err
		}
		path = rel
	}
	if !filepath.IsLocal(path) {
		return "", &os.PathError{Op: "read", Path: path, Err: fs.ErrPermission}
	}
	return filepath.Clean(path), nil
}

func (c *ctx) readFile(path string) ([]byte, error) {
	if c.readRoot == nil {
		return os.ReadFile(path)
	}
	info, err := c.readRoot.Stat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, &os.PathError{Op: "read", Path: path, Err: fs.ErrInvalid}
	}
	return c.readRoot.ReadFile(path)
}

func (c *ctx) stat(path string) (fs.FileInfo, error) {
	if c.readRoot == nil {
		return os.Stat(path)
	}
	return c.readRoot.Stat(path)
}

func (c *ctx) walkDir(path string, visit fs.WalkDirFunc) error {
	if c.readRoot == nil {
		return filepath.WalkDir(path, visit)
	}
	return fs.WalkDir(c.readRoot.FS(), filepath.ToSlash(path), visit)
}
