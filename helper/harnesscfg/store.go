// Package harnesscfg 读写这台主机上各 CLI 工具（Antigravity CLI、Codex CLI）自身的配置：
// 规则文件、Skills、Subagent、新对话默认、工具权限、插件、钩子与 MCP 服务器。
// zeta-helper 核心的 config.* 方法（helper/internal/configrpc）经它操作主机配置文件。
package harnesscfg

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/dzshzx/Zeta/helper/atomicfile"
	"github.com/dzshzx/Zeta/helper/filelock"
	"github.com/dzshzx/Zeta/helper/harnesscfg/agyparse"
	"github.com/dzshzx/Zeta/helper/harnessdef"
	"github.com/dzshzx/Zeta/helper/internal/fsutil"
	"github.com/dzshzx/Zeta/helper/locales"
)

// 没成功的操作：Zeta 自己说的是 *locales.Error（核心按发请求的客户端的语言出字），CLI、MCP 服务器原样给的话是 *Error。
// 两种都不含 Token（maskErr）。

// Error 是 CLI 或 MCP 服务器原样给的出错（不翻译）。
type Error struct{ msg string }

func (e *Error) Error() string { return e.msg }

func rawError(text string) error { return &Error{text} }

// maskErr 把 err 里出现的 secrets 打码：原话的 *Error 和 *locales.Error 的字符串参数；别的出错原样返回。
func maskErr(err error, secrets []string) error {
	var raw *Error
	if errors.As(err, &raw) {
		return rawError(mask(raw.msg, secrets))
	}
	if said, ok := errors.AsType[*locales.Error](err); ok {
		masked := *said
		masked.Args = make(map[string]any, len(said.Args))
		for k, v := range said.Args {
			if s, ok := v.(string); ok {
				v = mask(s, secrets)
			}
			masked.Args[k] = v
		}
		return &masked
	}
	return err
}

// ErrConflict：文件在读到之后被别人改过（多半是在对话里改的），这次没写。
var ErrConflict = errors.New("文件已经被改过了")

// MaxText 是记忆、Subagent 这类文本文件能读写的上限。
const MaxText = 1 << 20

const defaultTimeout = time.Minute

// Store 是家目录 home 下的 Antigravity（agy）或 Codex 配置。
type Store struct {
	relayModel string // 仅 withEffectiveModel 的请求副本持有本次读取的中转模型。
	relayOn    bool   // 仅 withEffectiveModel 的请求副本持有本次读取的中转启用态（即使默认模型留空）。
	home       string
	lang       string                 // 结果里 Zeta 自己写的说明（工具权限页的工具说明、MCP 遮蔽与批量摘要）用这个语言，见 In
	spec       *harnessSpec           // specs 里的一份
	opts       Options                // 外层注入的中转与探测回调
	agyCat     *agyparse.ModelCatalog // 仅 prepareAgyCatalog 的请求副本持有：进锁之前取好的 Antigravity 模型目录。
	agyProbe   *agyCatalogProber      // 同一 Store 及其派生副本共享的 Antigravity 目录探测去重器
}

// New 是家目录 home 下新建默认工具（harnessdef.DefaultNew()）的配置。
func New(home string) *Store {
	return NewWithOptions(home, Options{})
}

// NewWithOptions 是带外层回调选项的配置存储。
func NewWithOptions(home string, opts Options) *Store {
	return &Store{
		home:     strings.TrimRight(home, "/"),
		spec:     specs[harnessdef.DefaultNew()],
		opts:     opts,
		agyProbe: newAgyCatalogProber(opts.ProbeAgyModels),
	}
}

// In 是同一份配置，结果里 Zeta 自己写的说明用语言 lang（发请求的客户端的语言，core.Client.Lang）。出错不用它：
// 出错是 *locales.Error，由核心按连接的语言出字。
func (s *Store) In(lang string) *Store {
	c := *s
	c.lang = lang
	return &c
}

// ForHarness 返回读写指定 harness（仅认 "agy" / "codex"）配置的 Store；缺失或未知一律 fail-closed 报错。
func (s *Store) ForHarness(harness string) (*Store, error) {
	h, err := harnessdef.Lookup(harness)
	if err != nil {
		return nil, err
	}
	c := *s
	c.spec = specs[h]
	return &c, nil
}

// Harness 是这份配置所属的工具。
func (s *Store) Harness() harnessdef.Harness { return s.spec.Harness }

func (s *Store) settingsDisplayPath() string { return s.spec.Info().Files.Settings }

func (s *Store) unsupportedConfigErr() error {
	return locales.Err("errConfigUnsupported", "tool", s.spec.DisplayName())
}

// Home 是家目录。
func (s *Store) Home() string {
	if s.home == "" {
		return "/"
	}
	return s.home
}

// Document 是读到的一个文本文件。SHA 是读到时内容的 sha256，写回时用它判断中间有没有被别人改过；文件不存在时为空。
type Document struct {
	Content string `json:"content"`
	SHA     string `json:"sha"`
	Exists  bool   `json:"exists"`
}

func readHead(path string, limit int64) (head []byte, size int64, ok bool) {
	return agyparse.ReadHead(path, limit)
}

func load(path string, limit int) (Document, error) {
	data, _, ok := readHead(path, int64(limit)+1)
	if !ok {
		return Document{}, nil
	}
	if len(data) > limit {
		return Document{}, locales.Err("cfgFileTooBig", "mib", limit>>20)
	}
	return Document{Content: string(data), SHA: sha256Hex(data), Exists: true}, nil
}

type writeOptions struct {
	expectedSHA string
	force       bool
	private     bool
	removeAfter string
}

// storeFile 拿着 path 的锁核对并写回一个文件。
func (s *Store) storeFile(path string, content []byte, opts writeOptions) (sha string, err error) {
	err = withConfigLock(s.Home(), path, func() error {
		sha, err = storeFileLocked(path, content, opts)
		return err
	})
	return sha, err
}

// withConfigLock 拿着配置文件（或目录）path 的锁运行 fn，锁不可重入。
func withConfigLock(home, path string, fn func() error) error {
	unlock, err := filelock.LockFile(configLockPath(home, path))
	if err != nil {
		return locales.Err("cfgWriteFailed", "reason", pathReason(err))
	}
	defer unlock()
	return fn()
}

// configLockPath 是改 path 时拿的锁文件：按 path 解引后的真实路径区分，集中放在 ~/.local/state 下，
// 不在工具的配置目录和用户的项目里留额外的文件。命令行工具自己不认这把锁，写回前另核对内容。
func configLockPath(home, path string) string {
	real := fsutil.RealPath(path)
	name := strings.TrimPrefix(filepath.Base(real), ".") + "-" + sha256Hex([]byte(real))[:16] + ".lock"
	return filepath.Join(home, ".local", "state", "zeta-config-locks", name)
}

// storeFileLocked 核对并写回 path，调用方拿着它的锁（见 withConfigLock）。
func storeFileLocked(path string, content []byte, opts writeOptions) (string, error) {
	target := path
	if real, err := filepath.EvalSymlinks(path); err == nil {
		target = real
	}
	dir := filepath.Dir(target)
	if err := os.MkdirAll(dir, 0o777); err != nil {
		return "", locales.Err("cfgDirOrDelete")
	}
	st, statErr := os.Stat(target)
	if !opts.force {
		var cur string
		if statErr == nil {
			data, err := os.ReadFile(target)
			if err != nil {
				return "", locales.Err("cfgCantRead", "name", filepath.Base(target))
			}
			cur = sha256Hex(data)
		} else if !errors.Is(statErr, fs.ErrNotExist) {
			return "", locales.Err("cfgCantRead", "name", filepath.Base(target))
		}
		if cur != opts.expectedSHA {
			return "", ErrConflict
		}
	}
	if opts.private {
		if err := atomicfile.WriteDurable(target, content, 0o600); err != nil {
			return "", locales.Err("cfgWriteFailed", "reason", pathReason(err))
		}
		return sha256Hex(content), nil
	}
	tmp := filepath.Join(dir, "."+filepath.Base(target)+".zeta-"+strconv.Itoa(os.Getpid())+"-"+strconv.FormatUint(rand.Uint64(), 36))
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o666)
	if err != nil {
		return "", locales.Err("cfgWriteFailed", "reason", pathReason(err))
	}
	defer os.Remove(tmp)
	_, err = f.Write(content)
	if err == nil {
		err = f.Sync() // 换名前同步写盘：断电后是旧的或新的整份，不会是换了名的空文件
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return "", locales.Err("cfgWriteFailedSpace")
	}
	if statErr == nil {
		_ = os.Chmod(tmp, st.Mode().Perm())
	}
	if err := os.Rename(tmp, target); err != nil {
		return "", locales.Err("cfgReplaceFailed")
	}
	if opts.removeAfter != "" && opts.removeAfter != path {
		if err := os.Remove(opts.removeAfter); err != nil && !os.IsNotExist(err) {
			return "", locales.Err("cfgDeleteFailed", "reason", pathReason(err))
		}
	}
	return sha256Hex(content), nil
}

func pathReason(err error) locales.Msg {
	switch {
	case errors.Is(err, fs.ErrPermission):
		return locales.M("cfgNoPermission")
	case errors.Is(err, fs.ErrNotExist):
		return locales.M("cfgNoDirectory")
	}
	return locales.M("cfgNoSpace")
}

func sha256Hex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func lastLine(s string) string {
	lines := strings.Split(s, "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		if t := strings.TrimSpace(lines[i]); t != "" {
			return t
		}
	}
	return ""
}

func clip(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n])
}

func hasControl(s string) bool {
	for _, r := range s {
		if r < ' ' {
			return true
		}
	}
	return false
}

// loginCommand 是经登录 shell（bash -lc）跑的 script：要用登录配置里的 PATH 和环境变量（agy/codex 命令、MCP 配置引用的
// 变量）。$1… 是 args；HOME 是这份配置的家目录，extraEnv 追加在后面。
func (s *Store) loginCommand(ctx context.Context, script string, args []string, extraEnv []string) *exec.Cmd {
	return loginShellCommand(ctx, s.Home(), script, args, extraEnv, nil)
}

func loginShellCommand(ctx context.Context, home, script string, args, extraEnv, dropEnvKeys []string) *exec.Cmd {
	if home == "" {
		home = "/"
	}
	cmd := exec.CommandContext(ctx, "bash", append([]string{"-lc", script, "zeta"}, args...)...)
	env := make([]string, 0, len(os.Environ())+len(extraEnv)+1)
	for _, kv := range os.Environ() {
		if strings.HasPrefix(kv, "HOME=") || hasEnvKeyPrefix(kv, dropEnvKeys) {
			continue
		}
		env = append(env, kv)
	}
	cmd.Env = append(append(env, "HOME="+home), extraEnv...)
	if st, err := os.Stat(home); err == nil && st.IsDir() {
		cmd.Dir = home
	} else {
		cmd.Dir = os.TempDir()
	}
	cmd.WaitDelay = 2 * time.Second
	return cmd
}

func hasEnvKeyPrefix(kv string, keys []string) bool {
	for _, k := range keys {
		if strings.HasPrefix(kv, k+"=") {
			return true
		}
	}
	return false
}

func run(ctx context.Context, cmd *exec.Cmd, stdin []byte) (string, int, error) {
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	if stdin != nil {
		cmd.Stdin = bytes.NewReader(stdin)
	}
	err := cmd.Run()
	if ctx.Err() == context.DeadlineExceeded {
		return "", -1, locales.Err("cfgTimeout")
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return out.String(), exit.ExitCode(), nil
	}
	if err != nil {
		return "", -1, locales.Err("cfgBashFailed", "detail", err.Error())
	}
	return out.String(), 0, nil
}
