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
	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/hub/locales"
)

// OpenChat 起一条到设备 h 上 serve 的连接给对话用（和会话列表的订阅各用各的：对话开在哪台和侧栏列哪台无关）。
// 推来的对话推送（type 以 conv. 开头的行）、搜索的命中（sessions.match）和额度、账号的推送交给 push，每次连上时 serve 的招呼交给 hello（可以是 nil），
// 连上（空）、断开或连不上（原因）交给 problem，都在读的 goroutine 上调用；
// 请求用返回的连接（一个 *Serve）的 Call。首次就没连上时保持快速失败（RetryInitial=false），避免复用的目录/搜索/侧栏操作在主机离线时长时间阻塞；
// 成功后仍经 trackConnected 记录端点，供 WatchSessions 冷拆唤醒重试并通过 Hello 自动重开前台失败对话。
func (d *Devices) OpenChat(h sshlink.Host, push func(kind string, line []byte), hello func(hostlink.Hello), problem func(why string)) ChatLink {
	return d.startServe(h, false, true, hostlink.ServeOptions{
		Name:   "chat:" + h.ID,
		Device: d.Device,
		Hello:  hello,
		Message: func(kind string, line []byte) {
			if strings.HasPrefix(kind, "conv.") || strings.HasPrefix(kind, "phone.") || kind == "sessions.match" || kind == "quota.snapshot" || kind == coreapi.LoginSavedPush {
				push(kind, line)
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
// 和对话的推送挤在 OpenChat 那条上时，流式输出要排在它后面。两条是同一个 SSH 连接上的两个通道，各走各的。不收推送；
// 按需大块连接保持快速失败（RetryInitial=false），避免主机离线时阻塞至 ctx 超时并滞留空闲回收器。
func (d *Devices) OpenBulk(h sshlink.Host) ChatLink {
	return d.startServe(h, false, false, hostlink.ServeOptions{
		Name:    "bulk:" + h.ID,
		Device:  d.Device,
		Message: func(string, []byte) {},
		Problem: func(string) {},
	})
}

const dirCheckTimeout = 20 * time.Second

// CheckDir 看设备 h 上进不进得去目录 path（Claude Code 要在那里启动）：进不去时返回给人看的本地化错误（展示时按当前语言出字），
// 进得去返回 nil。查不成（连不上、超时）时返回第二个错误，调用方当作不知道，不拦。阻塞。
func (d *Devices) CheckDir(h sshlink.Host, path string) (error, error) {
	shell := d.shell(h)
	r, err := shell.Run(context.Background(), DirCheckCommand(path), nil, dirCheckTimeout, true)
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
