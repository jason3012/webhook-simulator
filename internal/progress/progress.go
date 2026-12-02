package progress

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
)

const SchemaVersion = 1

type File struct {
	SchemaVersion int      `json:"schema_version"`
	Completed     []string `json:"completed"`
}

func Load(path string) (File, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return File{SchemaVersion: SchemaVersion}, nil
	}
	if err != nil {
		return File{}, err
	}
	var progress File
	if err := json.Unmarshal(data, &progress); err != nil {
		return File{}, err
	}
	if progress.SchemaVersion != SchemaVersion {
		return File{}, errors.New("unsupported progress schema")
	}
	return progress, nil
}

func MarkComplete(path, incident string) error {
	progress, err := Load(path)
	if err != nil {
		return err
	}
	seen := false
	for _, completed := range progress.Completed {
		seen = seen || completed == incident
	}
	if !seen {
		progress.Completed = append(progress.Completed, incident)
		sort.Strings(progress.Completed)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	temporary, err := os.CreateTemp(filepath.Dir(path), ".hookshift-progress-")
	if err != nil {
		return err
	}
	temporaryPath := temporary.Name()
	defer os.Remove(temporaryPath)
	encoder := json.NewEncoder(temporary)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(progress); err != nil {
		temporary.Close()
		return err
	}
	if err := temporary.Sync(); err != nil {
		temporary.Close()
		return err
	}
	if err := temporary.Close(); err != nil {
		return err
	}
	return os.Rename(temporaryPath, path)
}
