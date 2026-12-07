package plugin

import (
	"context"
	"fmt"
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
	effectiveURL := func(name string, config []string) (string, error) {
		args := append([]string{"-C", stage}, config...)
		out, err := remoteGitOutput(ctx, append(args, "remote", "get-url", "--", name)...)
		return strings.TrimRight(string(out), "\r\n"), err
	}
	var config, legacy []string
	expected := make(map[string]string)
	for line := range strings.Lines(string(names)) {
		name := strings.TrimRight(line, "\r\n")
		address, err := effectiveURL(name, nil)
		if err != nil {
			return nil, err
		}
		expected[name] = address
		if !relativeGitRemote(address) {
			continue
		}
		path := filepath.ToSlash(live) + "/" + filepath.ToSlash(address)
		key := "remote." + name + ".url="
		fileURL := (&url.URL{Scheme: "file", Path: "/" + strings.TrimPrefix(path, "/")}).String()
		fileURL = strings.ReplaceAll(fileURL, "=", "%3D") // A -c key ends at the first '='.
		// Git rewrites each URL once. An exact rewrite of a staging-only address
		// preserves the final file URL even with other path or file:// rewrites.
		alias := "ttt-stage:" + filepath.ToSlash(stage) + "/" + name
		rewrite := "url." + fileURL + ".insteadOf="
		config = append(config, "-c", rewrite+alias, "-c", key, "-c", key+alias)
		expected[name] = fileURL
		got, err := effectiveURL(name, config)
		if err != nil {
			return nil, err
		}
		if got != fileURL {
			// Older Git keeps the original URL after an empty value.
			legacy = append(legacy, "-c", rewrite+address)
		}
	}
	if len(legacy) > 0 {
		config = append(config, legacy...)
		// insteadOf is a prefix rule. Verify it also preserves unrelated remotes.
		for name, want := range expected {
			got, err := effectiveURL(name, config)
			if err != nil {
				return nil, err
			}
			if got != want {
				return nil, fmt.Errorf("cannot preserve Git remote %q in the staged checkout", name)
			}
		}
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
