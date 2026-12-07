package account

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
)

// 起 claude 时要不要带 --settings <非账号目标的设置文件>，规则只写在这里：终端经 claude-switch settings 用它，
// Zeta 核心直接调。切换记录指着非账号目标时 Claude Code 要照这份设置连过去，不带就当成没登录；但用户自己配了地址时
// 不带，因为 --settings 里的 env 盖过 settings.json 和环境里的同名项（Claude Code 2.1.330 实测），带上就把用户自己的地址换掉了。

// Launch 是起 claude 的那个环境里与这条规则有关的两个变量。
type Launch struct {
	// ConfigDir 是 CLAUDE_CONFIG_DIR；为空时配置目录是 ~/.claude，否则 settings.json 在它下面（~ 与 ~/… 按家目录展开）。
	ConfigDir string
	// BaseURL 是 ANTHROPIC_BASE_URL；不为空（全是空白也算）就是用户在环境里自己配了地址。看不到起 claude 的那个环境的
	// 调用方留空，并由真正起进程的一方自己再看一次这个变量。
	BaseURL string
}

// Environ 是本进程环境里的 Launch，给和 claude 在同一个环境里起的调用方用。
func Environ() Launch {
	return Launch{ConfigDir: os.Getenv("CLAUDE_CONFIG_DIR"), BaseURL: os.Getenv("ANTHROPIC_BASE_URL")}
}

// Target 是这次起 claude 要带上设置的非账号目标名：切换记录（Current）指着 home 下的非账号目标（IsTarget）、且用户没自己配地址时
// 是它的名字，否则为空。只读切换记录、settings.json 两个小文件和一次 stat。
func (l Launch) Target(home string) string {
	name := Current(home)
	if !IsTarget(home, name) || l.BaseURL != "" || l.ownBaseURL(home) {
		return ""
	}
	return name
}

// Settings 是这次起 claude 该带的 --settings 文件：Target 的设置文件的路径；不该带时为空。
func (l Launch) Settings(home string) string {
	if name := l.Target(home); name != "" {
		return filepath.Join(home, TargetsDir, name+".json")
	}
	return ""
}

// ownBaseURL 是配置目录的 settings.json 恰是一个 JSON 对象、env 是对象、env.ANTHROPIC_BASE_URL 是不全是空白的字符串。
func (l Launch) ownBaseURL(home string) bool {
	dir := filepath.Join(home, ".claude")
	if l.ConfigDir != "" {
		dir = expandUser(l.ConfigDir, home)
	}
	data, err := os.ReadFile(filepath.Join(dir, "settings.json"))
	if err != nil {
		return false
	}
	var s struct {
		Env map[string]any `json:"env"`
	}
	if json.Unmarshal(data, &s) != nil {
		return false
	}
	url, _ := s.Env["ANTHROPIC_BASE_URL"].(string)
	return strings.TrimSpace(url) != ""
}
