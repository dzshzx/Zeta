package fakeagy

import (
	"cmp"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
)

// 支持通过环境变量控制独立 fakeagy 二进制的行为（供 agybridge / devicetest / acceptance 调用）。
const (
	EnvScenario = "FAKE_AGY_SCENARIO"
	EnvVersion  = "FAKE_AGY_VERSION"
	EnvTier     = "FAKE_AGY_TIER"
	EnvPreset   = "FAKE_AGY_PRESET"
	EnvMCPBin   = "FAKE_AGY_MCP_BIN"
	EnvReexec   = "ZETA_FAKE_AGY_REEXEC"
)

// MaybeRun 在测试的 TestMain 中调用：当测试二进制以 ZETA_FAKE_AGY_REEXEC=1 被当作独立 agy 子进程
// 拉起时直接运行 fakeagy CLI 并退出，无需在测试期再调用 go build。
func MaybeRun() {
	if os.Getenv(EnvReexec) != "1" {
		return
	}
	os.Exit(RunCLI(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

// RunCLI 作为独立 agy 可执行文件入口运行，支持：
//   - `agy --version` / `agy version`
//   - `agy mcp add|list|remove ...`
//   - `agy acp [--process-per-session] [--disable-telemetry] [--add-dir ...] [--agent ...] [--sandbox] [--cli_dir_name ...]`
func RunCLI(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	home := os.Getenv("HOME")
	if home == "" {
		home, _ = os.UserHomeDir()
	}
	version := resolveVersion(home)

	if len(args) == 0 {
		_, _ = fmt.Fprintf(stderr, "fakeagy %s: expected subcommand (acp|mcp|version)\n", version)
		return 2
	}

	switch args[0] {
	case "--version", "-v", "version":
		_, _ = fmt.Fprintf(stdout, "agy %s\n", version)
		return 0
	case "mcp":
		return RunMCPCommand(home, args[1:], stdout, stderr)
	case "acp":
		return runACPCommand(home, version, args[1:], stdin, stdout, stderr)
	default:
		_, _ = fmt.Fprintf(stderr, "fakeagy: unknown subcommand %q\n", args[0])
		return 2
	}
}

func resolveVersion(home string) string {
	if v := strings.TrimSpace(os.Getenv(EnvVersion)); v != "" {
		return v
	}
	if home != "" {
		if raw, err := os.ReadFile(filepath.Join(home, "fake-agy-version")); err == nil {
			if v := strings.TrimSpace(string(raw)); v != "" {
				return v
			}
		}
	}
	return DefaultVersion
}

func runACPCommand(home, version string, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	// 消费 agy acp 常见参数，容忍未来新增的 flag。
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--add-dir", "--agent", "--cli_dir_name":
			if i+1 < len(args) {
				i++
			}
		case "--process-per-session", "--disable-telemetry", "--sandbox":
		}
	}

	cwd, _ := os.Getwd()
	scenarioPath := strings.TrimSpace(os.Getenv(EnvScenario))
	if scenarioPath == "" && home != "" {
		candidate := filepath.Join(home, ".config", cmp.Or(os.Getenv("ZETA_NAME"), "zeta-dev"), "fake-agy", "scenario.jsonl")
		if _, err := os.Stat(candidate); err == nil {
			scenarioPath = candidate
		}
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var exitCode atomic.Int32
	srv := NewServer(Config{
		Version:       version,
		TierName:      strings.TrimSpace(os.Getenv(EnvTier)),
		Home:          home,
		Cwd:           cwd,
		ScenarioPath:  scenarioPath,
		DefaultPreset: strings.TrimSpace(os.Getenv(EnvPreset)),
		DefaultMCPBin: strings.TrimSpace(os.Getenv(EnvMCPBin)),
		OnProcessExitReq: func(code int) {
			exitCode.Store(int32(code))
			cancel()
		},
	}, stdin, stdout)

	if err := srv.Serve(ctx); err != nil && ctx.Err() == nil {
		_, _ = fmt.Fprintf(stderr, "fakeagy acp: %v\n", err)
		return 1
	}
	return int(exitCode.Load())
}
