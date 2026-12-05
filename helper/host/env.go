package host

import (
	"bufio"
	"cmp"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"

	"github.com/dzshzx/Zeta/helper/sessionproto"
)

// envName 匹配合法的环境变量名。
var envName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// utf8Text 把 b 当作 UTF-8 文本：去掉开头半个字符的残余字节，其余非法字节替换为替换字符。
func utf8Text(b []byte) string {
	start := 0
	for start < len(b) && !utf8.RuneStart(b[start]) {
		start++
	}
	return strings.ToValidUTF8(string(b[start:]), "")
}

// withNewline 返回末尾带换行的行副本。
func withNewline(line []byte) []byte {
	out := make([]byte, 0, len(line)+1)
	return append(append(out, line...), '\n')
}

// exitCode 提取进程退出码；被信号终止时按 shell 惯例返回 128 加信号值，无法获取时返回 -1。
func exitCode(err error) int {
	if err == nil {
		return 0
	}
	var exitErr *exec.ExitError
	if !errors.As(err, &exitErr) {
		return -1
	}
	if status, ok := exitErr.Sys().(syscall.WaitStatus); ok && status.Signaled() {
		return 128 + int(status.Signal())
	}
	return exitErr.ExitCode()
}

const (
	defaultIdleMinutes = 10
	maxIdleMinutes     = 1440
	defaultIdleStep    = 60 * time.Second
	defaultStopGrace   = 10 * time.Second
	zetaDevName        = "zeta-dev"
	devDefaultModel    = "claude-haiku-5-5"
)

// cacheRoot 返回本包的缓存根目录 ~/.cache/<name>。
func cacheRoot(home, name string) string {
	return filepath.Join(home, ".cache", cmp.Or(name, "zeta"))
}

// HostsDir 返回本包的托管目录根路径 ~/.cache/<name>/hosts。
func HostsDir(home, name string) string {
	return filepath.Join(cacheRoot(home, name), "hosts")
}

// HostDir 返回单个托管目录的路径 ~/.cache/<name>/hosts/<key>。
func HostDir(home, name, key string) string {
	return filepath.Join(HostsDir(home, name), key)
}

// validKey 检查托管标识是否合法：非空、不以点开头、不含路径分隔符。
func validKey(key string) bool {
	return key != "" && !strings.HasPrefix(key, ".") && !strings.ContainsAny(key, "/\\")
}

// parsedLaunchArgs 记录从 CLI 参数中提取出的控制标记。
type parsedLaunchArgs struct {
	args   []string
	resume string
	fork   bool
	model  bool
	relay  bool
}

// parseLaunchArgs 解析并规范化 CLI 启动参数。
// 若环境里已配置 ANTHROPIC_BASE_URL 且参数开头是 --settings <path>，去掉这一对以用户环境为准。
func parseLaunchArgs(raw []string, anthropicBaseURL string) parsedLaunchArgs {
	args := append([]string(nil), raw...)
	if anthropicBaseURL != "" && len(args) >= 2 && args[0] == "--settings" {
		args = args[2:]
	}
	res := parsedLaunchArgs{args: args}
	prev := ""
	for _, a := range args {
		if prev == "--resume" {
			res.resume = a
		}
		switch a {
		case "--fork-session":
			res.fork = true
		case "--model":
			res.model = true
		case "--settings":
			res.relay = true
		}
		prev = a
	}
	if res.fork {
		res.resume = ""
	}
	return res
}

// resolveClaudeLaunch 决定 claude harness 要执行的程序与最终参数，应用测试版假 Claude 与 Haiku 默认模型规则。
func resolveClaudeLaunch(home, name string, p parsedLaunchArgs) (string, []string) {
	bin := "claude"
	args := append([]string(nil), p.args...)
	if name != zetaDevName {
		return bin, args
	}
	scenario := filepath.Join(home, ".config", zetaDevName, "fake-claude", "scenario.jsonl")
	if _, err := os.Stat(scenario); err == nil {
		return filepath.Join(home, ".config", zetaDevName, "fake-claude", "fake-claude.sh"), args
	}
	if p.resume == "" && !p.fork && !p.model && !p.relay {
		args = append(args, "--model", devDefaultModel)
	}
	return bin, args
}

// resolveHostLang 计算给托管 CLI 使用的 LANG：优先 ZETA_LANG，其次 /etc/default/locale；
// 若为空、C/POSIX 或本机未安装该 locale，则回退为 C.UTF-8。
func resolveHostLang(zetaLang, defaultLocalePath string, localeList func() ([]string, error)) string {
	l := strings.TrimSpace(zetaLang)
	if l == "" {
		l = readDefaultLocale(defaultLocalePath)
	}
	if isFallbackLocale(l) {
		return "C.UTF-8"
	}
	if localeList == nil {
		localeList = systemLocales
	}
	installed, err := localeList()
	if err != nil {
		return l
	}
	want := normalizeLocaleName(l)
	for _, item := range installed {
		if normalizeLocaleName(item) == want {
			return l
		}
	}
	return "C.UTF-8"
}

func isFallbackLocale(l string) bool {
	return l == "" || l == "C" || strings.HasPrefix(l, "C.") || l == "POSIX"
}

func normalizeLocaleName(s string) string {
	return strings.ReplaceAll(strings.ToLower(strings.TrimSpace(s)), "-", "")
}

func readDefaultLocale(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		line = strings.TrimPrefix(line, "export ")
		if val, ok := strings.CutPrefix(line, "LANG="); ok {
			return strings.Trim(strings.TrimSpace(val), `"'`)
		}
	}
	return ""
}

func systemLocales() ([]string, error) {
	out, err := exec.Command("locale", "-a").Output()
	if err != nil {
		return nil, err
	}
	return strings.Split(string(out), "\n"), nil
}

// ReadIdleLimit 读取闲置轮数上限（0 表示永不自动退出）。
// 优先读 ~/.config/<name>/idle-minutes，无效时回退到 ZETA_IDLE_LIMIT，最后默认 10。
func ReadIdleLimit(home, name string) int {
	p := filepath.Join(home, ".config", cmp.Or(name, "zeta"), "idle-minutes")
	if data, err := os.ReadFile(p); err == nil {
		if n, err := strconv.Atoi(strings.TrimSpace(string(data))); err == nil && n >= 0 && n <= maxIdleMinutes {
			return n
		}
	}
	if raw := strings.TrimSpace(os.Getenv("ZETA_IDLE_LIMIT")); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n >= 0 {
			return n
		}
	}
	return defaultIdleMinutes
}

// readIdleStep 读取闲置检查周期（默认 60 秒；ZETA_IDLE_STEP 支持秒数或小数秒）。
func readIdleStep() time.Duration {
	raw := strings.TrimSpace(os.Getenv("ZETA_IDLE_STEP"))
	if raw == "" {
		return defaultIdleStep
	}
	sec, err := strconv.ParseFloat(raw, 64)
	if err != nil || sec <= 0 {
		return defaultIdleStep
	}
	return time.Duration(sec * float64(time.Second))
}

// readStopGrace 读取发送 end_session 后等待进程自行退出的宽限时长（默认 10 秒）。
func readStopGrace() time.Duration {
	raw := strings.TrimSpace(os.Getenv("ZETA_STOP_GRACE"))
	if raw == "" {
		return defaultStopGrace
	}
	sec, err := strconv.ParseFloat(raw, 64)
	if err != nil || sec <= 0 {
		return defaultStopGrace
	}
	return time.Duration(sec * float64(time.Second))
}

// buildChildEnv 构造子进程环境变量：补充 PATH 中的 ~/.local/bin、LANG、ZETA_HOST，
// 以及 claude 的 CLAUDE_CODE_ENABLE_TODO_TOOLS=1（外部未显式设置时）。
func buildChildEnv(base []string, home, name, key, harness, lang string) []string {
	env := make([]string, 0, len(base)+4)
	hasTodoTools := false
	hasPath := false
	localBin := filepath.Join(home, ".local", "bin")
	for _, kv := range base {
		k, v, ok := strings.Cut(kv, "=")
		if !ok {
			continue
		}
		switch k {
		case "LANG", "ZETA_HOST":
			continue
		case "CLAUDE_CODE_ENABLE_TODO_TOOLS":
			if v != "" {
				hasTodoTools = true
			} else {
				continue
			}
		case "PATH":
			hasPath = true
			if !pathContains(v, localBin) {
				v = v + ":" + localBin
			}
			kv = "PATH=" + v
		}
		env = append(env, kv)
	}
	if !hasPath {
		env = append(env, "PATH="+localBin)
	}
	env = append(env, "LANG="+lang)
	env = append(env, "ZETA_HOST="+cmp.Or(name, "zeta")+"/"+key)
	if sessionproto.NormalizeHarness(harness) == sessionproto.HarnessClaude && !hasTodoTools {
		env = append(env, "CLAUDE_CODE_ENABLE_TODO_TOOLS=1")
	}
	return env
}

func pathContains(pathVal, dir string) bool {
	for _, p := range filepath.SplitList(pathVal) {
		if p == dir {
			return true
		}
	}
	return false
}
