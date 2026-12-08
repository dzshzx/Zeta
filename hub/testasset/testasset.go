// Package testasset 为端到端测试提供按需从磁盘读取 zeta-helper 二进制资产的能力。
// 本包仅依赖标准库，不导入 hub/host 或 hub/assets/helperbin，避免测试包在编译期依赖 //go:embed 而击穿测试缓存。
package testasset

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sync"
)

type cachedAsset struct {
	once sync.Once
	data []byte
	err  error
}

var (
	repoRootOnce sync.Once
	repoRootDir  string
	repoRootErr  error
	assetCache   sync.Map // string -> *cachedAsset
)

// ReadHelperAsset 从仓根 hub/assets/helperbin/gen/<name> 读取只读字节切片，并在进程内按名称缓存。
// 首次读取经 os.ReadFile 读盘，Go 测试缓存会自动追踪该模块内文件。
func ReadHelperAsset(name string) ([]byte, error) {
	v, _ := assetCache.LoadOrStore(name, &cachedAsset{})
	entry := v.(*cachedAsset)
	entry.once.Do(func() {
		root, err := findRepoRoot()
		if err != nil {
			entry.err = err
			return
		}
		full := filepath.Join(root, "hub", "assets", "helperbin", "gen", filepath.FromSlash(name))
		data, err := os.ReadFile(full)
		if err != nil {
			entry.err = fmt.Errorf("testasset: read %s: %w (run hub/scripts/assets.sh)", name, err)
			return
		}
		entry.data = data
	})
	return entry.data, entry.err
}

func findRepoRoot() (string, error) {
	repoRootOnce.Do(func() {
		if dir, err := os.Getwd(); err == nil {
			if root, ok := searchGoModUp(dir); ok {
				repoRootDir = root
				return
			}
		}
		if _, file, _, ok := runtime.Caller(0); ok {
			if root, ok := searchGoModUp(filepath.Dir(file)); ok {
				repoRootDir = root
				return
			}
		}
		repoRootErr = fmt.Errorf("testasset: go.mod not found above working directory")
	})
	return repoRootDir, repoRootErr
}

func searchGoModUp(dir string) (string, bool) {
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir, true
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", false
		}
		dir = parent
	}
}
