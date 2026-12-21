package plugin

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/eugenioenko/ttt/v2/internal/i18n"
)

const DefaultRegistryURL = "https://raw.githubusercontent.com/eugenioenko/ttt/main/community-plugins.json"

const maintainedOwner = "github.com/eugenioenko/"

// IsMaintained reports whether repo needs no community notice. The owner must be
// followed by a single repo name: anything with a further "/" could climb out of
// the owner with "..".
func IsMaintained(repo string, entries []RemoteRegistryEntry) bool {
	key := normalizeRepo(repo)
	if key == "" {
		return false
	}
	if name, ok := strings.CutPrefix(key, maintainedOwner); ok && name != "" && name != ".." && !strings.Contains(name, "/") {
		return true
	}
	for _, e := range entries {
		if e.Community != nil && !*e.Community && normalizeRepo(e.Repo) == key {
			return true
		}
	}
	return false
}

func normalizeRepo(repo string) string {
	repo = strings.ToLower(strings.TrimSpace(repo))
	repo = strings.TrimPrefix(repo, "https://")
	repo = strings.TrimPrefix(repo, "www.")
	return strings.TrimSuffix(strings.TrimRight(repo, "/"), ".git")
}

type RemoteRegistryEntry struct {
	Name        string   `json:"name"`
	DisplayName string   `json:"displayName,omitempty"`
	Repo        string   `json:"repo"`
	Description string   `json:"description"`
	Author      string   `json:"author"`
	Version     string   `json:"version,omitempty"`
	Tags        []string `json:"tags,omitempty"`
	Path        string   `json:"path,omitempty"`
	Featured    bool     `json:"featured,omitempty"`
	Community   *bool    `json:"community,omitempty"`
}

// Title is the human-facing name shown in the registry UI: DisplayName when the
// entry provides one, otherwise the unique Name identifier.
func (e RemoteRegistryEntry) Title() string {
	if e.DisplayName != "" {
		return e.DisplayName
	}
	return e.Name
}

func (e RemoteRegistryEntry) IsLanguagePack() bool {
	return slices.Contains(e.Tags, "language-pack")
}

func (e RemoteRegistryEntry) LanguagePack() (locale, nativeName string, ok bool) {
	if !e.IsLanguagePack() {
		return "", "", false
	}
	for _, tag := range e.Tags {
		if tag == "language-pack" || tag == "i18n" || tag == "" {
			continue
		}
		locale, err := i18n.NormalizeLocale(tag)
		if err == nil && locale != "en" {
			name := strings.TrimSuffix(e.DisplayName, " Language Pack")
			if name == "" {
				name = locale
			}
			return locale, name, true
		}
	}
	return "", "", false
}

func FetchRemoteRegistry(url string) ([]RemoteRegistryEntry, error) {
	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Get(url)
	if err != nil {
		return nil, fmt.Errorf("fetch registry: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("registry returned status %d", resp.StatusCode)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("read registry: %w", err)
	}

	var entries []RemoteRegistryEntry
	if err := json.Unmarshal(body, &entries); err != nil {
		return nil, fmt.Errorf("parse registry: %w", err)
	}

	return entries, nil
}
