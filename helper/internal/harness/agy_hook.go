package harness

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/dzshzx/Zeta/helper/atomicfile"
	"github.com/dzshzx/Zeta/helper/internal/agycfg"
	"github.com/dzshzx/Zeta/helper/internal/fsutil"
)

const agySessionStartHookCmd = `h=~/.cache/"${ZETA_NAME:-zeta}"/bin/zeta-helper; [ -x "$h" ] || h=~/.cache/zeta-dev/bin/zeta-helper; [ -x "$h" ] && exec "$h" session-start; exit 0`

// ensureAgySessionStartHook 在 Antigravity CLI 安装完成后把 Zeta 的 SessionStart hook
// 合并进 ~/.gemini/antigravity-cli/settings.json，保留既有配置项、其他 hook 与符号链接目标；
// 若原文件不是合法 JSON 对象则报错并不覆盖。
func ensureAgySessionStartHook(home string) error {
	if strings.TrimSpace(home) == "" {
		return nil
	}
	return agycfg.WithSettingsLock(home, func() error {
		return ensureAgySessionStartHookLocked(home)
	})
}

func ensureAgySessionStartHookLocked(home string) error {
	settingsPath := filepath.Join(home, ".gemini", "antigravity-cli", "settings.json")
	writePath := fsutil.RealPath(settingsPath)
	if fsutil.IsLink(writePath) {
		return &os.PathError{Op: "readlink", Path: settingsPath, Err: syscall.ELOOP}
	}

	mode := os.FileMode(0o600)
	root := map[string]any{}
	if fi, err := os.Stat(writePath); err == nil {
		if fi.Mode().IsRegular() {
			mode = fi.Mode().Perm()
		}
		data, err := os.ReadFile(writePath)
		if err != nil {
			return err
		}
		if len(bytes.TrimSpace(data)) > 0 {
			dec := json.NewDecoder(bytes.NewReader(data))
			dec.UseNumber()
			var parsed any
			if err := dec.Decode(&parsed); err != nil {
				return fmt.Errorf("merge %s: %w", settingsPath, err)
			}
			var extra any
			if err := dec.Decode(&extra); err != io.EOF {
				return fmt.Errorf("merge %s: trailing JSON content", settingsPath)
			}
			switch v := parsed.(type) {
			case nil:
			case map[string]any:
				root = v
			default:
				return fmt.Errorf("merge %s: expected JSON object", settingsPath)
			}
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}

	hooks, ok := root["hooks"].(map[string]any)
	if !ok || hooks == nil {
		hooks = map[string]any{}
	}
	existing, _ := hooks["SessionStart"].([]any)
	filtered := make([]any, 0, len(existing)+1)
	for _, entry := range existing {
		if kept, ok := stripZetaSessionStartEntry(entry); ok {
			filtered = append(filtered, kept)
		}
	}
	filtered = append(filtered, map[string]any{
		"hooks": []any{
			map[string]any{
				"type":    "command",
				"command": agySessionStartHookCmd,
				"timeout": 30,
			},
		},
	})
	hooks["SessionStart"] = filtered
	root["hooks"] = hooks

	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(root); err != nil {
		return err
	}
	return atomicfile.Write(writePath, buf.Bytes(), mode)
}

func isZetaSessionStartCommand(cmd string) bool {
	return strings.Contains(cmd, "zeta-helper") && strings.Contains(cmd, "session-start")
}

func stripZetaSessionStartEntry(entry any) (any, bool) {
	group, ok := entry.(map[string]any)
	if !ok {
		return entry, true
	}
	rawHooks, ok := group["hooks"].([]any)
	if !ok {
		return entry, true
	}
	kept := make([]any, 0, len(rawHooks))
	removed := false
	for _, item := range rawHooks {
		if m, ok := item.(map[string]any); ok {
			if cmd, ok := m["command"].(string); ok && isZetaSessionStartCommand(cmd) {
				removed = true
				continue
			}
		}
		kept = append(kept, item)
	}
	if !removed {
		return entry, true
	}
	if len(kept) == 0 {
		return nil, false
	}
	clone := maps.Clone(group)
	clone["hooks"] = kept
	return clone, true
}
