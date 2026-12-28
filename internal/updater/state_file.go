package updater

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"
)

// StateRepository persists cached update state.
type StateRepository interface {
	Load() State
	Save(State) error
}

// FileStateRepository persists cached update state as JSON.
type FileStateRepository struct {
	Path string
}

// NewFileStateRepository creates a JSON-backed update state repository.
func NewFileStateRepository(path string) FileStateRepository {
	return FileStateRepository{Path: path}
}

type updateSelfFile struct {
	ReleaseVerified bool   `json:"releaseVerified"`
	Current         string `json:"current"`
	Available       bool   `json:"available"`
	Version         string `json:"version,omitempty"`
	ReleaseURL      string `json:"releaseUrl,omitempty"`
	Notes           string `json:"notes,omitempty"`
	PublishedAt     string `json:"publishedAt,omitempty"`
	AssetName       string `json:"assetName,omitempty"`
}

type updateStateFile struct {
	LastCheck time.Time      `json:"lastCheck"`
	Self      updateSelfFile `json:"self"`
	LastError string         `json:"lastError,omitempty"`
}

// Load reads the cached state; a missing or invalid file is empty state.
func (r FileStateRepository) Load() State {
	blob, err := os.ReadFile(r.Path)
	if err != nil {
		return State{}
	}
	var file updateStateFile
	if err := json.Unmarshal(blob, &file); err != nil {
		return State{}
	}

	return State{
		LastCheck: file.LastCheck,
		LastError: file.LastError,
		Self: SelfStatus{
			ReleaseVerified: file.Self.ReleaseVerified,
			Current:         file.Self.Current,
			Available:       file.Self.Available,
			Version:         file.Self.Version,
			ReleaseURL:      file.Self.ReleaseURL,
			Notes:           file.Self.Notes,
			PublishedAt:     file.Self.PublishedAt,
			AssetName:       file.Self.AssetName,
		},
	}
}

// Save writes the state atomically.
func (r FileStateRepository) Save(state State) error {
	file := updateStateFile{
		LastCheck: state.LastCheck,
		LastError: state.LastError,
		Self: updateSelfFile{
			ReleaseVerified: state.Self.ReleaseVerified,
			Current:         state.Self.Current,
			Available:       state.Self.Available,
			Version:         state.Self.Version,
			ReleaseURL:      state.Self.ReleaseURL,
			Notes:           state.Self.Notes,
			PublishedAt:     state.Self.PublishedAt,
			AssetName:       state.Self.AssetName,
		},
	}
	blob, err := json.MarshalIndent(file, "", "  ")
	if err != nil {
		return err
	}
	blob = append(blob, '\n')

	if err := os.MkdirAll(filepath.Dir(r.Path), 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(r.Path), ".updates-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	//nolint:errcheck // best-effort cleanup of a temporary file
	defer func() { _ = os.Remove(tmpName) }()
	if err := tmp.Chmod(0o600); err != nil {
		//nolint:errcheck // already handling a write failure
		_ = tmp.Close()

		return err
	}
	if _, err := tmp.Write(blob); err != nil {
		//nolint:errcheck // already handling a write failure
		_ = tmp.Close()

		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}

	return os.Rename(tmpName, r.Path)
}
