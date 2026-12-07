package plugin

import (
	"context"
	"net/url"
	"path/filepath"
	"strings"
)

func stagedRemoteConfig(ctx context.Context, stage, live string) ([]string, error) {
	live, err := filepath.Abs(live)
	if err != nil {
		return nil, err
	}
	names, err := remoteGitOutput(ctx, "-C", stage, "remote")
	if err != nil {
		return nil, err
	}
	var config []string
	for line := range strings.Lines(string(names)) {
		name := strings.TrimRight(line, "\r\n")
		out, err := remoteGitOutput(ctx, "-C", stage, "remote", "get-url", "--", name)
		if err != nil {
			return nil, err
		}
		address := strings.TrimRight(string(out), "\r\n")
		if !relativeGitRemote(address) {
			continue
		}
		path := filepath.ToSlash(live) + "/" + filepath.ToSlash(address)
		key := "remote." + name + ".url="
		// Older Git appends remote URLs even after an empty value, so rewrite the original as well.
		rewrite := (&url.URL{Scheme: "file", Path: "/" + strings.TrimPrefix(path, "/")}).String()
		rewrite = strings.ReplaceAll(rewrite, "=", "%3D") // A -c key ends at the first '='.
		config = append(config, "-c", "url."+rewrite+".insteadOf="+address, "-c", key, "-c", key+path)
	}
	return config, nil
}

func relativeGitRemote(address string) bool {
	path := filepath.ToSlash(address)
	if path == "" || strings.HasPrefix(path, "/") || strings.HasPrefix(path, "~") || filepath.VolumeName(address) != "" {
		return false
	}
	// Git treats a colon before the first slash as an scp or transport prefix.
	component, _, _ := strings.Cut(path, "/")
	return !strings.Contains(component, ":")
}
