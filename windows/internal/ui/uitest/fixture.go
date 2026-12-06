package uitest

import (
	"encoding/json"
	"slices"
	"sync"
	"testing"

	"github.com/dzshzx/Zeta/client/sshlink"
	"github.com/dzshzx/Zeta/hub"
	"github.com/dzshzx/Zeta/hub/hubtest"
	"github.com/dzshzx/Zeta/hub/settings"
	"github.com/egoist/mygo"
)

// Hub 是不连设备的中枢：假设备（hubtest），后台的事当场跑完，设置在测试的临时目录里。还没 Start：调用方接好窗口再 Start。
func Hub(t testing.TB) (*hubtest.Devices, *hub.Hub) {
	t.Helper()
	s, err := settings.Load(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	d := hubtest.NewDevices()
	sync := func(f func()) { f() }
	h := hub.New(s, hub.Ports{Conn: d, Files: d, SSHConfig: d}, sync, sync)
	h.SearchDelay = 0
	return d, h
}

// AddHosts 加好名叫 names 的几台（假设备上找到的样子）。
func AddHosts(t testing.TB, h *hub.Hub, d *hubtest.Devices, names ...string) []sshlink.Host {
	t.Helper()
	var hosts []sshlink.Host
	for _, name := range names {
		x, err := h.AddHost(name, "", d.Found(name))
		if err != nil {
			t.Fatal(err)
		}
		hosts = append(hosts, x)
	}
	return hosts
}

// ServeChats 让假设备上的对话连接都连上，像假的 serve 那样答：conv.open 时推来录好的整份（OpenRecording），
// 别的请求照 answers 答（没给的答成功；config.models.read 答空的清单）。answers 之后改了也照改过的答。
func ServeChats(d *hubtest.Devices, answers map[string]string) {
	d.OnChat = func(l *hubtest.ChatLink) {
		l.Connect()
		l.OnCall(func(c hubtest.Call) (json.RawMessage, error) {
			if c.Method == "conv.take_recalled" {
				l.Push(`{"type":"conv.state","conv":"` + c.Conv() + `","recalled":null}`) // 核心取走以后清掉
			}
			if c.Method == "conv.open" {
				for _, line := range hubtest.Recorded(OpenRecording(c), c.Conv()) {
					l.Push(line)
				}
			}
			if r := answers[c.Method]; r != "" {
				return json.RawMessage(r), nil
			}
			if c.Method == "config.models.read" {
				return json.RawMessage(`{}`), nil
			}
			return nil, nil
		})
	}
}

// OpenRecording：接着旧会话打开时推重连那次录的（有历史），新对话推空的。
func OpenRecording(c hubtest.Call) string {
	if c.Str("session") != "" {
		return "reopened"
	}
	return "open"
}

// System 是测试用的碰系统的几样（chatpage.System）：选文件、保存对话框照 PickFiles、Save 答（没设时是取消了），
// 打开、在文件夹中显示只记下来（Got 取）。
type System struct {
	mu               sync.Mutex
	PickFiles        func(title string, images, folder bool) []string
	Save             func(title, name string, filters []mygo.FileFilter, data []byte) (string, error)
	opened, revealed []string
}

func (s *System) Pick(title string, images, folder bool) []string {
	if s.PickFiles == nil {
		return nil
	}
	return s.PickFiles(title, images, folder)
}

func (s *System) SaveFile(title, name string, filters []mygo.FileFilter, data []byte) (string, error) {
	if s.Save == nil {
		return "", nil
	}
	return s.Save(title, name, filters, data)
}

func (s *System) OpenPath(path string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.opened = append(s.opened, path)
	return nil
}

func (s *System) Reveal(path string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.revealed = append(s.revealed, path)
}

// Got 是打开过的和在文件夹中显示过的路径。
func (s *System) Got() (opened, revealed []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.opened), slices.Clone(s.revealed)
}

// ReportedModels 是假核心在 conv.prepare 后推来的模型清单（Claude Code 2.1.329 报的样子，同 chat 包测试里的）。
const ReportedModels = `[{"value":"default","displayName":"Default (recommended)","resolvedModel":"claude-opus-5-5"},` +
	`{"value":"opus","displayName":"Opus 5.5","resolvedModel":"claude-opus-5-5"},` +
	`{"value":"sonnet","displayName":"Sonnet 5.5","resolvedModel":"claude-sonnet-5-5"},` +
	`{"value":"claude-opus-4-6","displayName":"Opus 4.6","resolvedModel":"claude-opus-4-6"},` +
	`{"value":"claude-sonnet-4-6","displayName":"Sonnet 4.6","resolvedModel":"claude-sonnet-4-6"}]`
