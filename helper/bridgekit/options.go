package bridgekit

import (
	"cmp"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
)

// Options 是桥接运行的公共选项，既可由 ParseFlags 从命令行参数解析，也可由进程内调用方直接构造。
type Options struct {
	Cwd            string
	Resume         string
	ForkSession    bool
	Model          string
	PermissionMode string
	Effort         string
	SystemPrompt   string
	Title          string
	Agent          string
	ExtraDirs      []string
	Sandbox        bool
	AllowAll       bool
	PhoneMCP       bool
	HelperBin      string
	Home           string
	ClientVersion  string
	UsageQuery     func(ctx context.Context, home string) (json.RawMessage, error)
}

// ParseFlags 解析 agy、codex 桥接共用的启动参数：host-run 把 -- 之后的参数原样交给进程内的桥接（helper/main.go 的 runHostDaemon）。
func ParseFlags(args []string) Options {
	var o Options
	for i := 0; i < len(args); i++ {
		a := args[i]
		next := func() string {
			if i+1 < len(args) {
				i++
				return args[i]
			}
			return ""
		}
		switch a {
		case "--cwd":
			o.Cwd = next()
		case "--resume":
			o.Resume = next()
		case "--fork-session":
			o.ForkSession = true
		case "--model":
			o.Model = next()
		case "--permission-mode":
			o.PermissionMode = next()
		case "--effort":
			o.Effort = next()
		case "--append-system-prompt":
			o.SystemPrompt = next()
		case "--title":
			o.Title = next()
		case "--agent":
			o.Agent = next()
		case "--add-dir":
			if dir := next(); dir != "" {
				o.ExtraDirs = append(o.ExtraDirs, dir)
			}
		case "--sandbox":
			o.Sandbox = true
		case "--allow-all":
			o.AllowAll = true
		case "--phone-mcp":
			o.PhoneMCP = true
		case "--mcp-config", "--settings", "--name":
			_ = next()
		}
	}
	return o.WithDefaults()
}

// WithDefaults 为未显式指定的 Cwd、Home、HelperBin 与 ClientVersion 填充默认值。
func (o Options) WithDefaults() Options {
	if o.Cwd == "" {
		o.Cwd, _ = os.Getwd()
	}
	o.Home = ResolveHome(o.Home)
	o.HelperBin = ResolveHelperBin(o.HelperBin)
	o.ClientVersion = cmp.Or(strings.TrimSpace(o.ClientVersion), "dev")
	return o
}

// ResolveHome 返回显式目录，或优先读取 HOME 环境变量，退回 os.UserHomeDir。
func ResolveHome(home string) string {
	if h := strings.TrimSpace(home); h != "" {
		return h
	}
	if h, ok := os.LookupEnv("HOME"); ok && h != "" {
		return h
	}
	h, _ := os.UserHomeDir()
	return h
}

// ResolveHelperBin 返回显式路径，否则取 ZETA_HELPER_BIN 或当前可执行文件路径。
func ResolveHelperBin(bin string) string {
	if p := strings.TrimSpace(bin); p != "" {
		return p
	}
	if p := strings.TrimSpace(os.Getenv("ZETA_HELPER_BIN")); p != "" {
		return p
	}
	if exe, err := os.Executable(); err == nil {
		return exe
	}
	return ""
}

// ReplaceEnvHome 返回一份替换了 HOME 键的环境变量切片。
func ReplaceEnvHome(env []string, home string) []string {
	out := make([]string, 0, len(env)+1)
	for _, kv := range env {
		if !strings.HasPrefix(kv, "HOME=") {
			out = append(out, kv)
		}
	}
	return append(out, "HOME="+home)
}

// appendLocalBinPath 返回在 PATH 末尾幂等补齐 <home>/.local/bin 的环境变量切片。
func appendLocalBinPath(env []string, home string) []string {
	localBin := filepath.Join(home, ".local", "bin")
	out := make([]string, 0, len(env)+1)
	hasPath := false
	for _, kv := range env {
		if strings.HasPrefix(kv, "PATH=") {
			hasPath = true
			val := kv[len("PATH="):]
			if !pathContains(val, localBin) {
				if val == "" {
					val = localBin
				} else {
					val += string(os.PathListSeparator) + localBin
				}
			}
			out = append(out, "PATH="+val)
			continue
		}
		out = append(out, kv)
	}
	if !hasPath {
		out = append(out, "PATH="+localBin)
	}
	return out
}

func pathContains(pathVal, dir string) bool {
	for _, item := range filepath.SplitList(pathVal) {
		if item == dir {
			return true
		}
	}
	return false
}
