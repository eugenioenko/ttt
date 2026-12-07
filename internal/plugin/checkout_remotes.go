package plugin

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/url"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
)

func stagedRemoteConfig(ctx context.Context, stage, live string) ([]string, error) {
	live, err := filepath.Abs(live)
	if err != nil {
		return nil, err
	}
	head, err := remoteGitOutput(ctx, "-C", live, "branch", "--show-current")
	if err != nil {
		return nil, err
	}
	branch := regexp.QuoteMeta(strings.TrimRight(string(head), "\r\n"))
	selection := `^(branch\.` + branch + `\.(remote|merge|rebase|mergeoptions)|remote\..*\.(fetch|skipfetchall|skipdefaultupdate)|fetch\.all|pull\.(rebase|ff))$`
	settings := func(dir string, config []string) ([]byte, error) {
		args := append([]string{"-C", dir}, config...)
		out, err := remoteGitOutput(ctx, append(args, "config", "--null", "--get-regexp", selection)...)
		if e, ok := errors.AsType[*exec.ExitError](err); ok && e.ExitCode() == 1 {
			return nil, nil // The checkout has no configured upstream or fetch refspecs.
		}
		return out, err
	}
	liveSettings, err := settings(live, nil)
	if err != nil {
		return nil, err
	}
	names, err := remoteGitOutput(ctx, "-C", live, "remote")
	if err != nil {
		return nil, err
	}
	effectiveURL := func(dir, name string, config []string) (string, error) {
		args := append([]string{"-C", dir}, config...)
		out, err := remoteGitOutput(ctx, append(args, "remote", "get-url", "--", name)...)
		return strings.TrimRight(string(out), "\r\n"), err
	}
	var config, legacy []string
	expected := make(map[string]string)
	for line := range strings.Lines(string(names)) {
		name := strings.TrimRight(line, "\r\n")
		address, err := effectiveURL(live, name, nil)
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
		got, err := effectiveURL(stage, name, config)
		if err != nil {
			return nil, err
		}
		if got != fileURL {
			// Older Git keeps the original URL after an empty value.
			legacy = append(legacy, "-c", rewrite+address)
		}
	}
	config = append(config, legacy...)
	stageSettings, err := settings(stage, config)
	if err != nil {
		return nil, err
	}
	if !bytes.Equal(liveSettings, stageSettings) {
		return nil, fmt.Errorf("the installed Git upstream configuration differs in the staged checkout")
	}
	args := append([]string{"-C", stage}, config...)
	stageNames, err := remoteGitOutput(ctx, append(args, "remote")...)
	if err != nil {
		return nil, err
	}
	if !bytes.Equal(names, stageNames) {
		return nil, fmt.Errorf("the installed Git remotes differ in the staged checkout")
	}
	// Conditional Git configuration and prefix rewrites can also affect absolute URLs.
	for name, want := range expected {
		got, err := effectiveURL(stage, name, config)
		if err != nil {
			return nil, err
		}
		if got != want {
			return nil, fmt.Errorf("cannot preserve Git remote %q in the staged checkout", name)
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
