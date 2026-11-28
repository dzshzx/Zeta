package agybridge

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/dzshzx/Zeta/helper/agystore"
)

// ProbeModels 起一次临时 ACP 会话获取当前账号的 Antigravity 模型目录并写入磁盘缓存，退出前关闭并删除临时会话文件。
func ProbeModels(ctx context.Context, home string) (agystore.ModelCatalog, error) {
	if home == "" {
		home, _ = os.UserHomeDir()
	}
	probeCtx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()

	bin := resolveAgyBin(probeCtx, home)
	cwd := home
	if cwd == "" {
		cwd = os.TempDir()
	}
	acp, err := startACPAt(bin, home, cwd, nil, "", false, io.Discard, nil, nil)
	if err != nil {
		return agystore.ModelCatalog{}, err
	}
	stopWatch := context.AfterFunc(probeCtx, func() { acp.close() })
	defer func() {
		stopWatch()
		acp.close()
	}()

	if _, err := acp.call("initialize", map[string]any{
		"protocolVersion": 1,
		"clientInfo":      map[string]any{"name": "Zed", "version": "1.0.0"},
		"clientCapabilities": map[string]any{
			"fs":       map[string]any{"readTextFile": false, "writeTextFile": false},
			"terminal": false,
		},
	}); err != nil {
		return agystore.ModelCatalog{}, err
	}

	resRaw, err := acp.call("session/new", map[string]any{
		"cwd":        cwd,
		"mcpServers": []any{},
	})
	if err != nil {
		return agystore.ModelCatalog{}, err
	}
	var res acpSessionResult
	if json.Unmarshal(resRaw, &res) != nil || res.SessionID == "" {
		return agystore.ModelCatalog{}, errors.New("agy acp returned empty sessionId")
	}
	defer func() {
		_, _ = acp.call("session/close", map[string]any{"sessionId": res.SessionID})
		acp.close()
		// 清理临时 session/new 落盘的空会话记录，避免污染会话列表。
		_, _ = agystore.Delete(agystore.Dir(home), res.SessionID)
	}()

	cat := buildCatalogFromSession(res)
	if len(cat.Models) > 0 {
		_ = agystore.SaveModelCatalog(home, cat)
	}
	return cat, nil
}

func resolveAgyBin(ctx context.Context, home string) string {
	if bin := strings.TrimSpace(os.Getenv("ZETA_AGY_BIN")); bin != "" {
		return bin
	}
	if home != "" {
		localBin := filepath.Join(home, ".local/bin/agy")
		if st, err := os.Stat(localBin); err == nil && !st.IsDir() {
			return localBin
		}
	}
	if p, err := exec.LookPath("agy"); err == nil && p != "" {
		return p
	}
	cmd := exec.CommandContext(ctx, "bash", "-lc", `PATH="$PATH:$HOME/.local/bin"; command -v agy`)
	if home != "" {
		cmd.Env = replaceEnvHome(os.Environ(), home)
		cmd.Dir = home
	}
	if out, err := cmd.Output(); err == nil {
		if found := strings.TrimSpace(string(out)); found != "" {
			return found
		}
	}
	return "agy"
}

func buildCatalogFromSession(res acpSessionResult) agystore.ModelCatalog {
	var baseOpts []agystore.BaseModelInput
	var curBase, curEffort string
	for _, opt := range res.ConfigOptions {
		switch opt.ID {
		case "model":
			curBase = opt.CurrentValue
			for _, o := range opt.Options {
				baseOpts = append(baseOpts, agystore.BaseModelInput{
					ID:          o.Value,
					DisplayName: cmp.Or(o.Name, o.Value),
					Description: o.Description,
				})
			}
		case "thought_level":
			curEffort = opt.CurrentValue
		}
	}
	var avail []agystore.ModelVariant
	var currentModelID string
	if res.Models != nil {
		currentModelID = res.Models.CurrentModelID
		for _, m := range res.Models.AvailableModels {
			avail = append(avail, agystore.ModelVariant{ID: m.ModelID, DisplayName: cmp.Or(m.Name, m.ModelID)})
		}
	}
	return agystore.BuildModelCatalog(baseOpts, avail, currentModelID, curBase, curEffort)
}
