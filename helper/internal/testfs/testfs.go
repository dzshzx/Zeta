// Package testfs 放测试共用的文件布置辅助，只依赖标准库，产品包的单元测试与契约测试都能用。
package testfs

import (
	"os"
	"path/filepath"
	"testing"
)

// PinProjectRoot 建好 dir 并在里面放一个空的 .git 目录，把它钉成项目根。Claude Code、Codex、Antigravity 与配置读取都从工作目录
// 往上找第一个 .git；不钉的话会越出测试目录，临时目录上层残留的 .git（例如 /tmp/.git）就会被当成项目根，改变项目键与项目级配置的位置。
func PinProjectRoot(t testing.TB, dir string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(dir, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
}
