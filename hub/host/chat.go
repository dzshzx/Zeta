package host

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"time"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/client/sshlink"
	"github.com/dzshzx/Zeta/hub/locales"
	"github.com/egoist/mygo/i18n"
)

// OpenChat 起一条到设备 h 上 serve 的连接给对话用（和会话列表的订阅各用各的：对话开在哪台和侧栏列哪台无关）。
// 推来的对话推送（type 以 conv. 开头的行）和搜索的命中（sessions.match）交给 push，每次连上时 serve 的招呼交给 hello（可以是 nil），
// 连上（空）、断开或连不上（原因）交给 problem，都在读的 goroutine 上调用；
// 请求用返回的连接（一个 *Serve）的 Call。第一次就没连上时 Serve 停掉，Call 返回那次的原因，要再用得重新 OpenChat。
func (d *Devices) hasConnected(h sshlink.Host) bool {
	if h.ID == "" {
		return false
	}
	d.mu.Lock()
	ep, ok := d.everConnected[h.ID]
	d.mu.Unlock()
	return ok && ep == endpointOf(h)
}

func (d *Devices) markConnected(h sshlink.Host) {
	if h.ID == "" {
		return
	}
	d.mu.Lock()
	if d.everConnected == nil {
		d.everConnected = map[string]hostEndpoint{}
	}
	d.everConnected[h.ID] = endpointOf(h)
	d.mu.Unlock()
}

func (d *Devices) OpenChat(h sshlink.Host, push func(line []byte), hello func(hostlink.Hello), problem func(why string)) ChatLink {
	return hostlink.StartServe(hostlink.ServeOptions{
		Name:         "chat:" + h.ID,
		HostID:       h.ID,
		RetryInitial: d.hasConnected(h),
		Open: func(ctx context.Context) (*sshlink.Process, error) {
			shell, err := d.shell(h)
			if err != nil {
				return nil, err
			}
			return hostlink.OpenServeContext(ctx, shell, d.Helper)
		},
		Device: d.Device,
		Lang:   i18n.Locale,
		Hello: func(greet hostlink.Hello) {
			d.markConnected(h)
			if hello != nil {
				hello(greet)
			}
		},
		Message: func(kind string, line []byte) {
			if strings.HasPrefix(kind, "conv.") || strings.HasPrefix(kind, "phone.") || kind == "sessions.match" || kind == "quota.snapshot" {
				push(line)
			}
		},
		Problem: problem,
	})
}

// ThisDevice 是这台电脑的名字（Windows 的计算机名，os.Hostname），桌面版填进 Devices.Device：
// 别的客户端看到这里在用的对话被占着时说「在哪台设备的 Zeta 里」。查不到时为空，不报。
func ThisDevice() string {
	name, _ := os.Hostname()
	return name
}

// OpenBulk 另起一条到设备 h 上 serve 的连接，只取大块数据（sessions.image、sessions.export）：应答是一整行，几 MB 的
// 和对话的推送挤在 OpenChat 那条上时，流式输出要排在它后面。两条是同一个 SSH 连接上的两个通道，各走各的。不收推送。
func (d *Devices) OpenBulk(h sshlink.Host) ChatLink {
	return d.OpenChat(h, func([]byte) {}, nil, func(string) {})
}

// dirCheckTimeout 是查一个目录最多等多久。
const dirCheckTimeout = 20 * time.Second

// CheckDir 看设备 h 上进不进得去目录 path（Claude Code 要在那里启动）：进不去时返回给人看的本地化错误（展示时按当前语言出字），
// 进得去返回 nil。查不成（连不上、超时）时返回第二个错误，调用方当作不知道，不拦。阻塞。
func (d *Devices) CheckDir(h sshlink.Host, path string) (error, error) {
	shell, err := d.shell(h)
	if err != nil {
		return nil, err
	}
	r, err := shell.Run(DirCheckCommand(path), nil, dirCheckTimeout, true)
	if err != nil {
		return nil, err
	}
	if problem := shell.LinkProblem(r); problem != "" {
		return nil, errors.New(problem)
	}
	if r.TimedOut {
		name := shell.DisplayName()
		return nil, locales.Err(func() string { return locales.HostNoResponse(name) })
	}
	return DirProblem(r.Stdout, shell.DisplayName(), path), nil
}

// DirCheckCommand 是查目录 path 的那一行：输出 zeta_dir 加 ok、denied（没有权限）、file（是文件）或 missing（没有）。
func DirCheckCommand(path string) string {
	return "p=" + hostlink.Quote(path) + `; if [ -d "$p" ]; then if [ -r "$p" ] && [ -x "$p" ]; then k=ok; else k=denied; fi; ` +
		`elif [ -e "$p" ]; then k=file; else k=missing; fi; echo "zeta_dir $k"`
}

// DirProblem 把 DirCheckCommand 的输出换成给人看的本地化错误（展示时按当前语言出字，照 Kotlin 版的 CwdProblem）；进得去或认不出时是 nil。
func DirProblem(stdout, hostName, path string) error {
	for _, line := range strings.Split(stdout, "\n") {
		kind, ok := strings.CutPrefix(strings.TrimSpace(line), "zeta_dir ")
		if !ok {
			continue
		}
		switch kind {
		case "missing":
			return locales.Err(func() string { return locales.HostDirMissing(hostName, path) })
		case "file":
			return locales.Err(func() string { return locales.HostDirIsFile(path) })
		case "denied":
			return locales.Err(func() string { return locales.HostDirDenied(hostName, path) })
		}
		return nil
	}
	return nil
}

// ChatLink 是 OpenChat 给的对话连接：发请求、关掉。界面测试里换成假的（hubtest）。
type ChatLink interface {
	Call(ctx context.Context, method string, params map[string]any) (json.RawMessage, error)
	Close() error
}
