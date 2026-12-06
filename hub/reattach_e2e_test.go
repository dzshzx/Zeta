package hub

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/hub/chat"
	"github.com/dzshzx/Zeta/hub/host"
)

// 接回还在回答的对话时，用户在对话里定的权限模式照旧，走真的 SSH、serve、核心和假 Claude 串起来：新对话切到计划模式、发一条，
// 答到一半（剧本等标记）应用没了（中枢的连接一下子全断，不关对话）、核心也没了，托管的进程还在跑；冷启动的中枢连上来，
// 新起的核心照托管目录接回它（用户的模式记在那里的 user_mode），核心推来它还在回答，中枢在后台打开它、不换当前页面；
// 按会话号切到它，放标记答完，再发一条。假 Claude 两轮开头 init 报的都是计划模式，没换成 Claude Code 的默认。
func TestReattachedConversationKeepsTheUsersMode(t *testing.T) {
	e := newE2E(t, `{"steps":[{"text":"开始回答"},{"wait":"relaunched","ms":20000},{"text":"答完了"}]}
{"steps":[{"text":"接回后你又发了一条"}]}
`)
	// Claude Code 的默认：和计划模式不同，分得出接回后是不是换成了它
	claude := filepath.Join(e.server.Home, ".claude")
	if err := os.MkdirAll(claude, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(claude, "settings.json"), []byte(`{"permissions":{"defaultMode":"acceptEdits"}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	h := e.hub
	h.Start()
	convID := h.NewChat()
	e.until(t, "打开新对话", func() bool { c := h.Conv(convID); return c != nil && !c.Opening && c.Conv != nil })
	plan := "plan"
	e.do(t, func(conv *chat.Conversation) error { return conv.SetMode(e.ctx(), &plan) })
	e.send(t, "fake-reattach-1")
	e.until(t, "开始回答", func() bool { return e.state.Busy && e.last() == "answer:开始回答" && e.state.Session != "" })
	session, backend := e.state.Session, h.Conv(convID).Backend
	hostDir := hostDirOf(t, e.server.Home)
	pid := hostedPID(t, e.server.Home)
	e.until(t, "用户的模式记进托管目录", func() bool {
		data, err := os.ReadFile(filepath.Join(hostDir, "meta.json"))
		if err != nil {
			return false
		}
		var meta struct {
			UserMode string `json:"user_mode"`
		}
		return json.Unmarshal(data, &meta) == nil && meta.UserMode == "plan"
	})

	// 应用没了：连接一下子全断（不关对话），核心也没了；托管的进程照样在跑
	if err := h.SetConnected(backend, false); err != nil {
		t.Fatal(err)
	}
	killCore(t, e.server.Home)
	if !running(pid) {
		t.Fatalf("托管的进程 %d 随核心没了", pid)
	}

	// 冷启动：新的中枢跟踪还在跑的对话，新起的核心接回进程后推来它在回答，中枢在后台打开它
	cold := e.another(t)
	cold.SetTrackRunning(true)
	cold.Start()
	e.hub = cold
	e.until(t, "后台打开还在回答的对话", func() bool {
		return slices.ContainsFunc(cold.Convs(), func(c *Chat) bool { return !c.Foreground && c.Session.ID == session })
	})
	if cold.ForegroundID() != "" {
		t.Fatal("后台打开不该换当前页面")
	}
	// 按会话号切过去（假 Claude 不写会话记录，列表里没有它；Android 版从通知、胶囊也是按会话号打开）
	reID := cold.OpenSession(hostlink.Session{ID: session, Backend: backend})
	e.until(t, "切到它", func() bool { c := cold.Conv(reID); return c != nil && !c.Opening && c.Conv != nil && e.state.Busy })
	marks := filepath.Join(e.server.Home, ".local/bin/marks")
	if err := os.MkdirAll(marks, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(marks, "relaunched"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	e.until(t, "第一轮答完", func() bool { return !e.state.Busy && e.last() == "answer:答完了" })
	e.send(t, "fake-reattach-2")
	e.until(t, "第二轮答完", func() bool { return !e.state.Busy && e.last() == "answer:接回后你又发了一条" })
	if !running(pid) {
		t.Fatal("第二轮不该另起进程")
	}

	modes, errors := initModesOf(t, filepath.Join(hostDir, "out.jsonl"))
	if !slices.Equal(modes, []string{"plan", "plan"}) {
		t.Fatalf("两轮开头的权限模式 %v，都该是计划模式", modes)
	}
	if len(errors) != 0 {
		t.Fatalf("控制请求出错：%v", errors)
	}
}

// hostDirOf 是 home 那边唯一的托管目录。
func hostDirOf(t *testing.T, home string) string {
	t.Helper()
	dirs, _ := filepath.Glob(filepath.Join(home, ".cache", host.LinuxName, "hosts", "*", "meta.json"))
	if len(dirs) != 1 {
		t.Fatalf("托管目录：%v", dirs)
	}
	return filepath.Dir(dirs[0])
}

// killCore 照应用被强行停掉时最糟的样子结束 home 那边的核心（SIGKILL，来不及交班），等它没了。
func killCore(t *testing.T, home string) {
	t.Helper()
	locks, _ := filepath.Glob(filepath.Join(home, ".cache", host.LinuxName, "core", "*.lock"))
	killed := 0
	for _, lock := range locks {
		data, _ := os.ReadFile(lock)
		pid, _ := strconv.Atoi(strings.TrimSpace(string(data)))
		if pid <= 0 || !running(pid) {
			continue
		}
		p, err := os.FindProcess(pid)
		if err == nil {
			err = p.Kill()
		}
		if err != nil {
			t.Fatal(err)
		}
		for running(pid) {
			// 子进程收尸前是僵尸：看 /proc 里的状态
			if stat, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat"); err != nil || strings.Contains(string(stat), ") Z ") {
				break
			}
		}
		killed++
	}
	if killed == 0 {
		t.Fatalf("没找到在跑的核心：%v", locks)
	}
}

// initModesOf 读托管进程的输出 path：每轮开头 init 报的权限模式，和出错的控制应答（假 Claude 不查订阅额度那条除外）。
func initModesOf(t *testing.T, path string) (modes, errors []string) {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	lines := bufio.NewScanner(f)
	lines.Buffer(nil, 1<<20)
	for lines.Scan() {
		var ev struct {
			Type           string `json:"type"`
			Subtype        string `json:"subtype"`
			PermissionMode string `json:"permissionMode"`
			Response       struct {
				Subtype string `json:"subtype"`
				Error   string `json:"error"`
			} `json:"response"`
		}
		if json.Unmarshal(lines.Bytes(), &ev) != nil {
			continue
		}
		switch {
		case ev.Type == "system" && ev.Subtype == "init":
			modes = append(modes, ev.PermissionMode)
		case ev.Type == "control_response" && ev.Response.Subtype == "error" && ev.Response.Error != "假 Claude 不查订阅额度":
			errors = append(errors, ev.Response.Error)
		}
	}
	if err := lines.Err(); err != nil {
		t.Fatal(err)
	}
	return modes, errors
}
