package hub

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/hub/chat"
	"github.com/dzshzx/Zeta/hub/host"
	"github.com/dzshzx/Zeta/hub/settings"
)

const (
	e2eLogin = "aaaaaaaa-0000-4000-8000-000000000001"
	e2eOther = "aaaaaaaa-0000-4000-8000-000000000002"
	e2eGone  = "aaaaaaaa-0000-4000-8000-000000000099"
	e2eHeld  = "aaaaaaaa-0000-4000-8000-000000000003"
)

func TestSessionOperationsThroughCore(t *testing.T) {
	s := newSessionsE2E(t)
	s.pins(t)
	s.search(t)
	s.image(t)
	s.renameAndArchive(t)
	s.export(t)
	s.deletes(t)
	s.handOver(t)
	s.flush(t)
	if len(s.failures) != 0 {
		t.Errorf("没成的：%q", s.failures)
	}
}

type sessionsE2E struct {
	*e2e
	h        *Hub
	id       string
	dir      string
	failures []string
	marks    int
}

func newSessionsE2E(t *testing.T) *sessionsE2E {
	e := newE2E(t, `{"steps":[{"text":"好"}]}`+"\n"+`{"steps":[{"text":"又好"}]}`+"\n")
	s := &sessionsE2E{e2e: e, h: e.hub, id: e.hub.Hosts()[0].ID, dir: filepath.Join(e.server.Home, ".claude/projects/-w")}
	if err := os.MkdirAll(s.dir, 0o755); err != nil {
		t.Fatal(err)
	}
	s.transcript(t, e2eLogin, `{"type":"user","cwd":"/w/proj","sessionId":"`+e2eLogin+`","message":{"role":"user","content":[`+
		`{"type":"text","text":"改一下登录页的 NEEDLE 校验"},{"type":"image","source":{"type":"base64","media_type":"image/png","data":"cG5nIQ=="}}]}}`)
	s.transcript(t, e2eOther, `{"type":"user","cwd":"/w/proj","sessionId":"`+e2eOther+`","message":{"role":"user","content":"别的事"}}`)
	s.transcript(t, e2eHeld, `{"type":"user","cwd":"`+e.server.Home+`","sessionId":"`+e2eHeld+`","message":{"role":"user","content":"终端里开着的"}}`)
	if err := s.h.SyncPins([]string{settings.PinKey(s.id, e2eOther), settings.PinKey(s.id, e2eGone)}); err != nil {
		t.Fatal(err)
	}
	s.h.Start()
	s.until(t, "列出两个会话", func() bool { return s.byID(e2eLogin).ID != "" && s.byID(e2eOther).ID != "" })
	return s
}

func (s *sessionsE2E) transcript(t *testing.T, id, line string) string {
	t.Helper()
	path := filepath.Join(s.dir, id+".jsonl")
	if err := os.WriteFile(path, []byte(line+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func (s *sessionsE2E) byID(id string) hostlink.Session { return find(s.h, id) }

func (s *sessionsE2E) failed(err error) { s.failures = append(s.failures, err.Error()) }

func (s *sessionsE2E) pins(t *testing.T) {
	h := s.h
	hostname, err := os.Hostname()
	if err != nil {
		t.Fatal(err)
	}
	s.until(t, "招呼里的主机名记下", func() bool { return h.Hosts()[0].Hostname == hostname })
	s.until(t, "本机的置顶迁到核心", func() bool { return len(h.settings.Pins()) == 0 && s.byID(e2eOther).Pinned })
	if h.Pinned(hostlink.Session{Backend: s.id, ID: e2eGone}) {
		t.Error("那边没有的还算置顶")
	}
	h.TogglePin(s.byID(e2eLogin), s.failed)
	s.settle(t)
	peer := s.another(t)
	peer.Start()
	pinnedAt := func(hub *Hub, id string) bool {
		x := find(hub, id)
		return x.ID != "" && hub.Pinned(x)
	}
	s.until(t, "另一个客户端看到置顶", func() bool { return pinnedAt(peer, e2eLogin) && pinnedAt(peer, e2eOther) })
	peer.TogglePin(find(peer, e2eOther), s.failed)
	s.until(t, "另一个客户端取消的推回这边", func() bool { return !pinnedAt(h, e2eOther) && pinnedAt(h, e2eLogin) })
}

func (s *sessionsE2E) settle(t *testing.T) {
	t.Helper()
	s.marks++
	id := "aaaaaaaa-0000-4000-8000-1000000000" + strconv.Itoa(10+s.marks)
	s.transcript(t, id, `{"type":"user","cwd":"/w/proj","sessionId":"`+id+`","message":{"role":"user","content":"记号"}}`)
	s.until(t, "列表推来记号", func() bool { return s.byID(id).ID != "" })
}

func (s *sessionsE2E) search(t *testing.T) {
	h := s.h
	for _, c := range []struct{ query, hit, miss string }{{"needle", e2eLogin, e2eOther}, {"别的事", e2eOther, e2eLogin}} {
		h.SetQuery(c.query)
		s.until(t, "搜完 "+c.query, func() bool { return h.SearchProgress() == SearchDone })
		if !strings.Contains(strings.ToLower(h.Snippet(s.byID(c.hit))), strings.ToLower(c.query)) || h.Snippet(s.byID(c.miss)) != "" {
			t.Fatalf("搜 %s：片段 %q、%q", c.query, h.Snippet(s.byID(c.hit)), h.Snippet(s.byID(c.miss)))
		}
	}
	h.SetQuery("")
}

func (s *sessionsE2E) image(t *testing.T) {
	var image []byte
	var imageErr error
	load := s.h.ImageLoader(s.id)
	done := make(chan struct{})
	go func() { image, imageErr = load(s.byID(e2eLogin).File, "0.1", 0, 0); close(done) }()
	s.until(t, "取到图", func() bool {
		select {
		case <-done:
			return true
		default:
			return false
		}
	})
	if imageErr != nil || string(image) != "png!" {
		t.Fatalf("图 %q、%v", image, imageErr)
	}
}

func (s *sessionsE2E) renameAndArchive(t *testing.T) {
	s.h.Rename(s.byID(e2eOther), "  新的   名字 ", s.failed)
	s.h.SetArchived([]hostlink.Session{s.byID(e2eOther)}, true, s.failed)
	s.until(t, "改名、归档推回来", func() bool {
		data, _ := os.ReadFile(filepath.Join(s.dir, e2eOther+".jsonl"))
		x := s.byID(e2eOther)
		return strings.Contains(string(data), "新的 名字") && x.Archived && x.Title == "新的 名字"
	})
}

func (s *sessionsE2E) export(t *testing.T) {
	zone := time.FixedZone("", -(3*60+30)*60)
	before := time.Now().In(zone)
	var exported *Exported
	s.h.Export([]hostlink.Session{s.byID(e2eLogin), s.byID(e2eOther)}, before, func(x Exported) { exported = &x }, s.failed)
	s.until(t, "导出", func() bool { return exported != nil || len(s.failures) > 0 })
	after := time.Now().In(zone)
	if exported == nil || !strings.Contains(exported.Content, "NEEDLE") || !strings.Contains(exported.Content, "\n---\n\n") {
		t.Fatalf("导出 %+v，没成的 %q", exported, s.failures)
	}
	names := []string{sessionproto.ExportFileName("2个对话", before, ""), sessionproto.ExportFileName("2个对话", after, "")}
	if !slices.Contains(names, exported.Name) {
		t.Errorf("文件名 %q，要 %q", exported.Name, names)
	}
}

func (s *sessionsE2E) deletes(t *testing.T) {
	h := s.h
	loginFile := s.byID(e2eLogin).File
	h.Delete([]hostlink.Session{s.byID(e2eLogin)}, nil, s.failed)
	s.until(t, "删掉", func() bool {
		_, err := os.Stat(loginFile)
		return os.IsNotExist(err) && s.byID(e2eLogin).ID == ""
	})

	convID := h.NewChat()
	s.until(t, "打开新对话", func() bool { c := h.Conv(convID); return c != nil && !c.Opening })
	s.send(t, "你好")
	s.until(t, "答完", func() bool { return s.finished(t, chat.OutcomeDone) && s.state.Process && s.state.Session != "" })
	live := s.state.Session
	pid := hostedPID(t, s.server.Home)
	s.transcript(t, live, `{"type":"user","cwd":"`+s.server.Home+`","sessionId":"`+live+`","message":{"role":"user","content":"你好"}}`)
	s.until(t, "列表里有它", func() bool { return s.byID(live).ID != "" })
	h.Delete([]hostlink.Session{s.byID(live)}, nil, s.failed)
	s.until(t, "进程结束、记录删掉、聊天窗格关掉", func() bool {
		files, _ := filepath.Glob(filepath.Join(s.server.Home, ".claude/projects/*", live+".jsonl"))
		return len(files) == 0 && !running(pid) && s.byID(live).ID == "" && h.ForegroundID() == ""
	})
}

func (s *sessionsE2E) handOver(t *testing.T) {
	h := s.h
	outside, outsideDone := terminalClaude(t, s.server.Home, e2eHeld)
	s.until(t, "列表里它被别处占着", func() bool { return s.byID(e2eHeld).External })
	var refused error
	h.Delete([]hostlink.Session{s.byID(e2eHeld)}, nil, func(err error) { refused = err })
	s.until(t, "核心不删、放回列表", func() bool { return refused != nil && s.byID(e2eHeld).ID != "" })
	if !errors.Is(refused, ErrActive) {
		t.Errorf("删别处占着的：%v", refused)
	}

	heldID := h.OpenSession(s.byID(e2eHeld))
	s.until(t, "打开占着的会话", func() bool { c := h.Conv(heldID); return c != nil && !c.Opening && s.state.Blocked })
	s.until(t, "核心推来它闲着", func() bool {
		o := s.state.Occupant
		return o != nil && status(o) == sessionproto.StatusIdle && o.HandsOver
	})
	h.HandOver(heldID)
	s.until(t, "接管后解开 blocked", func() bool { return !s.state.Blocked && s.state.Occupant == nil })
	select {
	case <-outsideDone:
	case <-time.After(30 * time.Second):
		t.Fatalf("终端里的进程 %d 没退出", outside)
	}

	if c := h.Conv(heldID); c.Backend != s.id {
		t.Fatalf("对话开在 %q，该在经 SSH 连着的 %q", c.Backend, s.id)
	}
	s.send(t, "continue here")
	s.until(t, "接着原会话答完一轮", func() bool { return s.finished(t, chat.OutcomeDone) })
	if s.state.Session != e2eHeld || s.last() != "answer:又好" {
		t.Fatalf("接过来后答的：会话 %s（该是 %s），最后一条 %q", s.state.Session, e2eHeld, s.last())
	}
	if args := hostedArgs(t, s.server.Home, e2eHeld); !slices.Contains(args, "--resume") {
		t.Fatalf("那台的核心起的进程没接着原会话：%q", args)
	}
}

func hostedArgs(t *testing.T, home, session string) []string {
	t.Helper()
	files, _ := filepath.Glob(filepath.Join(home, ".cache", host.LinuxName, "hosts", "*", "meta.json"))
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		var meta struct {
			PID int `json:"pid"`
		}
		if json.Unmarshal(data, &meta) != nil || meta.PID <= 0 {
			continue
		}
		cmdline, err := os.ReadFile("/proc/" + strconv.Itoa(meta.PID) + "/cmdline")
		if err != nil {
			continue
		}
		args := strings.Split(strings.TrimRight(string(cmdline), "\x00"), "\x00")
		if slices.Contains(args, session) {
			return args
		}
	}
	t.Fatalf("%s 的托管目录里没有接着 %s 的活进程（meta.json 文件 %v）", home, session, files)
	return nil
}

func hostedPID(t *testing.T, home string) int {
	t.Helper()
	files, _ := filepath.Glob(filepath.Join(home, ".cache", host.LinuxName, "hosts", "*", "meta.json"))
	if len(files) != 1 {
		t.Fatalf("托管目录的 meta.json 文件：%v", files)
	}
	data, err := os.ReadFile(files[0])
	if err != nil {
		t.Fatal(err)
	}
	var meta struct {
		PID int `json:"pid"`
	}
	if err := json.Unmarshal(data, &meta); err != nil || meta.PID <= 0 || !running(meta.PID) {
		t.Fatalf("托管进程 %q 不在：%v", data, err)
	}
	return meta.PID
}

func terminalClaude(t *testing.T, home, session string) (int, <-chan struct{}) {
	t.Helper()
	dir := t.TempDir()
	script := filepath.Join(dir, "claude")
	ready := filepath.Join(dir, "ready")
	if err := os.WriteFile(script, []byte("#!/bin/bash\ntrap 'exit 0' INT\n: > \"$1\"\nwhile :; do sleep 0.05; done\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(script, ready)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() { _ = cmd.Wait(); close(done) }()
	t.Cleanup(func() { _ = cmd.Process.Kill(); <-done })
	waitUntil(t, 10*time.Second, "终端里的进程起来", func() bool { _, err := os.Stat(ready); return err == nil })
	pid := cmd.Process.Pid
	stat, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if err != nil {
		t.Fatal(err)
	}
	fields := strings.Fields(string(stat[strings.LastIndexByte(string(stat), ')')+1:]))
	sessions := filepath.Join(home, ".claude", "sessions")
	if err := os.MkdirAll(sessions, 0o755); err != nil {
		t.Fatal(err)
	}
	entry := `{"pid":` + strconv.Itoa(pid) + `,"sessionId":"` + session + `","procStart":"` + fields[19] + `","kind":"interactive","status":"idle"}`
	if err := os.WriteFile(filepath.Join(sessions, strconv.Itoa(pid)+".json"), []byte(entry), 0o644); err != nil {
		t.Fatal(err)
	}
	return pid, done
}

func running(pid int) bool {
	p, err := os.FindProcess(pid)
	return err == nil && p.Signal(syscall.Signal(0)) == nil
}

func TestSearchBeyondLimitThroughCore(t *testing.T) {
	s := newSessionsE2E(t)
	h := s.h
	h.SearchDelay = 0
	now := time.Now()
	for i := range 98 {
		id := fmt.Sprintf("aaaaaaaa-0000-4000-8000-10000000%04d", i+1)
		p := s.transcript(t, id, fmt.Sprintf(`{"type":"user","cwd":"/w/proj","sessionId":%q,"message":{"role":"user","content":"填充 %d"}}`, id, i))
		mt := now.Add(-time.Duration(i+1) * time.Minute)
		_ = os.Chtimes(p, mt, mt)
	}
	olderClaudeID := "aaaaaaaa-0000-4000-8000-200000000001"
	olderClaudePath := filepath.Join(s.dir, olderClaudeID+".jsonl")
	claudeData := `{"type":"user","cwd":"/w/proj","sessionId":"` + olderClaudeID + `","message":{"role":"user","content":"旧话题首句"}}` + "\n" +
		`{"type":"custom-title","customTitle":"E2E 超限旧对话"}` + "\n"
	if err := os.WriteFile(olderClaudePath, []byte(claudeData), 0o644); err != nil {
		t.Fatal(err)
	}
	_ = os.Chtimes(olderClaudePath, now.Add(-200*time.Hour), now.Add(-200*time.Hour))

	olderAgyID := "bbbbbbbb-0000-4000-8000-200000000002"
	olderAgyBrainDir := filepath.Join(s.server.Home, ".gemini", "antigravity-cli", "brain", olderAgyID)
	olderAgyPath := filepath.Join(olderAgyBrainDir, ".system_generated", "logs", "transcript.jsonl")
	if err := os.MkdirAll(filepath.Dir(olderAgyPath), 0o755); err != nil {
		t.Fatal(err)
	}
	agyData := `{"step_index":0,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","created_at":"2026-11-01T08:00:00Z","content":"<USER_REQUEST>\nAgy 超限请求\n</USER_REQUEST>"}` + "\n"
	if err := os.WriteFile(olderAgyPath, []byte(agyData), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(olderAgyBrainDir, ".zeta_meta.json"), []byte(`{"cwd":"/w/proj","title":"E2E 超限 Agy"}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_ = os.Chtimes(olderAgyPath, now.Add(-201*time.Hour), now.Add(-201*time.Hour))

	if s.byID(olderClaudeID).ID != "" || s.byID(olderAgyID).ID != "" {
		t.Fatal("older sessions should not be in listed top 100")
	}

	h.SetQuery("E2E 超限")
	s.until(t, "搜完超限会话", func() bool {
		return h.SearchProgress() != SearchIdle && h.SearchProgress() != SearchRunning
	})
	results := h.Results(hostlink.Session{}, now)
	if h.SearchProgress() != SearchDone || len(results) != 2 {
		s.mu.Lock()
		lines := append([]string(nil), s.lines...)
		s.mu.Unlock()
		t.Fatalf("progress=%v results=%+v lines=%q", h.SearchProgress(), results, lines)
	}
	if !slices.Equal(ids(results), []string{olderClaudeID, olderAgyID}) {
		t.Fatalf("results = %v", ids(results))
	}

	h.Rename(results[1], "E2E Agy 改名", s.failed)
	s.until(t, "超限 agy 改名写盘并在列表生效", func() bool {
		r := h.Results(hostlink.Session{}, now)
		if len(r) != 2 || r[1].Title != "E2E Agy 改名" {
			return false
		}
		b, _ := os.ReadFile(filepath.Join(olderAgyBrainDir, ".zeta_meta.json"))
		return strings.Contains(string(b), "E2E Agy 改名")
	})
	h.SetQuery("Agy 改名")
	s.until(t, "核心按新标题搜出超限 agy 会话", func() bool {
		r := h.Results(hostlink.Session{}, now)
		return h.SearchProgress() == SearchDone && len(r) == 1 && r[0].ID == olderAgyID
	})
	if s.byID(olderAgyID).ID != "" {
		t.Fatal("older agy hit unexpectedly appeared in top-100 list")
	}

	oldID := h.OpenSession(hostlink.Session{Backend: s.id, ID: olderClaudeID})
	s.until(t, "打开超限会话", func() bool {
		ch := h.Conv(oldID)
		return ch != nil && !ch.Opening && ch.Conv != nil && ch.Session.ID == olderClaudeID
	})
	if len(s.failures) != 0 {
		t.Fatalf("failures = %q", s.failures)
	}
}
