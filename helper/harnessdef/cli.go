package harnessdef

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// 起工具 CLI 的 shell 脚本统一用下面几段拼：ShellPath 打头把 ~/.local/bin 补到 PATH 末尾（Claude Code 等 CLI 的安装程序
// 放在那里，有的设备只在交互 shell 里把它加进 PATH）；命令名用 ClaudeBin、AgyBin、CodexBin，环境变量 ZETA_*_BIN
// 指定了可执行文件就用它，否则按名字在 PATH 里找。
const (
	ShellPath = `export PATH="$PATH:$HOME/.local/bin"; `
	ClaudeBin = `"${ZETA_CLAUDE_BIN:-claude}"`
	AgyBin    = `"${ZETA_AGY_BIN:-agy}"`
	CodexBin  = `"${ZETA_CODEX_BIN:-codex}"`
)

// LocalBin 是 home 下 CLI 安装程序放可执行文件的目录。
func LocalBin(home string) string { return filepath.Join(home, ".local", "bin") }

// EnvWithLocalBin 返回一份 PATH 末尾补上 <home>/.local/bin 的环境变量切片；PATH 里已有该目录时不重复加，没有 PATH 时只放这一项。
func EnvWithLocalBin(env []string, home string) []string {
	localBin := LocalBin(home)
	out := make([]string, 0, len(env)+1)
	hasPath := false
	for _, kv := range env {
		if val, ok := strings.CutPrefix(kv, "PATH="); ok {
			hasPath = true
			kv = "PATH=" + pathWithDir(val, localBin)
		}
		out = append(out, kv)
	}
	if !hasPath {
		out = append(out, "PATH="+localBin)
	}
	return out
}

func pathWithDir(pathVal, dir string) string {
	if pathVal == "" {
		return dir
	}
	for _, item := range filepath.SplitList(pathVal) {
		if item == dir {
			return pathVal
		}
	}
	return pathVal + string(os.PathListSeparator) + dir
}

func localCLICand(bin, home string) (string, bool) {
	if home == "" {
		return "", false
	}
	cand := filepath.Join(LocalBin(home), bin)
	info, err := os.Stat(cand)
	if err == nil && !info.IsDir() && info.Mode()&0o111 != 0 {
		return cand, true
	}
	return "", false
}

// HasCLI 检查可执行文件 bin 在当前 PATH 或 <home>/.local/bin 中是否存在；若 bin 包含路径分隔符则直接检查该路径。
func HasCLI(bin, home string) bool {
	if bin == "" {
		return false
	}
	if strings.ContainsRune(bin, os.PathSeparator) {
		info, err := os.Stat(bin)
		return err == nil && !info.IsDir() && info.Mode()&0o111 != 0
	}
	if _, err := exec.LookPath(bin); err == nil {
		return true
	}
	_, ok := localCLICand(bin, home)
	return ok
}

// LookCLI 给直接起进程（不经 shell）的调用方找 CLI：bin 是裸命令名、本进程的 PATH 里找不到时，
// 取 <home>/.local/bin 下同名的可执行文件（与 EnvWithLocalBin 补齐后的 PATH 查找顺序一致）；其余情况原样返回 bin。
func LookCLI(bin, home string) string {
	if home == "" || strings.ContainsRune(bin, os.PathSeparator) {
		return bin
	}
	if _, err := exec.LookPath(bin); err == nil {
		return bin
	}
	if cand, ok := localCLICand(bin, home); ok {
		return cand
	}
	return bin
}

// FindCLI 按 PATH 优先、否则回退到当前用户 ~/.local/bin 的顺序查找可执行 CLI。
func FindCLI(name string) (string, error) {
	bin, lookErr := exec.LookPath(name)
	if lookErr == nil {
		return bin, nil
	}
	if home, err := os.UserHomeDir(); err == nil {
		if cand, ok := localCLICand(name, home); ok {
			return cand, nil
		}
	}
	return "", lookErr
}
