package claudecfg

import (
	"os"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf16"

	"github.com/dzshzx/Zeta/helper/internal/agycfg"
	"github.com/dzshzx/Zeta/helper/locales"
)

// Claude Code（2.1.327）给项目算目录的办法：会话记录在 ~/.claude/projects/<key>/，自动记忆在 …/<key>/memory/。

const maxKey = 200

// sanitize 把非字母数字一律换成 -：按 UTF-16 码元逐个换，和 JS 的 replace(/[^a-zA-Z0-9]/g, "-") 一样。
func sanitize(path string) string {
	units := utf16.Encode([]rune(path))
	b := make([]byte, len(units))
	for i, u := range units {
		switch {
		case u >= 'a' && u <= 'z', u >= 'A' && u <= 'Z', u >= '0' && u <= '9':
			b[i] = byte(u)
		default:
			b[i] = '-'
		}
	}
	return string(b)
}

// projectKey 是项目目录名：先 sanitize；超过 200 个字符时取前 200 个，再接 - 和整条路径的哈希（36 进制）。
// 哈希是逐个 UTF-16 码元的 (h<<5)-h+c，即 Java 的 String.hashCode；取绝对值时按 JS 的数值算，不溢出。
func projectKey(path string) string {
	s := sanitize(path)
	if len(s) <= maxKey {
		return s
	}
	var h int32
	for _, u := range utf16.Encode([]rune(path)) {
		h = 31*h + int32(u)
	}
	abs := int64(h)
	if abs < 0 {
		abs = -abs
	}
	return s[:maxKey] + "-" + strconv.FormatInt(abs, 36)
}

// resolve 词法归一化成绝对路径（.、..、重复的 /），不碰文件系统；相对路径接在 base 上。
func resolve(base, path string) string { return agycfg.Resolve(base, path) }

func parentDir(path string) string { return agycfg.ParentDir(path) }

func baseName(path string) string { return agycfg.BaseName(path) }

type gitInfo = agycfg.GitInfo

func probeGit(cwd string) (real string, g gitInfo) { return agycfg.ProbeGit(cwd) }

func canonicalRoot(g gitInfo) string { return g.CanonicalRoot() }

// labelFor 给项目目录找回原来的路径：目录名把 / 换成了 -，还原不了，只能拿会话记录里的 cwd 去对。cwd 或它的某一级上层
// 算出来正好是 key 就用它（会话常在仓库的子目录里开）；都对不上返回空。
func labelFor(key string, cwds []string) string {
	for _, cwd := range cwds {
		for path := cwd; ; path = parentDir(path) {
			if projectKey(path) == key {
				return path
			}
			if path == "/" || !strings.HasPrefix(path, "/") {
				break
			}
		}
	}
	return ""
}

var keyName = regexp.MustCompile(`^[A-Za-z0-9-]+$`)

// isMemoryFileName：不带路径、不是隐藏文件、以 .md 结尾。
func isMemoryFileName(name string) bool {
	return strings.HasSuffix(name, ".md") && len(name) > 3 && !strings.Contains(name, "/") &&
		!strings.HasPrefix(name, ".") && !hasControl(name)
}

func claudeDir(home string) string      { return resolve(home, ".claude") }
func instructions(home string) string   { return claudeDir(home) + "/CLAUDE.md" }
func claudeRulesDir(home string) string { return claudeDir(home) + "/rules" }
func settingsPath(home string) string   { return claudeDir(home) + "/settings.json" }
func projectsDir(home string) string    { return claudeDir(home) + "/projects" }
func agentsDir(home string) string      { return claudeDir(home) + "/agents" }
func commandsDir(home string) string    { return claudeDir(home) + "/commands" }

func memoryDir(home, key string) string { return projectsDir(home) + "/" + key + "/memory" }

func claudeWorkspaceRoot(cwd, home string) string {
	real, g := probeGit(cwd)
	if real == "" {
		if strings.TrimSpace(cwd) == "" {
			return ""
		}
		return resolve(home, cwd)
	}
	if root := canonicalRoot(g); root != "" {
		return root
	}
	return real
}

// editableProblem：设置页能读写的文件包括 ~/.claude/CLAUDE.md、~/.claude/rules/*.md、项目级 CLAUDE.md / .claude/CLAUDE.md /
// CLAUDE.local.md / .claude/rules/*.md、各项目 memory 目录里的 .md，以及设了 autoMemoryDirectory 时那个目录里的 .md。
// 可以时返回 nil，否则是原因。
func editableProblem(path, home, customDir string) error {
	if path != resolve("/", path) {
		return locales.Err("cfgBadPath")
	}
	if path == instructions(home) {
		return nil
	}
	name := baseName(path)
	if !isMemoryFileName(name) {
		return locales.Err("cfgOnlyMemoryFiles")
	}
	dir := parentDir(path)
	if dir == claudeRulesDir(home) {
		return nil
	}
	if customDir != "" && dir == customDir {
		return nil
	}
	if rest, ok := strings.CutPrefix(dir, projectsDir(home)+"/"); ok {
		if key, ok := strings.CutSuffix(rest, "/memory"); ok && keyName.MatchString(key) {
			return nil
		}
	}
	if name == "CLAUDE.md" || name == "CLAUDE.local.md" {
		if st, err := os.Stat(dir); err == nil && st.IsDir() {
			return nil
		}
		if name == "CLAUDE.md" && baseName(dir) == ".claude" {
			if st, err := os.Stat(parentDir(dir)); err == nil && st.IsDir() {
				return nil
			}
		}
	}
	if strings.HasSuffix(dir, "/.claude/rules") {
		if st, err := os.Stat(parentDir(parentDir(dir))); err == nil && st.IsDir() {
			return nil
		}
	}
	return locales.Err("cfgNotEditable")
}

// customMemoryDir 是 settings.json 的 autoMemoryDirectory 展开后的路径：~/ 开头的接到家目录上，去掉末尾的 /；
// 不是绝对路径、太短或是根目录的，Claude Code 不认，这里也当没设（空串）。
func customMemoryDir(value, home string) string {
	raw := strings.TrimSpace(value)
	var dir string
	switch {
	case raw == "" || raw == "~":
		return ""
	case strings.HasPrefix(raw, "~/"):
		dir = resolve(home, raw[2:])
	case strings.HasPrefix(raw, "/"):
		dir = resolve("/", raw)
	default:
		return ""
	}
	if len(dir) < 3 || strings.ContainsRune(dir, 0) {
		return ""
	}
	return dir
}
