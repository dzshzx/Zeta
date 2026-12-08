// Package assets 是客户端随包分发且变动频率较低的资源：排公式的 RaTeX（ratex/ratex.wasm 和 ratex/fonts/ 下的 KaTeX 字体，见 mathtex），
// 以及关于页列的开源许可全文 licenses/；频繁随 helper/ 变动的 zeta-helper 二进制独立在 hub/assets/helperbin。
//
// 默认构建（桌面版与 iOS 版）经 //go:embed gen 编进二进制（assets_embed.go）；
// 使用 -tags no_embed_assets 构建（Android 子进程 zeta-hub）时不嵌入 gen/，由运行期通过 SetExternalDir 或 SetFile 注入外部路径（同时覆盖 assets 与 helperbin）。
package assets

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
)

var (
	extMu    sync.RWMutex
	extDir   string
	extFiles map[string]string
)

// SetExternalDir 设置外部资产根目录（如 APK 解压目录）；设置后 Read 会优先从该目录读取，再回退到内嵌资源（如有）。
func SetExternalDir(dir string) {
	extMu.Lock()
	extDir = strings.TrimSpace(dir)
	extMu.Unlock()
}

// SetFile 为单个资产逻辑名（如 "zeta-helper/linux-arm64"）指定外部绝对路径；path 为空时删除映射。
func SetFile(name, filePath string) {
	clean, ok := cleanName(name)
	if !ok {
		return
	}
	extMu.Lock()
	if filePath == "" {
		delete(extFiles, clean)
	} else {
		if extFiles == nil {
			extFiles = map[string]string{}
		}
		extFiles[clean] = filePath
	}
	extMu.Unlock()
}

// ResetExternal 清空通过 SetExternalDir 与 SetFile 注入的外部资产配置（测试用）。
func ResetExternal() {
	extMu.Lock()
	extDir = ""
	extFiles = nil
	extMu.Unlock()
}

// ReadWith 按与 Read 相同的外部路径覆盖顺序查找 name，未命中外部覆盖时回退调用 fallback(cleanName)。
// 供独立内嵌子包（如 hub/assets/helperbin）复用统一的外部目录与单文件覆盖配置。
func ReadWith(name string, fallback func(string) ([]byte, error)) ([]byte, error) {
	clean, ok := cleanName(name)
	if !ok {
		return nil, fmt.Errorf("assets: 非法路径 %q", name)
	}
	if data, found, err := readExternal(clean); found {
		return data, err
	}
	return fallback(clean)
}

// Read 读一样东西，name 是 gen 下的相对路径，比如 "licenses/Zeta" 或 "ratex/ratex.wasm"。
// 优先查找 SetFile 显式映射的文件，其次查找 SetExternalDir 目录下的同名相对路径，最后回退到内嵌资源（若当前构建包含内嵌资源）。
func Read(name string) ([]byte, error) {
	return ReadWith(name, readFallback)
}

func cleanName(name string) (string, bool) {
	if name == "" || strings.Contains(name, "\\") {
		return "", false
	}
	clean := path.Clean("/" + name)
	clean = strings.TrimPrefix(clean, "/")
	if clean == "" || clean == "." || strings.HasPrefix(name, "/") {
		return "", false
	}
	for _, part := range strings.Split(name, "/") {
		if part == ".." {
			return "", false
		}
	}
	return clean, true
}

func readExternal(clean string) ([]byte, bool, error) {
	extMu.RLock()
	mapped := extFiles[clean]
	dir := extDir
	extMu.RUnlock()

	if mapped != "" {
		data, err := os.ReadFile(mapped)
		return data, true, err
	}
	if dir != "" {
		full := filepath.Join(dir, filepath.FromSlash(clean))
		data, err := os.ReadFile(full)
		if err == nil {
			return data, true, nil
		}
		if !os.IsNotExist(err) || !IsEmbedded() {
			return nil, true, err
		}
	}
	return nil, false, nil
}
