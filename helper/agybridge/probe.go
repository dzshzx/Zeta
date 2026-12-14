package agybridge

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/dzshzx/Zeta/helper/agystore"
	"github.com/dzshzx/Zeta/helper/bridgekit"
	"github.com/dzshzx/Zeta/helper/harnessdef"
)

// ProbeModels 起一次临时 ACP 会话获取当前账号的 Antigravity 模型目录并写入磁盘缓存，退出前关闭并删除临时会话文件。
func ProbeModels(ctx context.Context, home string) (agystore.ModelCatalog, error) {
	cat, _, err := probe(ctx, home)
	return cat, err
}

// ProbeTier 同 ProbeModels 起一次临时 ACP 会话，返回 agy 在 session/new 里报的当前账号套餐名（如 Google AI Ultra）；
// 没报时为空。模型目录顺带写入磁盘缓存。
func ProbeTier(ctx context.Context, home string) (string, error) {
	_, tier, err := probe(ctx, home)
	return tier, err
}

func probe(ctx context.Context, home string) (agystore.ModelCatalog, string, error) {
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
	acp, err := startACP(acpStartConfig{
		Bin:    bin,
		Home:   home,
		Cwd:    cwd,
		Stderr: io.Discard,
	})
	if err != nil {
		return agystore.ModelCatalog{}, "", err
	}
	stopWatch := context.AfterFunc(probeCtx, func() { acp.Close() })
	defer func() {
		stopWatch()
		acp.Close()
	}()

	if _, err := initializeACP(acp, ClientVersion, map[string]any{
		"fs":       map[string]any{"readTextFile": false, "writeTextFile": false},
		"terminal": false,
	}); err != nil {
		return agystore.ModelCatalog{}, "", err
	}

	resRaw, err := acp.Call("session/new", map[string]any{
		"cwd":        cwd,
		"mcpServers": []any{},
	})
	if err != nil {
		return agystore.ModelCatalog{}, "", err
	}
	var res acpSessionResult
	if json.Unmarshal(resRaw, &res) != nil || res.SessionID == "" {
		return agystore.ModelCatalog{}, "", errors.New("agy acp returned empty sessionId")
	}
	defer func() {
		_, _ = acp.Call("session/close", map[string]any{"sessionId": res.SessionID})
		acp.Close()
		// 清理临时 session/new 写下的空会话记录，避免污染会话列表。
		_, _ = agystore.Delete(agystore.Dir(home), res.SessionID)
	}()

	cat := buildCatalogFromSession(res)
	if len(cat.Models) > 0 {
		_ = agystore.SaveModelCatalog(home, cat)
	}
	return cat, res.tierName(), nil
}

// resolveAgyBin 找探测用的 agy：先按本进程的 PATH 找，与对话（startACP）一致；找不到时与 Zeta
// 其他调用 CLI 的地方一样问登录 shell（PATH 末尾补 ~/.local/bin）。不直接取 ~/.local/bin/agy，
// 以免跳过 PATH 里排在它前面的同名包装。
func resolveAgyBin(ctx context.Context, home string) string {
	if bin := strings.TrimSpace(os.Getenv("ZETA_AGY_BIN")); bin != "" {
		return bin
	}
	if p, err := exec.LookPath("agy"); err == nil && p != "" {
		return p
	}
	cmd := exec.CommandContext(ctx, "bash", "-lc", harnessdef.ShellPath+`command -v agy`)
	if home != "" {
		cmd.Env = bridgekit.ReplaceEnvHome(os.Environ(), home)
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
	if res.Models != nil {
		for _, m := range res.Models.AvailableModels {
			avail = append(avail, agystore.ModelVariant{ID: m.ModelID, DisplayName: cmp.Or(m.Name, m.ModelID)})
		}
	}
	return agystore.BuildModelCatalog(baseOpts, avail, curBase, curEffort)
}
