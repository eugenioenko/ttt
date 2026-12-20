package symbolindex

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"

	"github.com/eugenioenko/ttt/v2/internal/filewrite"
)

const storeVersion = 3

type diskStore struct {
	Version int                   `json:"version"`
	Files   map[string]*fileEntry `json:"files"`
}

func StorePath(dir string, roots []string) string {
	sum := sha256.Sum256([]byte(strings.Join(roots, "\x00")))
	return filepath.Join(dir, "index", "symbols-"+hex.EncodeToString(sum[:])[:16]+".json")
}

func Load(path string) (*Store, error) {
	file, err := os.Open(path)
	if os.IsNotExist(err) {
		return NewStore(), nil
	}
	if err != nil {
		return NewStore(), err
	}
	defer func() { _ = file.Close() }()
	var stored diskStore
	if err := json.NewDecoder(file).Decode(&stored); err != nil {
		return NewStore(), err
	}
	if stored.Version != storeVersion || stored.Files == nil {
		return NewStore(), nil
	}
	return &Store{files: stored.Files}, nil
}

func (s *Store) Save(path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	staged, err := filewrite.Stage(path, 0600, func(file *os.File) error {
		return json.NewEncoder(file).Encode(diskStore{Version: storeVersion, Files: s.files})
	})
	if err != nil {
		return err
	}
	return staged.Commit(os.Rename)
}
