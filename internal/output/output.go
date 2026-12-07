package output

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/UnitVectorY-Labs/gowebshot/internal/config"
)

func expandHomeDir(dir string) (string, error) {
	if dir == "~" || strings.HasPrefix(dir, "~/") || strings.HasPrefix(dir, `~\`) {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("resolving home directory: %w", err)
		}
		if dir == "~" {
			return home, nil
		}
		return filepath.Join(home, dir[2:]), nil
	}
	return dir, nil
}

// ResolvePath determines the final output file path, creating directories as
// needed and appending numeric suffixes to avoid overwriting existing files.
func ResolvePath(dir, filename string) (string, error) {
	dir = strings.TrimSpace(dir)
	filename = strings.TrimSpace(filename)

	if err := config.ValidateFilename(filename); err != nil {
		return "", err
	}

	if dir == "" {
		cwd, err := os.Getwd()
		if err != nil {
			return "", fmt.Errorf("getting current working directory: %w", err)
		}
		dir = cwd
	} else {
		var err error
		dir, err = expandHomeDir(dir)
		if err != nil {
			return "", err
		}
	}

	ext := filepath.Ext(filename)
	if ext == "" {
		filename += ".png"
		ext = ".png"
	}

	if err := os.MkdirAll(dir, 0755); err != nil {
		return "", fmt.Errorf("creating output directory: %w", err)
	}

	path := filepath.Join(dir, filename)
	_, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		return path, nil
	}
	if err != nil {
		return "", fmt.Errorf("checking output path: %w", err)
	}

	base := strings.TrimSuffix(filename, ext)
	for i := 2; ; i++ {
		candidate := filepath.Join(dir, fmt.Sprintf("%s%d%s", base, i, ext))
		_, err := os.Stat(candidate)
		if errors.Is(err, os.ErrNotExist) {
			return candidate, nil
		}
		if err != nil {
			return "", fmt.Errorf("checking output path: %w", err)
		}
	}
}

// WriteFile writes data to path with 0644 permissions.
func WriteFile(path string, data []byte) error {
	return os.WriteFile(path, data, 0644)
}
