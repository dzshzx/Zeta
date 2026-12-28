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
	failures []string
	marks    int
}

func newSessionsE2E(t *testing.T) *sessionsE2E {
	e := newE2E(t, `{"steps":[{"text":"好"}]}`+"\n"+`{"steps":[{"text":"又好"}]}`+"\n")
	s := &sessionsE2E{e2e: e, h: e.hub, id: e.hub.Hosts()[0].ID}
	seedAgySession(t, e.server.Home, e2eLogin, "/w/proj", "", "改一下登录页的 NEEDLE 校验")
	seedAgyImage(t, e.server.Home, e2eLogin, []byte("png!"))
	seedAgySession(t, e.server.Home, e2eOther, "/w/proj", "", "别的事")
	seedAgySession(t, e.server.Home, e2eHeld, e.server.Home, "", "终端里开着的")
	if err := s.h.SyncPins([]string{settings.PinKey(s.id, e2eOther), settings.PinKey(s.id, e2eGone)}); err != nil {
		t.Fatal(err)
	}
	s.h.Start()
	s.untilConnect(t, "列出两个会话", func() bool { return s.byID(e2eLogin).ID != "" && s.byID(e2eOther).ID != "" })
	return s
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
	seedAgySession(t, s.server.Home, id, "/w/proj", "", "记号")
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
	go func() { image, imageErr = load(s.byID(e2eLogin).File, "agy:t0-0.png", 0, 0); close(done) }()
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
	metaPath := filepath.Join(s.server.Home, ".gemini", "antigravity-cli", "brain", e2eOther, ".zeta_meta.json")
	s.until(t, "改名、归档推回来", func() bool {
		data, _ := os.ReadFile(metaPath)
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
	seedAgySession(t, s.server.Home, live, s.server.Home, "", "你好")
	s.until(t, "列表里有它", func() bool { return s.byID(live).ID != "" })
	h.Delete([]hostlink.Session{s.byID(live)}, nil, s.failed)
	liveDir := filepath.Join(s.server.Home, ".gemini", "antigravity-cli", "brain", live)
	s.until(t, "进程结束、记录删掉、聊天窗格关掉", func() bool {
		_, err := os.Stat(liveDir)
		return os.IsNotExist(err) && !running(pid) && s.byID(live).ID == "" && h.ForegroundID() == ""
	})
}

func (s *sessionsE2E) handOver(t *testing.T) {
	h := s.h
	outside, outsideDone := terminalAgy(t, s.server.Home, e2eHeld)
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

func terminalAgy(t *testing.T, home, session string) (int, <-chan struct{}) {
	t.Helper()
	agyDir := filepath.Join(home, ".gemini", "antigravity-cli")
	presenceDir := filepath.Join(agyDir, "presence")
	if err := os.MkdirAll(presenceDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if sqliteBin, err := exec.LookPath("sqlite3"); err == nil {
		dbPath := filepath.Join(agyDir, "conversation_summaries.db")
		sql := `
CREATE TABLE IF NOT EXISTS conversation_summaries (
  conversation_id text PRIMARY KEY,
  title text NOT NULL DEFAULT "",
  preview text NOT NULL DEFAULT "",
  step_count integer NOT NULL DEFAULT 0,
  last_modified_time datetime NOT NULL DEFAULT "",
  workspace_uris text NOT NULL DEFAULT "[]",
  status text NOT NULL DEFAULT "",
  parent_conversation_id text NOT NULL DEFAULT "",
  not_fully_idle numeric NOT NULL DEFAULT false,
  killed numeric NOT NULL DEFAULT false,
  last_user_input_time datetime NOT NULL DEFAULT ""
);
INSERT OR REPLACE INTO conversation_summaries (conversation_id, preview, step_count, last_modified_time, workspace_uris, status, not_fully_idle)
VALUES ('` + session + `', '终端里开着的', 1, '2026-12-01 00:00:00+00:00', '["file://` + home + `"]', 'CASCADE_RUN_STATUS_IDLE', 0);
`
		if out, err := exec.Command(sqliteBin, dbPath, sql).CombinedOutput(); err != nil {
			t.Fatalf("seed conversation_summaries.db: %v %s", err, out)
		}
	}
	lockPath := filepath.Join(presenceDir, session+".lock")
	dir := t.TempDir()
	ready := filepath.Join(dir, "ready")
	cmd := exec.Command("/bin/bash", "-c", "trap 'exit 0' INT TERM\nexec 3>\"$2\"\n: > \"$1\"\nwhile :; do sleep 0.05 3>&-; done\n", "agy", ready, lockPath)
	cmd.Args[0] = "agy"
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() { _ = cmd.Wait(); close(done) }()
	t.Cleanup(func() { _ = cmd.Process.Kill(); <-done })
	waitUntil(t, 10*time.Second, "终端里的进程起来", func() bool { _, err := os.Stat(ready); return err == nil })
	return cmd.Process.Pid, done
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
		p := seedAgySession(t, s.server.Home, id, "/w/proj", "", fmt.Sprintf("填充 %d", i))
		mt := now.Add(-time.Duration(i+1) * time.Minute)
		_ = os.Chtimes(p, mt, mt)
	}
	olderFirstID := "aaaaaaaa-0000-4000-8000-200000000001"
	olderFirstPath := seedAgySession(t, s.server.Home, olderFirstID, "/w/proj", "E2E 超限旧对话", "旧话题首句")
	_ = os.Chtimes(olderFirstPath, now.Add(-200*time.Hour), now.Add(-200*time.Hour))

	olderAgyID := "bbbbbbbb-0000-4000-8000-200000000002"
	olderAgyBrainDir := filepath.Join(s.server.Home, ".gemini", "antigravity-cli", "brain", olderAgyID)
	olderAgyPath := seedAgySession(t, s.server.Home, olderAgyID, "/w/proj", "E2E 超限 Agy", "Agy 超限请求")
	_ = os.Chtimes(olderAgyPath, now.Add(-201*time.Hour), now.Add(-201*time.Hour))

	if s.byID(olderFirstID).ID != "" || s.byID(olderAgyID).ID != "" {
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
	if !slices.Equal(ids(results), []string{olderFirstID, olderAgyID}) {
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

	oldID := h.OpenSession(hostlink.Session{Backend: s.id, ID: olderFirstID, Harness: "agy"})
	s.until(t, "打开超限会话", func() bool {
		ch := h.Conv(oldID)
		return ch != nil && !ch.Opening && ch.Conv != nil && ch.Session.ID == olderFirstID
	})
	if len(s.failures) != 0 {
		t.Fatalf("failures = %q", s.failures)
	}
}
