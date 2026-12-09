package codexstore

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// Holder 表示通过 /proc 识别到的正在运行的 Codex 会话进程。
type Holder struct {
	PID        int
	Session    string
	Entrypoint string
}

// IsCodexSessionCmdline 判断命令行 argv 是否为活着的 Codex 会话进程（交互式 codex、codex app-server、zeta-helper host-run --harness codex），
// 排除短命令（--version、help、login、mcp、features、completion）与 Codex 自管的常驻后台服务（见 IsCodexManagedDaemonCmdline）。
func IsCodexSessionCmdline(argv []string) bool {
	if len(argv) == 0 || IsCodexManagedDaemonCmdline(argv) {
		return false
	}
	base := filepath.Base(argv[0])
	if strings.HasPrefix(base, "zeta-helper") && isHostRunCodex(argv) {
		return true
	}
	if base != "codex" && !strings.HasPrefix(base, "codex-") {
		return false
	}
	for i := 1; i < len(argv); i++ {
		arg := argv[i]
		switch arg {
		case "-V", "--version", "-h", "--help", "help", "login", "logout", "mcp", "features", "completion", "generate-ts", "generate-json-schema":
			return false
		case "app-server", "resume":
			return true
		}
	}
	return true
}

// IsCodexManagedDaemonCmdline 判断 argv 是否为 Codex 自管的常驻后台服务：
// 远程控制用的 `codex app-server --managed-daemon`，以及 `codex app-server daemon <子命令>`（看门更新进程 pid-update-loop、start/restart 等管理命令）。
// 这类进程由 Codex 自己拉起和续命，不是用户能退出的会话；账号切换后由 accounts/codex 重启服务让它读到新登录。
func IsCodexManagedDaemonCmdline(argv []string) bool {
	if len(argv) == 0 {
		return false
	}
	if base := filepath.Base(argv[0]); base != "codex" && !strings.HasPrefix(base, "codex-") {
		return false
	}
	i := slices.Index(argv, "app-server")
	if i < 0 {
		return false
	}
	return slices.Contains(argv[i+1:], "--managed-daemon") || (i+1 < len(argv) && argv[i+1] == "daemon")
}

func isHostRunCodex(argv []string) bool {
	if len(argv) < 2 || argv[1] != "host-run" {
		return false
	}
	for i := 2; i < len(argv); i++ {
		if argv[i] == "--" {
			break
		}
		if argv[i] == "--harness=codex" {
			return true
		}
		if argv[i] == "--harness" && i+1 < len(argv) && argv[i+1] == "codex" {
			return true
		}
	}
	return false
}

// SessionIDFromCmdline 尝试从 codex 命令行参数中提取显式恢复的会话号（--resume <id> 或 resume <id>）。
func SessionIDFromCmdline(argv []string) string {
	for i := 1; i < len(argv)-1; i++ {
		if argv[i] == "--resume" || argv[i] == "resume" {
			if IsSessionID(argv[i+1]) {
				return argv[i+1]
			}
		}
	}
	return ""
}

// ActiveHolders 扫描 /proc 中显式携带会话号的 Codex 进程。
func ActiveHolders() []Holder {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return nil
	}
	var out []Holder
	for _, ent := range entries {
		if !ent.IsDir() {
			continue
		}
		pid, err := strconv.Atoi(ent.Name())
		if err != nil || pid <= 0 {
			continue
		}
		raw, err := os.ReadFile(filepath.Join("/proc", ent.Name(), "cmdline"))
		if err != nil || len(raw) == 0 || !bytes.Contains(raw, []byte("codex")) {
			continue
		}
		parts := bytes.Split(bytes.TrimRight(raw, "\x00"), []byte{0})
		argv := make([]string, 0, len(parts))
		for _, p := range parts {
			if len(p) > 0 {
				argv = append(argv, string(p))
			}
		}
		if !IsCodexSessionCmdline(argv) {
			continue
		}
		sid := SessionIDFromCmdline(argv)
		if sid == "" {
			continue
		}
		ep := "cli"
		if strings.HasPrefix(filepath.Base(argv[0]), "zeta-helper") {
			ep = "sdk-cli"
		}
		out = append(out, Holder{PID: pid, Session: sid, Entrypoint: ep})
	}
	return out
}
