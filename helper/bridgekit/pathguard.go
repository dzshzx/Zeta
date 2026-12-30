package bridgekit

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
)

const maxSymlinkHops = 40

// WithinRoot 严格判断绝对路径 target（含软链与尚未创建的多级路径）是否位于绝对路径 root 内（等于 root 或在其子目录中）。
// 空路径、相对路径、包含空字节或解析失败时一律 fail-closed 返回 false。
func WithinRoot(root, target string) bool {
	if root == "" || target == "" || strings.ContainsRune(root, 0) || strings.ContainsRune(target, 0) {
		return false
	}
	if !filepath.IsAbs(root) || !filepath.IsAbs(target) {
		return false
	}
	realRoot, err := resolveRealPath(root, 0)
	if err != nil {
		return false
	}
	realTarget, err := resolveRealPath(target, 0)
	if err != nil {
		return false
	}
	return isPathWithin(realRoot, realTarget)
}

// ResolveWithinRoot 将可能是相对路径或 ~/ 开头的 target 按 cwd（空时回退 root）解析为绝对路径，
// 再经 WithinRoot 严格校验真实路径是否落在 root 内。
func ResolveWithinRoot(root, cwd, target string) bool {
	if root == "" || strings.ContainsRune(root, 0) || strings.ContainsRune(target, 0) {
		return false
	}
	target = strings.TrimSpace(target)
	if target == "" || !filepath.IsAbs(root) {
		return false
	}
	if target == "~" || strings.HasPrefix(target, "~/") {
		home, err := os.UserHomeDir()
		if err != nil || home == "" {
			return false
		}
		if target == "~" {
			target = home
		} else {
			target = filepath.Join(home, target[2:])
		}
	}
	if !filepath.IsAbs(target) {
		base := strings.TrimSpace(cwd)
		if base == "" {
			base = root
		}
		if !filepath.IsAbs(base) {
			return false
		}
		target = filepath.Join(base, target)
	}
	return WithinRoot(root, target)
}

// resolveRealPath 对路径做 filepath.Clean 后尽量解析符号链接：
//   - 路径已存在且可达：直接返回 filepath.EvalSymlinks 结果。
//   - 路径或其后缀尚不存在：沿着最深存在祖先目录做 EvalSymlinks 再拼回后半段；
//     若中间命中悬空符号链接（dangling symlink），按 Readlink 目标继续递归解析，防止逃逸。
func resolveRealPath(p string, depth int) (string, error) {
	if depth > maxSymlinkHops {
		return "", errors.New("too many levels of symbolic links")
	}
	clean := filepath.Clean(p)
	if resolved, err := filepath.EvalSymlinks(clean); err == nil {
		return filepath.Clean(resolved), nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", err
	}

	var tail []string
	cur := clean
	for {
		// 悬空软链本身在 Lstat 下存在，必须展开其目标后再拼回后半段校验，避免误判在 root 内。
		if fi, lerr := os.Lstat(cur); lerr == nil && fi.Mode()&os.ModeSymlink != 0 {
			linkTarget, rerr := os.Readlink(cur)
			if rerr != nil {
				return "", rerr
			}
			if !filepath.IsAbs(linkTarget) {
				linkTarget = filepath.Join(filepath.Dir(cur), linkTarget)
			}
			next := linkTarget
			for i := len(tail) - 1; i >= 0; i-- {
				next = filepath.Join(next, tail[i])
			}
			return resolveRealPath(next, depth+1)
		}

		parent := filepath.Dir(cur)
		if parent == cur {
			return "", os.ErrNotExist
		}
		tail = append(tail, filepath.Base(cur))
		cur = parent
		resolved, err := filepath.EvalSymlinks(cur)
		if err == nil {
			out := filepath.Clean(resolved)
			for i := len(tail) - 1; i >= 0; i-- {
				out = filepath.Join(out, tail[i])
			}
			return filepath.Clean(out), nil
		}
		if !errors.Is(err, os.ErrNotExist) {
			return "", err
		}
	}
}

func isPathWithin(base, p string) bool {
	if p == base {
		return true
	}
	sep := string(filepath.Separator)
	if strings.HasSuffix(base, sep) {
		return strings.HasPrefix(p, base)
	}
	return strings.HasPrefix(p, base+sep)
}
