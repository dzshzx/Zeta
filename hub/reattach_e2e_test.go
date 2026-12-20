package hub

import (
	"bufio"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/hub/chat"
	"github.com/dzshzx/Zeta/hub/host"
)

func TestReattachedConversationKeepsTheUsersMode(t *testing.T) {
	e := newE2E(t, `{"steps":[{"text":"开始回答"},{"waitMark":"relaunched","waitMs":20000},{"text":"答完了"}]}
{"steps":[{"text":"接回后你又发了一条"}]}
`)
	agyDir := filepath.Join(e.server.Home, ".gemini", "antigravity-cli")
	if err := os.MkdirAll(agyDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(agyDir, "settings.json"), []byte(`{"permissionMode":"acceptEdits"}`), 0o644); err != nil {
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

	if err := h.SetConnected(backend, false); err != nil {
		t.Fatal(err)
	}
	killCore(t, e.server.Home)
	if !running(pid) {
		t.Fatalf("托管的进程 %d 随核心没了", pid)
	}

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
	reID := cold.OpenSession(hostlink.Session{ID: session, Backend: backend, Harness: "agy"})
	e.until(t, "切到它", func() bool { c := cold.Conv(reID); return c != nil && !c.Opening && c.Conv != nil && e.state.Busy })
	writeFakeAgyMark(t, e.server.Home, "relaunched")
	e.until(t, "第一轮答完", func() bool { return !e.state.Busy && strings.HasSuffix(e.last(), "答完了") })
	e.send(t, "fake-reattach-2")
	e.until(t, "第二轮答完", func() bool { return !e.state.Busy && e.last() == "answer:接回后你又发了一条" })
	if !running(pid) {
		t.Fatal("第二轮不该另起进程")
	}
	if e.state.Mode.User != "plan" || e.state.Mode.Shown != "plan" {
		t.Fatalf("重接并完成第二轮后权限模式 = %+v，该仍是 plan", e.state.Mode)
	}

	modes, errors := initModesOf(t, filepath.Join(hostDir, "out.jsonl"))
	if len(modes) == 0 || !slices.Contains(modes, "plan") {
		t.Fatalf("out.jsonl 记录的权限模式 %v，应包含 plan", modes)
	}
	if len(errors) != 0 {
		t.Fatalf("控制请求出错：%v", errors)
	}
}

func hostDirOf(t *testing.T, home string) string {
	t.Helper()
	dirs, _ := filepath.Glob(filepath.Join(home, ".cache", host.LinuxName, "hosts", "*", "meta.json"))
	if len(dirs) != 1 {
		t.Fatalf("托管目录：%v", dirs)
	}
	return filepath.Dir(dirs[0])
}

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
			_ = p.Release()
		}
		if err != nil {
			t.Fatal(err)
		}
		if out, err := exec.Command("flock", "-s", "-w", "5", lock, "true").CombinedOutput(); err != nil {
			t.Fatalf("等待核心 %d 释放 %s：%v %s", pid, lock, err, out)
		}
		killed++
	}
	if killed == 0 {
		t.Fatalf("没找到在跑的核心：%v", locks)
	}
}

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
			Kind    string          `json:"kind"`
			Payload json.RawMessage `json:"payload"`
		}
		if json.Unmarshal(lines.Bytes(), &ev) != nil {
			continue
		}
		switch ev.Kind {
		case "session_init", "status":
			var p struct {
				Mode struct {
					Canonical string `json:"canonical"`
				} `json:"mode"`
			}
			if json.Unmarshal(ev.Payload, &p) == nil && p.Mode.Canonical != "" {
				modes = append(modes, p.Mode.Canonical)
			}
		case "control_response":
			var p struct {
				OK    bool   `json:"ok"`
				Error string `json:"error"`
			}
			if json.Unmarshal(ev.Payload, &p) == nil && !p.OK && p.Error != "" && !strings.Contains(p.Error, "没有订阅额度可查") {
				errors = append(errors, p.Error)
			}
		}
	}
	if err := lines.Err(); err != nil {
		t.Fatal(err)
	}
	return modes, errors
}
