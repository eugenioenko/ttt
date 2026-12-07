package plugin

import (
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// An empty dst verifies the live tree against the snapshot taken before Git ran.
func snapshotPluginCheckout(ctx context.Context, src, dst string, ownIndexLock os.FileInfo) ([sha256.Size]byte, error) {
	var digest [sha256.Size]byte
	info, err := os.Lstat(src)
	if err != nil {
		return digest, err
	}
	if info.Mode().Type() != os.ModeDir {
		return digest, fmt.Errorf("update this linked plugin checkout with Git directly")
	}
	root, err := os.OpenRoot(src)
	if err != nil {
		return digest, err
	}
	defer func() { _ = root.Close() }()
	gitDir, err := root.Lstat(".git")
	if err != nil {
		return digest, err
	}
	if gitDir.Mode().Type() != os.ModeDir {
		return digest, fmt.Errorf("update this linked Git worktree with Git directly")
	}

	hash := sha256.New()
	var visit func(string) error
	visit = func(name string) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		info, err := root.Lstat(name)
		if err != nil {
			return err
		}
		rel := filepath.ToSlash(name)
		if rel == ".git/index.lock" && ownIndexLock != nil && os.SameFile(info, ownIndexLock) {
			return nil
		}
		if err := checkSnapshotPath(rel, info.Mode()); err != nil {
			return err
		}
		_, _ = fmt.Fprintf(hash, "%s\x00%o\x00", rel, info.Mode())
		var target string
		if dst != "" {
			target = filepath.Join(dst, name)
		}
		switch info.Mode().Type() {
		case os.ModeDir:
			if target != "" && name != "." {
				if err := os.Mkdir(target, 0700); err != nil {
					return err
				}
			}
			children, err := fs.ReadDir(root.FS(), rel)
			if err != nil {
				return err
			}
			for _, child := range children {
				if err := visit(filepath.Join(name, child.Name())); err != nil {
					return err
				}
			}
		case os.ModeSymlink:
			link, err := root.Readlink(name)
			if err != nil {
				return err
			}
			_, _ = fmt.Fprintf(hash, "%s\x00", link)
			if target != "" {
				return os.Symlink(link, target)
			}
			return nil
		case 0:
			content := sha256.New()
			if err := snapshotCheckoutFile(ctx, root, name, info, target, content); err != nil {
				return err
			}
			_, _ = hash.Write(content.Sum(nil))
		default:
			return fmt.Errorf("update this plugin with Git directly because %s has an unsupported file type", rel)
		}
		if target != "" {
			if err := os.Chtimes(target, info.ModTime(), info.ModTime()); err != nil {
				return err
			}
			return os.Chmod(target, info.Mode())
		}
		return nil
	}
	if err := visit("."); err != nil {
		return digest, err
	}
	copy(digest[:], hash.Sum(nil))
	return digest, nil
}

func checkSnapshotPath(rel string, mode fs.FileMode) error {
	path := strings.ToLower(rel)
	if strings.HasSuffix(path, "/.git") {
		return fmt.Errorf("update this plugin with nested Git worktrees directly")
	}
	if !strings.HasPrefix(path, ".git/") {
		return nil
	}
	if strings.HasSuffix(path, ".lock") {
		return fmt.Errorf("Git is busy at %s. Retry after the other operation finishes", rel)
	}
	switch path {
	case ".git/gitdir", ".git/commondir", ".git/worktrees", ".git/objects/info/alternates", ".git/objects/info/http-alternates":
		return fmt.Errorf("update this plugin with shared Git storage directly")
	}
	if mode&os.ModeSymlink != 0 {
		return fmt.Errorf("update this plugin with Git directly because %s is linked", rel)
	}
	return nil
}

func snapshotCheckoutFile(ctx context.Context, root *os.Root, name string, info os.FileInfo, target string, output io.Writer) error {
	in, err := root.Open(name)
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()
	opened, err := in.Stat()
	if err != nil {
		return err
	}
	if !os.SameFile(info, opened) {
		return fmt.Errorf("plugin file changed during update: %s", name)
	}
	if target == "" {
		_, err = io.Copy(output, checkoutReader{ctx, in})
		return err
	}
	out, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	_, err = io.Copy(io.MultiWriter(out, output), checkoutReader{ctx, in})
	closeErr := out.Close()
	if err != nil {
		return err
	}
	return closeErr
}

type checkoutReader struct {
	ctx context.Context
	io.Reader
}

func (r checkoutReader) Read(buf []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.Reader.Read(buf)
}
