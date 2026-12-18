package update

import (
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"slices"
	"strings"
)

type Kind int

const (
	Binary Kind = iota
	Homebrew
	Scoop
	GoInstall
	Nix
	Debian
	Dev
)

type Method struct {
	Kind Kind
	Path string
}

func DetectMethod(exePath string, info *debug.BuildInfo) Method {
	if resolved, err := filepath.EvalSymlinks(exePath); err == nil {
		exePath = resolved
	}
	return detectResolvedMethod(exePath, info, "/var/lib/dpkg/info/ttt.list")
}

func detectResolvedMethod(exePath string, info *debug.BuildInfo, debianList string) Method {
	m := Method{Path: exePath}
	// A manually installed binary can also live in /usr/bin.
	if exePath == "/usr/bin/ttt" {
		files, err := os.ReadFile(debianList)
		if err == nil && slices.Contains(strings.Split(string(files), "\n"), exePath) {
			m.Kind = Debian
			return m
		}
	}
	path := strings.ReplaceAll(exePath, `\`, "/")
	switch {
	case strings.HasPrefix(path, "/nix/store/"):
		m.Kind = Nix
	case strings.Contains(path, "/Cellar/"), strings.Contains(path, "/linuxbrew/"):
		m.Kind = Homebrew
	case strings.Contains(strings.ToLower(path), "/scoop/apps/"):
		m.Kind = Scoop
	case info != nil && info.Main.Version != "" && info.Main.Version != "(devel)":
		bins := []string{os.Getenv("GOBIN")}
		gopath := os.Getenv("GOPATH")
		if gopath == "" {
			if home, err := os.UserHomeDir(); err == nil {
				gopath = filepath.Join(home, "go")
			}
		}
		for _, root := range filepath.SplitList(gopath) {
			bins = append(bins, filepath.Join(root, "bin"))
		}
		for _, bin := range bins {
			if bin == "" {
				continue
			}
			if resolved, err := filepath.EvalSymlinks(bin); err == nil {
				bin = resolved
			}
			dir := filepath.Clean(filepath.Dir(exePath))
			bin = filepath.Clean(bin)
			if dir == bin || runtime.GOOS == "windows" && strings.EqualFold(dir, bin) {
				m.Kind = GoInstall
				break
			}
		}
	}
	return m
}

func CurrentMethod(version string) (Method, error) {
	if IsDevelopmentVersion(version) {
		return Method{Kind: Dev}, nil
	}
	exe, err := os.Executable()
	if err != nil {
		return Method{}, err
	}
	exe, err = filepath.EvalSymlinks(exe)
	if err != nil {
		return Method{}, err
	}
	info, _ := debug.ReadBuildInfo()
	return DetectMethod(exe, info), nil
}
