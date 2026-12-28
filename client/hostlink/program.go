package hostlink

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"log"
	"strings"
	"sync"
	"time"

	"github.com/dzshzx/Zeta/client/sshlink"
)

// ZetaHelper 是程序名，也是装好的文件名的前缀（装新版时按前缀删旧版，所以程序名彼此不能是对方的前缀）。
const ZetaHelper = "zeta-helper"

// ZetaPhoneUse 是独立手机工具 MCP 服务器软链接名，与 zeta-helper 指向同一份最新可执行文件。
const ZetaPhoneUse = "zeta-phone-use"

// ZetaPeers 是跨对话互通 MCP 服务器软链接名，与 zeta-helper 指向同一份最新可执行文件。
const ZetaPeers = "zeta-peers"

// HelperLinks 是装 zeta-helper 时建的、指向最新版的不带版本的链接名；设备测试 HelperInstallTest 的 LINKS 照它核对。
var HelperLinks = []string{ZetaHelper, ZetaPhoneUse, ZetaPeers}

// KeptVersions 是装新版时每个程序留几份（连刚装的在内，按装的先后留最近的，见 InstallCommand）。
const KeptVersions = 2

// Missing 是没装时 Program.Command 的退出码；标准错误里有一行“<程序名>-missing <uname -m>”。
const Missing = 97

// Arches 是带着的两份程序的 CPU 架构（GOARCH 的写法），先后也是算版本时的先后。
var Arches = []string{"arm64", "amd64"}

// Program 是带到设备上跑的 Go 程序（zeta-helper），带 arm64、amd64 两份。
// 程序不随每条命令传：第一次用时装到那边的 ~/.cache/<ZETA_NAME>/bin/<程序名>-<版本>，之后直接执行装好的。版本是两份程序内容的哈希，
// 各端都经 Ensure 装，装到同一路径、守同一套留几份和链接的规则。
// 装的时候那边先自己下载（Download 给了地址时），下不动再由这一头传过去，见 Ensure。
type Program struct {
	Name    string
	Version string
	// Build 是单调递增构建号（通常为构建提交时刻 Unix 秒，0 表示未声明）：安装 zeta-helper 时写入
	// $HOME/.cache/<linuxName>/.zeta-helper.build，只有新构建号 >= 已记录构建号（或当前软链目标失效）时
	// 才更新 HelperLinks 软链，防止旧版客户端（如 v9 ↔ v10+）降级覆盖软链。
	Build int64
	// Download 是程序某个架构（Arches 里的写法）的下载地址：内容是那一份 gzip 压过的。没有地方下的（不是正式发版的构建）是 nil。
	// 下来的按这一头带着的那一份的哈希核对，对不上的不装。
	Download func(arch string) string

	binaries map[string][]byte
	packed   *packedCache
	queues   sync.Map
}

type packedEntry struct {
	once sync.Once
	data []byte
	err  error
}

type packedCache struct {
	entries sync.Map
}

// NewProgram 是由 binaries（键是 Arches 里的架构，arm64、amd64 各一份）组成的程序 name。
func NewProgram(name string, binaries map[string][]byte) *Program {
	h := sha256.New()
	for _, arch := range Arches {
		h.Write(binaries[arch])
	}
	return &Program{Name: name, Version: hex.EncodeToString(h.Sum(nil))[:16], binaries: binaries, packed: &packedCache{}}
}

// Clone 复制一个独立的 Program 实例：共享只读 binaries 映射与懒压缩缓存，拷贝 Name、Version 与 Download，
// 使用全新的排队状态（queues），供测试模板安全复用而不互相污染可变字段。
func (p *Program) Clone() *Program {
	if p == nil {
		return nil
	}
	return &Program{
		Name:     p.Name,
		Version:  p.Version,
		Build:    p.Build,
		Download: p.Download,
		binaries: p.binaries,
		packed:   p.packed,
	}
}

func (p *Program) packedBinary(arch string, binary []byte) ([]byte, error) {
	if p.packed == nil {
		return gzipped(binary)
	}
	val, _ := p.packed.entries.LoadOrStore(arch, &packedEntry{})
	entry := val.(*packedEntry)
	entry.once.Do(func() {
		entry.data, entry.err = gzipped(binary)
	})
	return entry.data, entry.err
}

// RelativePath 是装好的程序相对那边家目录的路径，linuxName 是 Zeta 在那边的目录名（ZETA_NAME）。
func (p *Program) RelativePath(linuxName string) string {
	return ".cache/" + linuxName + "/bin/" + p.Name + "-" + p.Version
}

func (p *Program) baseDir(linuxName string) string { return `"$HOME/.cache/` + linuxName + `"` }
func (p *Program) file(linuxName string) string {
	return `"$HOME/` + p.RelativePath(linuxName) + `"`
}

func (p *Program) check(linuxName string) string {
	return "f=" + p.file(linuxName) + `; [ -x "$f" ] || ` + p.missingCheck()
}

func (p *Program) missingCheck() string {
	return `{ echo "` + p.Name + `-missing $(uname -m)" >&2; exit ` + fmt.Sprint(Missing) + "; }"
}

// ensureCheck 是 EnsureContext 用的远端检查命令：目标版本不存在或不可执行时仍返回 Missing；
// 对 zeta-helper，若目标版本已存在但 HelperLinks 软链被旧客户端降级覆盖、缺失或 .zeta-helper.build 落后，
// 且满足单调构建号守卫（Build >= 已记录构建号或主软链目标失效），则在跨进程锁保护下原子自愈软链与构建号；
// 正常已对齐或当前客户端构建号更旧时走无锁无写入快路径。
func (p *Program) ensureCheck(linuxName string) string {
	if p.Name != ZetaHelper {
		return p.check(linuxName)
	}
	target := p.Name + "-" + p.Version
	build := max(int64(0), p.Build)
	buildStr := fmt.Sprint(build)
	missing := p.missingCheck()
	probe := readBuildSnippet() +
		`ok=0; if [ -e "$d/` + ZetaHelper + `" ] && [ ` + buildStr + ` -eq "$cb" ] && [ -r "$b" ]; then ` + linksMatchSnippet(target) + `fi; `
	needRepair := `[ ! -e "$d/` + ZetaHelper + `" ] || [ ` + buildStr + ` -gt "$cb" ] || { [ ` + buildStr + ` -eq "$cb" ] && { [ ! -r "$b" ] || [ "$ok" -eq 0 ]; }; }`
	return "f=" + p.file(linuxName) + `; [ -x "$f" ] || ` + missing + `; ` +
		`p=` + p.baseDir(linuxName) + `; d="$p/bin"; b="$p/.` + p.Name + `.build"; ` +
		probe +
		`if ` + needRepair + `; then ` +
		remoteLockPrelude(p.Name, "") +
		remoteLockAcquire(ensureLockWaitSecs, `echo '`+p.Name+` 等待锁超时' >&2; `) +
		`[ -x "$f" ] || ` + missing + `; ` +
		probe +
		`if ` + needRepair + `; then ` +
		updateHelperLinksSnippet(p.Name, target, build) +
		`fi; fi`
}

func remoteLockPrelude(name, extraCleanup string) string {
	return `lf="$p/.` + name + `.lock"; ld="$p/.` + name + `.lock.d"; hl=""; l=""; bt=""; ` +
		`trap '` + extraCleanup + `[ -n "$l" ] && rm -f "$l"; [ -n "$bt" ] && rm -f "$bt"; [ -n "$hl" ] && rmdir "$ld" 2>/dev/null || true' EXIT; ` +
		`trap 'exit 1' HUP INT TERM; `
}

func remoteLockAcquire(waitSecs int, onTimeout string) string {
	fail := "exit 1"
	if onTimeout != "" {
		fail = "{ " + onTimeout + "exit 1; }"
	}
	waitCmd := func(cmd string) string {
		return `step=0.1; max=` + fmt.Sprint(waitSecs*10) + `; sleep 0.1 2>/dev/null || { step=1; max=` + fmt.Sprint(waitSecs) + `; }; i=0; while ! ` + cmd + ` 2>/dev/null; do i=$((i + 1)); [ "$i" -ge "$max" ] && ` + fail + `; sleep "$step"; done;`
	}
	return `if command -v flock >/dev/null 2>&1; then ` +
		`exec 9>"$lf" || exit 1; ` +
		`if flock --version >/dev/null 2>&1; then flock -w ` + fmt.Sprint(waitSecs) + ` 9 || ` + fail + `; ` +
		`else ` + waitCmd("flock -n 9") + ` fi; ` +
		`else ` + waitCmd(`mkdir "$ld"`) + ` hl=1; fi; `
}

func readBuildSnippet() string {
	return `cb=0; if [ -r "$b" ]; then rb=$(cat "$b" 2>/dev/null || true); case "$rb" in ''|*[!0-9]*) ;; *) cb=$rb ;; esac; fi; `
}

func linksMatchSnippet(target string) string {
	links := strings.Join(HelperLinks, " ")
	return `ok=1; for n in ` + links + `; do [ "$(readlink "$d/$n" 2>/dev/null || true)" = "` + target + `" ] || { ok=0; break; }; done; `
}

func updateHelperLinksSnippet(name, target string, build int64) string {
	links := strings.Join(HelperLinks, " ")
	return `for n in ` + links + `; do l="$d/.$n.link.$$"; ln -sfn "` + target + `" "$l" && mv -f "$l" "$d/$n" || exit 1; l=""; done; ` +
		`bt=$(mktemp "$p/.` + name + `.build.XXXXXX") && printf '%s\n' "` + fmt.Sprint(build) + `" > "$bt" && mv -f "$bt" "$b" || exit 1; bt=""; `
}

// Command 是跑子命令 sub 的那一行，参数逐个加引号：装好了就执行，没装就报架构、以 Missing 退出。linuxName 同 RelativePath。
func (p *Program) Command(linuxName, sub string, args ...string) string {
	var b strings.Builder
	b.WriteString(p.check(linuxName) + `; exec "$f" ` + sub)
	for _, a := range args {
		b.WriteString(" " + Quote(a))
	}
	return b.String()
}

// InstallCommand 把经标准输入传来的程序 binary（gzip 压过的）装上，做法见 installScript。
// 拼出的命令格式由 testdata/install-command.txt 固定，修改命令时同步更新该测试夹具。
func (p *Program) InstallCommand(linuxName string, binary []byte) string {
	return p.installScript(linuxName, binary, "")
}

// DownloadCommand 让那边自己从 url 下载程序 binary（gzip 压过的）装上，做法见 installScript。有 curl 用 curl：连不上十秒放弃，
// 连着十秒不到 slowestDownload 也放弃（那样多半不如这一头传）；没有就用 wget。要在登录 shell 里跑：那边的代理设置在登录配置里。
func (p *Program) DownloadCommand(linuxName string, binary []byte, url string) string {
	u := Quote(url)
	return p.installScript(linuxName, binary, "if command -v curl >/dev/null 2>&1; then "+
		"curl -fsSL --connect-timeout 10 --speed-time 10 --speed-limit "+fmt.Sprint(slowestDownload)+" "+u+"; else wget -qO- -T 10 "+u+"; fi | ")
}

// installScript 是装程序 binary 的那一行：source（一条把内容写到管道的命令，空是读标准输入）给的是 gzip 压过的程序，解开写进同一目录下的
// 临时文件，核对哈希（没传完、下错了的不装），随后在远端跨进程锁（优先 flock，无 flock 时降级为 POSIX mkdir 锁，锁与构建号元数据
// 均放在 bin/ 上级目录以保持 bin/ 目录洁净）保护下原子改名成正式文件名：
//   - 对 zeta-helper 执行单调构建号守卫（Build >= 已记录构建号或主软链目标缺失时才原子切换 HelperLinks 软链并更新 .zeta-helper.build），
//     防止多版本客户端混连时旧构建号降级覆盖软链；
//   - 清理超过 KeptVersions 的更早版本时，用 readlink 收集全部 HelperLinks 当前指向的目标并跳过删除，同时保留刚装好的版本，
//     避免软链所指版本因 mtime 较旧被误删。
//
// 留两份：同一台主机上两个版本的客户端（手机升级了、桌面版还没升）各用各的，不会互相删掉对方的版本、每次调用都重新装一遍。
// 临时文件与降级锁目录在退出时清理：没装成、到时限被结束（sshlink.Limited 的 timeout 发 TERM）都不留下。
func (p *Program) installScript(linuxName string, binary []byte, source string) string {
	sum := sha256.Sum256(binary)
	file := p.file(linuxName)
	build := max(int64(0), p.Build)
	lockAcquire := remoteLockAcquire(installLockWaitSecs, "")

	linkAndProtect := `keep=":"; `
	if p.Name == ZetaHelper {
		target := p.Name + "-" + p.Version
		links := strings.Join(HelperLinks, " ")
		linkAndProtect = `b="$p/.` + p.Name + `.build"; ` +
			readBuildSnippet() +
			`if [ ! -e "$d/` + ZetaHelper + `" ] || [ ` + fmt.Sprint(build) + ` -ge "$cb" ]; then ` +
			updateHelperLinksSnippet(p.Name, target, build) +
			`fi; ` +
			`keep=":"; for n in ` + links + `; do rt=$(readlink "$d/$n" 2>/dev/null || true); [ -n "$rt" ] && keep="$keep${rt##*/}:"; done; `
	}

	prune := `ls -t "$d"/` + p.Name + `-* 2>/dev/null | tail -n +` + fmt.Sprint(KeptVersions+1) +
		` | while IFS= read -r o; do [ "$o" = ` + file + ` ] && continue; case "$keep" in *":${o##*/}:"*) continue ;; esac; rm -f "$o"; done; `

	return "p=" + p.baseDir(linuxName) + `; d="$p/bin"; mkdir -p "$d" && t=$(mktemp "$d/.` + p.Name + `.XXXXXX") || exit 1; ` +
		remoteLockPrelude(p.Name, `[ -n "$t" ] && rm -f "$t"; `) +
		"if " + source + `gzip -dc > "$t" && [ "$(sha256sum < "$t")" = "` + hex.EncodeToString(sum[:]) + `  -" ] && chmod 755 "$t"; then ` +
		lockAcquire +
		`mv -f "$t" ` + file + ` || exit 1; t=""; ` +
		linkAndProtect +
		prune +
		`else echo '` + p.Name + ` 没有完整传过去' >&2; exit 1; fi`
}

const (
	checkLimit          = time.Minute
	installLockWaitSecs = 60
	ensureLockWaitSecs  = 15
	// slowestDownload 是那边自己下载时最低的速度（字节每秒），curl 连着十秒低于它就放弃，改由这一头传。
	slowestDownload = 64 << 10
	// downloadSetup 是那边自己下载时除了收内容以外的工夫：起登录 shell、连下载站（curl 最多等十秒）、解开核对。
	downloadSetup = 30 * time.Second
	// slowestUplink 是算传程序的时限时当作最慢的上行速度（字节每秒）：蜂窝信号差时只有几十 KB/s，时限跟着要传的大小走。
	// 连接真断了由保活发现（见 sshlink 的 keepalive），不靠这个时限。
	slowestUplink = 16 << 10
)

// Ensure 确认 s 那台上装好了 p（没装就装上）：要自己起进程（serve）之前用。装好了是退出码 0 的结果。
// 装的时候那边先自己从 Download 的地址下载：主机的网络通常比这一头（手机的蜂窝网络）快得多。下不动（没有地址、那边连不上下载站、
// 太慢）再由这一头把带着的那一份压缩后传过去。同一台上同时要装的排队，后到的等前一个装完直接用：不然会话列表、对话的几条连接各传一遍，
// 挤在同一条上行上。
func (p *Program) Ensure(s Shell) (sshlink.Result, error) {
	return p.EnsureContext(context.Background(), s)
}

// EnsureContext 同 Ensure，ctx 取消时中止在途探测与安装。
func (p *Program) EnsureContext(ctx context.Context, s Shell) (sshlink.Result, error) {
	check := func() (sshlink.Result, error) { return s.Run(ctx, p.ensureCheck(s.Name), nil, checkLimit, true) }
	first, err := check()
	if err != nil {
		return first, err
	}
	if _, missing := p.missingOn(first); !missing {
		return first, nil
	}
	queue, _ := p.queues.LoadOrStore(s.DisplayName()+"\x00"+s.Name, &sync.Mutex{})
	queue.(*sync.Mutex).Lock()
	defer queue.(*sync.Mutex).Unlock()
	again, err := check()
	if err != nil {
		return again, err
	}
	machine, missing := p.missingOn(again)
	if !missing {
		return again, nil
	}
	arch := archOf(machine)
	binary := p.binaries[arch]
	if binary == nil {
		return sshlink.Result{Code: Missing, Stderr: p.Name + " 没有这台机器（" + machine + "）能用的版本"}, nil
	}
	if installed, err := p.installContext(ctx, s, arch, binary); err != nil || installed.Code != 0 {
		return installed, err
	}
	return check()
}

func (p *Program) installContext(ctx context.Context, s Shell, arch string, binary []byte) (sshlink.Result, error) {
	packed, err := p.packedBinary(arch, binary)
	if err != nil {
		return sshlink.Result{}, err
	}
	if p.Download != nil {
		if url := p.Download(arch); url != "" {
			// 时限跟着要下的大小走：按 curl 不放弃的最低速度也下得完，不在快下完时被结束、白等一场再改由这一头传
			limit := downloadSetup + time.Duration(len(packed))*time.Second/slowestDownload
			r, err := s.Run(ctx, p.DownloadCommand(s.Name, binary, url), nil, limit, false)
			if err != nil || r.Code == 0 || s.LinkProblem(r) != "" {
				return r, err
			}
			log.Printf("host: %s 在「%s」上没下载成，改由这一头传：%s", p.Name, s.DisplayName(), downloadFailure(r))
		}
	}
	limit := time.Minute + time.Duration(len(packed))*time.Second/slowestUplink
	r, err := s.Run(ctx, p.InstallCommand(s.Name, binary), packed, limit, true)
	if err != nil || r.Code == 0 || s.LinkProblem(r) != "" {
		return r, err
	}
	why := strings.TrimSpace(r.Stderr)
	if r.TimedOut {
		why = fmt.Sprintf("传了 %d 分钟还没传完，网络太慢", int(limit.Minutes()))
	}
	r.Stderr = "装 " + p.Name + " 没成功：" + why
	return r, nil
}

func downloadFailure(r sshlink.Result) string {
	if r.TimedOut {
		return "超时"
	}
	var lines []string
	for _, line := range strings.Split(r.Stderr, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			lines = append(lines, line)
		}
	}
	return orDefault(strings.Join(lines, "；"), fmt.Sprintf("退出码 %d", r.Code))
}

func gzipped(data []byte) ([]byte, error) {
	var b bytes.Buffer
	w := gzip.NewWriter(&b)
	if _, err := w.Write(data); err != nil {
		return nil, err
	}
	if err := w.Close(); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

// missingOn：r 是“没装”的话，那台的 uname -m。
func (p *Program) missingOn(r sshlink.Result) (machine string, missing bool) {
	if r.Code != Missing {
		return "", false
	}
	for _, line := range strings.Split(r.Stderr, "\n") {
		if rest, ok := strings.CutPrefix(strings.TrimSpace(line), p.Name+"-missing "); ok {
			return strings.TrimSpace(rest), true
		}
	}
	return "", false
}

// archOf 是 uname -m 报的 machine 对应哪一份；不认识的是空。
func archOf(machine string) string {
	switch machine {
	case "aarch64", "arm64":
		return "arm64"
	case "x86_64", "amd64":
		return "amd64"
	}
	return ""
}

// HelperRuns：uname -sm 报的 system 上 zeta-helper 跑得起来（Linux，CPU 是 arm64 或 x86-64）。
func HelperRuns(system string) bool {
	i := strings.LastIndex(system, " ")
	return strings.HasPrefix(system, "Linux ") && archOf(system[i+1:]) != ""
}
