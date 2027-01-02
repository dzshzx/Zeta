package host

import (
	"bufio"
	"cmp"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/dzshzx/Zeta/helper/internal/fsutil"
	"github.com/dzshzx/Zeta/helper/sessionproto"
)

var envName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

func utf8Text(b []byte) string {
	start := 0
	for start < len(b) && !utf8.RuneStart(b[start]) {
		start++
	}
	return strings.ToValidUTF8(string(b[start:]), "")
}

func withNewline(line []byte) []byte {
	out := make([]byte, 0, len(line)+1)
	return append(append(out, line...), '\n')
}

const (
	defaultIdleStep  = 60 * time.Second
	defaultStopGrace = 10 * time.Second
)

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

// HostDirFromMark 解析 ZETA_HOST 标记（<pkg>/<key>），校验包名前缀与 key 合法性并返回对应托管目录路径。
func HostDirFromMark(home, mark string) (string, bool) {
	pkg, key, ok := strings.Cut(mark, "/")
	if !ok || !strings.HasPrefix(pkg, "zeta") || !validKey(key) {
		return "", false
	}
	return HostDir(home, pkg, key), true
}

func validKey(key string) bool {
	return key != "" && !strings.HasPrefix(key, ".") && !strings.ContainsAny(key, "/\\")
}

type parsedLaunchArgs struct {
	args   []string
	resume string
	fork   bool
	model  bool
}

// parseLaunchArgs 解析并规范化桥接启动参数，按 bridgekit.ParseFlags 同一套带值参数规则跳过选项值。
func parseLaunchArgs(raw []string) parsedLaunchArgs {
	args := append([]string(nil), raw...)
	res := parsedLaunchArgs{args: args}
	for i := 0; i < len(args); i++ {
		next := func() string {
			if i+1 < len(args) {
				i++
				return args[i]
			}
			return ""
		}
		switch args[i] {
		case "--resume":
			res.resume = next()
		case "--fork-session":
			res.fork = true
		case "--model":
			_ = next()
			res.model = true
		case "--cwd", "--fork-message-id", "--permission-mode", "--effort",
			"--append-system-prompt", "--title", "--agent", "--add-dir",
			"--cli-dir-name", "--worktree-root", "--settings", "--name":
			_ = next()
		}
	}
	if res.fork {
		res.resume = ""
	}
	return res
}

// resolveHostLang 计算给托管进程使用的 LANG：优先 ZETA_LANG，其次 /etc/default/locale；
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
// 优先读 ~/.config/<name>/settings.json 的 idle_minutes，缺失时兼容旧文件 idle-minutes，
// 均无效时回退到 ZETA_IDLE_LIMIT，最后默认 10。
func ReadIdleLimit(home, name string) int {
	dir := filepath.Join(home, ".config", cmp.Or(name, "zeta"))
	if data, err := fsutil.ReadRegularFile(filepath.Join(dir, "settings.json")); err == nil {
		var s struct {
			IdleMinutes *int `json:"idle_minutes"`
		}
		if json.Unmarshal(data, &s) == nil && s.IdleMinutes != nil && *s.IdleMinutes >= 0 && *s.IdleMinutes <= sessionproto.MaxIdleMinutes {
			return *s.IdleMinutes
		}
	}
	if data, err := fsutil.ReadRegularFile(filepath.Join(dir, "idle-minutes")); err == nil {
		if n, err := strconv.Atoi(strings.TrimSpace(string(data))); err == nil && n >= 0 && n <= sessionproto.MaxIdleMinutes {
			return n
		}
	}
	if raw := strings.TrimSpace(os.Getenv("ZETA_IDLE_LIMIT")); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n >= 0 {
			return n
		}
	}
	return sessionproto.DefaultIdleMinutes
}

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
