// Package agyparse 提供 Antigravity CLI（agy）配置文件的路径解析、带锁读写、MCP 扫描与工作区探测。
// 本包是纯配置解析/写入叶子包，不导入 agystore、phonehub、peerhub 或 conv，以切断循环依赖。
package agyparse

import (
	"bytes"
	"cmp"
	"encoding/json"
	"os"
	"path/filepath"

	"github.com/dzshzx/Zeta/helper/atomicfile"
	"github.com/dzshzx/Zeta/helper/filelock"
	"github.com/dzshzx/Zeta/helper/internal/fsutil"
)

// SettingsLockPath 返回家目录 home 下 Antigravity settings.json 读-改-写共享锁文件路径。
// 与 accounts/agy 的状态锁与模型目录缓存共用 ~/.local/state/zeta-agy-accounts 目录，避免在 ~/.gemini/antigravity-cli 中残留额外文件。
func SettingsLockPath(home string) string {
	return filepath.Join(cmp.Or(home, "/"), ".local", "state", "zeta-agy-accounts", "settings.lock")
}

// Dir 返回家目录 home 下 Antigravity CLI 的数据根目录 ~/.gemini/antigravity-cli。
func Dir(home string) string {
	return filepath.Join(cmp.Or(home, "/"), ".gemini", "antigravity-cli")
}

// SettingsPath 是家目录 home 下 Antigravity CLI 的 settings.json。
func SettingsPath(home string) string {
	return filepath.Join(Dir(home), "settings.json")
}

// EditSettings 读、改、写 Antigravity 的 settings.json（规则见 fsutil.EditFile）。Zeta 对这个文件的改动都经它，
// 同进程和跨进程都依次进行。
func EditSettings(home string, edit func(raw []byte, exists bool) ([]byte, error)) error {
	return fsutil.EditFile(SettingsLockPath(home), SettingsPath(home), edit)
}

// EnsureReadOnlySettings 在 ~/.gemini/antigravity-cli/<cliDirName>/settings.json 准备隔离只读配置（toolPermission=ask、
// agentMode="" 固定为 default，仅保留模型与中转字段，绝不继承全局 always-proceed 或宽松模式）；读主配置时与 EditSettings 共用同一文件锁。
func EnsureReadOnlySettings(home, cliDirName string) error {
	return filelock.WithFileLock(SettingsLockPath(home), func() error {
		origPath := SettingsPath(home)
		roPath := filepath.Join(Dir(home), cliDirName, "settings.json")
		cfg := map[string]any{
			"toolPermission": "ask",
			"agentMode":      "",
		}
		if raw, err := os.ReadFile(origPath); err == nil {
			var orig map[string]any
			if json.Unmarshal(StripUTF8BOM(raw), &orig) == nil {
				for _, k := range []string{"model", "modelProvider", "geminiApiKey", "baseUrl"} {
					if v, ok := orig[k]; ok {
						cfg[k] = v
					}
				}
			}
		}
		encoded, err := json.MarshalIndent(cfg, "", "  ")
		if err != nil {
			return err
		}
		if existing, err := os.ReadFile(roPath); err == nil && bytes.Equal(existing, encoded) {
			return nil
		}
		return atomicfile.Write(roPath, encoded, 0o600)
	})
}
