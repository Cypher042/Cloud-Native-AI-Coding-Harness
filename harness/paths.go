package harness

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

func resolveWorkspacePath(workspace, requested string, allowMissing bool) (string, error) {
	if requested == "" || filepath.IsAbs(requested) {
		return "", errors.New("path must be a non-empty relative path")
	}
	clean := filepath.Clean(requested)
	if allowMissing && clean == "." {
		return "", errors.New("file path must name a file inside the project directory")
	}
	path := filepath.Join(workspace, clean)
	relative, err := filepath.Rel(workspace, path)
	if err != nil || relative == ".." || strings.HasPrefix(relative, ".."+string(os.PathSeparator)) {
		return "", errors.New("path must stay inside the project directory")
	}

	current := workspace
	if clean != "." {
		for _, part := range strings.Split(clean, string(os.PathSeparator)) {
			current = filepath.Join(current, part)
			info, err := os.Lstat(current)
			if errors.Is(err, os.ErrNotExist) {
				if allowMissing {
					continue
				}
				return "", fmt.Errorf("path does not exist: %s", requested)
			}
			if err != nil {
				return "", fmt.Errorf("inspect path: %w", err)
			}
			if info.Mode()&os.ModeSymlink != 0 {
				return "", errors.New("symbolic links are not allowed in project paths")
			}
		}
	} else if !allowMissing {
		return workspace, nil
	}
	return path, nil
}
