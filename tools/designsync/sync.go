package designsync

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// Runner 抽象外部命令执行，便于单测对 Gate 3 与 Gate 4 进行确定性 mock。
type Runner interface {
	Run(ctx context.Context, name string, args ...string) (stdout, stderr []byte, err error)
}

// ExecRunner 使用 os/exec 调用真实本地命令。
type ExecRunner struct {
	Dir string
}

func (r ExecRunner) Run(ctx context.Context, name string, args ...string) ([]byte, []byte, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	if r.Dir != "" {
		cmd.Dir = r.Dir
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	return stdout.Bytes(), stderr.Bytes(), err
}

// StateEntry 记录单个 Stitch Canvas 项目的最近一次同步基线（存放在已忽略的 .stitch/designsync-state.json）。
type StateEntry struct {
	Platform  string `json:"platform"`
	ETag      string `json:"etag"`
	SHA256    string `json:"sha256"`
	UpdatedAt string `json:"updatedAt"`
}

// SyncOptions 控制 multi-project Stitch Canvas 同步行为。
type SyncOptions struct {
	Root             string
	Platform         string
	Projects         string
	DryRun           bool
	OverwriteRemote  bool
	SkipDesignMDLint bool
	Runner           Runner
	Getenv           func(string) string
	Stdout           io.Writer
	Stderr           io.Writer
	Now              func() time.Time
}

type stitchFileResp struct {
	Success bool `json:"success"`
	Data    struct {
		Path    string `json:"path"`
		Etag    string `json:"etag"`
		Missing bool   `json:"missing"`
		Content string `json:"content"`
	} `json:"data"`
}

type designMDLintReport struct {
	Findings []struct {
		Severity string `json:"severity"`
		Path     string `json:"path"`
		Message  string `json:"message"`
		Rule     string `json:"rule"`
	} `json:"findings"`
	Summary struct {
		Errors   int `json:"errors"`
		Warnings int `json:"warnings"`
		Infos    int `json:"infos"`
	} `json:"summary"`
}

// ErrReverseDrift 表示至少一个远端 Stitch 项目出现未合入的外部改动。
var ErrReverseDrift = errors.New("检测到远端 Stitch DESIGN.md 反向漂移")

func splitProjectIDs(raw string) []string {
	var out []string
	seen := map[string]bool{}
	for _, tok := range strings.Split(raw, ",") {
		tok = strings.TrimSpace(tok)
		tok = strings.Trim(tok, "`\"'")
		if tok == "" || seen[tok] {
			continue
		}
		seen[tok] = true
		out = append(out, tok)
	}
	return out
}

// ResolveProjects 按优先级解析目标项目列表：
// 1. --projects 参数
// 2. ZETA_STITCH_{ANDROID,WINDOWS}_PROJECTS 环境变量
// 3. git config --get zeta.stitch{Android,Windows}Projects
// 4. 未跟踪 AGENTS.local.md 中的 stitch_{android,windows}_projects: 行
func ResolveProjects(ctx context.Context, root, platform, flagProjects string, getenv func(string) string, runner Runner) ([]string, error) {
	if ids := splitProjectIDs(flagProjects); len(ids) > 0 {
		return ids, nil
	}
	var envKey, gitKey, localKey string
	switch platform {
	case "android":
		envKey = "ZETA_STITCH_ANDROID_PROJECTS"
		gitKey = "zeta.stitchAndroidProjects"
		localKey = "stitch_android_projects"
	case "windows":
		envKey = "ZETA_STITCH_WINDOWS_PROJECTS"
		gitKey = "zeta.stitchWindowsProjects"
		localKey = "stitch_windows_projects"
	default:
		return nil, fmt.Errorf("未知平台 %q", platform)
	}

	if getenv != nil {
		if ids := splitProjectIDs(getenv(envKey)); len(ids) > 0 {
			return ids, nil
		}
	}
	if runner != nil {
		if out, _, err := runner.Run(ctx, "git", "-C", root, "config", "--get", gitKey); err == nil {
			if ids := splitProjectIDs(string(out)); len(ids) > 0 {
				return ids, nil
			}
		}
	}
	if ids := readLocalAgentsProjects(filepath.Join(root, "AGENTS.local.md"), localKey); len(ids) > 0 {
		return ids, nil
	}
	if runner != nil {
		if out, _, err := runner.Run(ctx, "git", "-C", root, "rev-parse", "--path-format=absolute", "--git-common-dir"); err == nil {
			commonDir := strings.TrimSpace(string(out))
			if commonDir != "" {
				mainRoot := filepath.Dir(commonDir)
				if mainRoot != root {
					if ids := readLocalAgentsProjects(filepath.Join(mainRoot, "AGENTS.local.md"), localKey); len(ids) > 0 {
						return ids, nil
					}
				}
			}
		}
	}
	return nil, fmt.Errorf(
		"未解析到 %s 目标 Stitch 项目 ID；请传 --projects id1,id2，或配置 %s / git config %s / AGENTS.local.md (%s:)",
		platform, envKey, gitKey, localKey,
	)
}

func readLocalAgentsProjects(path, localKey string) []string {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	re := regexp.MustCompile(`(?im)^\s*(?:-\s*)?` + regexp.QuoteMeta(localKey) + `\s*:\s*(.+)$`)
	if m := re.FindSubmatch(raw); m != nil {
		return splitProjectIDs(string(m[1]))
	}
	return nil
}

func loadState(path string) (map[string]StateEntry, error) {
	state := map[string]StateEntry{}
	raw, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return state, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(raw, &state); err != nil {
		return nil, fmt.Errorf("解析状态缓存 %s 失败: %w", path, err)
	}
	return state, nil
}

func saveState(path string, state map[string]StateEntry) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	return os.WriteFile(path, data, 0o644)
}

// Sync 执行四重门禁：Gate 1（代码-文档零漂移）→ Gate 2（平台红线）→ Gate 3（@google/design.md lint）→ Gate 4（多项目 ETag 与反向漂移守卫）。
func Sync(ctx context.Context, opts SyncOptions) error {
	if opts.Runner == nil {
		opts.Runner = ExecRunner{Dir: opts.Root}
	}
	if opts.Getenv == nil {
		opts.Getenv = os.Getenv
	}
	if opts.Stdout == nil {
		opts.Stdout = os.Stdout
	}
	if opts.Stderr == nil {
		opts.Stderr = os.Stderr
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}

	var relDoc string
	switch opts.Platform {
	case "android":
		relDoc = AndroidSpecPath
	case "windows":
		relDoc = WindowsSpecPath
	default:
		return fmt.Errorf("未知平台 %q（仅支持 android 或 windows）", opts.Platform)
	}
	docPath := filepath.Join(opts.Root, filepath.FromSlash(relDoc))

	// Gate 1 + Gate 2
	drifts, err := CheckPlatform(opts.Root, opts.Platform)
	if err != nil {
		return err
	}
	if len(drifts) > 0 {
		for _, d := range drifts {
			fmt.Fprintln(opts.Stderr, "  FAIL", d.String())
		}
		return fmt.Errorf("BLOCKED: Gate 1/2 校验失败（共 %d 处），禁止向 Stitch 同步", len(drifts))
	}
	fmt.Fprintf(opts.Stdout, "[gate1+2:%s] ok (0 drift, 0 redline violation)\n", opts.Platform)

	// Gate 3: @google/design.md lint
	if !opts.SkipDesignMDLint {
		stdout, stderr, runErr := opts.Runner.Run(ctx, "npx", "--yes", "@google/design.md", "lint", docPath)
		var rep designMDLintReport
		if jErr := json.Unmarshal(stdout, &rep); jErr != nil {
			if runErr != nil {
				return fmt.Errorf("BLOCKED: @google/design.md lint 执行失败: %v (stderr=%s)", runErr, strings.TrimSpace(string(stderr)))
			}
			return fmt.Errorf("BLOCKED: @google/design.md lint 输出无法解析: %v", jErr)
		}
		fmt.Fprintf(opts.Stdout, "[gate3:design.md] errors=%d warnings=%d infos=%d\n", rep.Summary.Errors, rep.Summary.Warnings, rep.Summary.Infos)
		for _, f := range rep.Findings {
			if f.Severity == "error" || f.Severity == "warning" {
				fmt.Fprintf(opts.Stderr, "  [%s] %s: %s\n", f.Severity, f.Path, f.Message)
			}
		}
		if runErr != nil || rep.Summary.Errors > 0 {
			return fmt.Errorf("BLOCKED: @google/design.md lint 未通过（errors=%d, err=%v）", rep.Summary.Errors, runErr)
		}
	}

	projects, err := ResolveProjects(ctx, opts.Root, opts.Platform, opts.Projects, opts.Getenv, opts.Runner)
	if err != nil {
		return err
	}

	localBytes, err := os.ReadFile(docPath)
	if err != nil {
		return err
	}
	localContent := string(localBytes)
	localSHA := sha256Hex(localContent)

	statePath := filepath.Join(opts.Root, filepath.FromSlash(StateRelPath))
	state, err := loadState(statePath)
	if err != nil {
		return err
	}
	stateDirty := false
	hasReverseDrift := false
	var firstErr error
	nowStr := opts.Now().UTC().Format(time.RFC3339)

	// Gate 4: 逐项目拉取、比对基线、阻断反向漂移或带原始 ETag 推送。
	for _, pid := range projects {
		out, stderr, err := opts.Runner.Run(ctx, "stitch", "get", "file", "DESIGN.md", "--allow-missing", "--project", pid, "--json")
		if err != nil {
			fmt.Fprintf(opts.Stderr, "[project:%s] ERROR stitch get 失败: %v (%s)\n", pid, err, strings.TrimSpace(string(stderr)))
			if firstErr == nil {
				firstErr = fmt.Errorf("project %s 读取失败: %w", pid, err)
			}
			continue
		}
		var resp stitchFileResp
		if err := json.Unmarshal(out, &resp); err != nil {
			fmt.Fprintf(opts.Stderr, "[project:%s] ERROR stitch get 响应无法解析: %v\n", pid, err)
			if firstErr == nil {
				firstErr = fmt.Errorf("project %s 响应解析失败: %w", pid, err)
			}
			continue
		}

		if resp.Data.Missing {
			if opts.DryRun {
				fmt.Fprintf(opts.Stdout, "[project:%s] MISSING -> DRY-RUN CREATE DESIGN.md from %s\n", pid, relDoc)
				continue
			}
			saveOut, saveErrOut, saveErr := opts.Runner.Run(ctx, "stitch", "save", "file", "DESIGN.md", "--file", docPath, "--project", pid, "--json")
			if saveErr != nil {
				fmt.Fprintf(opts.Stderr, "[project:%s] ERROR 创建失败: %v (%s)\n", pid, saveErr, strings.TrimSpace(string(saveErrOut)))
				if firstErr == nil {
					firstErr = fmt.Errorf("project %s 创建失败: %w", pid, saveErr)
				}
				continue
			}
			newEtag := parseSavedEtag(saveOut)
			state[pid] = StateEntry{Platform: opts.Platform, ETag: newEtag, SHA256: localSHA, UpdatedAt: nowStr}
			stateDirty = true
			fmt.Fprintf(opts.Stdout, "[project:%s] CREATED (etag=%s sha256=%s)\n", pid, newEtag, localSHA[:12])
			continue
		}

		remoteSHA := sha256Hex(resp.Data.Content)
		if remoteSHA == localSHA {
			fmt.Fprintf(opts.Stdout, "[project:%s] IN-SYNC (NO-OP, etag=%s sha256=%s)\n", pid, resp.Data.Etag, localSHA[:12])
			if !opts.DryRun {
				state[pid] = StateEntry{Platform: opts.Platform, ETag: resp.Data.Etag, SHA256: localSHA, UpdatedAt: nowStr}
				stateDirty = true
			}
			continue
		}

		base, hasBase := state[pid]
		safeFF := hasBase && remoteSHA == base.SHA256
		if !safeFF && !opts.OverwriteRemote {
			fmt.Fprintf(
				opts.Stderr,
				"[project:%s] BLOCKED REVERSE-DRIFT (remoteEtag=%s baseEtag=%s remoteSha=%s baseSha=%s localSha=%s)\n",
				pid, resp.Data.Etag, base.ETag, shortHash(remoteSHA), shortHash(base.SHA256), shortHash(localSHA),
			)
			fmt.Fprintln(opts.Stderr, unifiedLineDiff("remote:"+pid+":DESIGN.md", resp.Data.Content, "local:"+relDoc, localContent))
			fmt.Fprintln(opts.Stderr, "  未改动本地 Git 真源；人工核对后方可加 --overwrite-remote 覆盖远端。")
			hasReverseDrift = true
			continue
		}

		mode := "FAST-FORWARD"
		if !safeFF {
			mode = "OVERWRITE-REMOTE"
		}
		if opts.DryRun {
			fmt.Fprintf(opts.Stdout, "[project:%s] %s -> DRY-RUN PUSH (etag=%s)\n", pid, mode, resp.Data.Etag)
			continue
		}
		saveOut, saveErrOut, saveErr := opts.Runner.Run(
			ctx, "stitch", "save", "file", "DESIGN.md",
			"--file", docPath,
			"--etag", resp.Data.Etag,
			"--project", pid,
			"--json",
		)
		if saveErr != nil {
			fmt.Fprintf(opts.Stderr, "[project:%s] ERROR 推送失败: %v (%s)\n", pid, saveErr, strings.TrimSpace(string(saveErrOut)))
			if firstErr == nil {
				firstErr = fmt.Errorf("project %s 推送失败: %w", pid, saveErr)
			}
			continue
		}
		newEtag := parseSavedEtag(saveOut)
		if newEtag == "" {
			newEtag = resp.Data.Etag
		}
		state[pid] = StateEntry{Platform: opts.Platform, ETag: newEtag, SHA256: localSHA, UpdatedAt: nowStr}
		stateDirty = true
		fmt.Fprintf(opts.Stdout, "[project:%s] %s PUSHED (etag=%s sha256=%s)\n", pid, mode, newEtag, localSHA[:12])
	}

	if stateDirty {
		if err := saveState(statePath, state); err != nil {
			return err
		}
	}
	if hasReverseDrift {
		return ErrReverseDrift
	}
	return firstErr
}

func parseSavedEtag(raw []byte) string {
	var resp stitchFileResp
	if err := json.Unmarshal(raw, &resp); err == nil {
		return resp.Data.Etag
	}
	return ""
}

func shortHash(s string) string {
	if len(s) >= 12 {
		return s[:12]
	}
	if s == "" {
		return "<none>"
	}
	return s
}
