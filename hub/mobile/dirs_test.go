package mobile

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/hub/dirpicker"
	"github.com/dzshzx/Zeta/hub/hubtest"
	"github.com/dzshzx/Zeta/hub/settings"
)

func stubDirListings(d *hubtest.Devices, listings map[string]coreapi.Listing, errs *map[string]error) {
	d.Handle("files.ls", func(_ *hubtest.ChatLink, c hubtest.Call) (json.RawMessage, error) {
		p := c.Str("path")
		if errs != nil {
			if err := (*errs)[p]; err != nil {
				return nil, err
			}
			if err := (*errs)[""]; err != nil {
				return nil, err
			}
		}
		if l, ok := listings[p]; ok {
			dirsOnly, _ := c.Params["dirs_only"].(bool)
			return hubtest.ListingReply(p, l, dirsOnly)
		}
		return nil, hubtest.Refuse("no such directory", coreapi.FileMissing)
	})
}

func TestDirPickerOpenAndBrowse(t *testing.T) {
	c, d, changed := newWatchedCore(t)
	id := addBareDevice(t, c)
	home := device(t, c, id).Home

	// 推入两条同尾段重名会话目录与一条普通目录，验证快捷入口去重与重名两段
	d.Push(id, hostlink.SessionsUpdate{
		Full: true,
		Upsert: []hostlink.Session{
			{ID: "s1", Cwd: "/srv/alpha/app", Updated: 3000},
			{ID: "s2", Cwd: "/srv/beta/app", Updated: 2000},
			{ID: "s3", Cwd: home, Updated: 4000}, // 与家目录重复，不应再列
		},
	})
	until(t, c, changed, func() bool { return len(c.hub.Sessions()) == 3 })

	failed(t, c, "dirpicker.open", map[string]string{"id": "gone"})
	failed(t, c, "dirpicker.open", map[string]string{"id": id, "mode": "bogus"})

	// 1. dirpicker.open 纯本地即时返回 picker_id、state_seq=1、初始路径、shortcuts 与 loading=true
	opened := call[DirPickerSnapshot](t, c, "dirpicker.open", map[string]string{"id": id, "mode": "new_chat"})
	if opened.PickerID == "" || opened.StateSeq != 1 || !opened.Loading || opened.CanConfirm {
		t.Fatalf("open 初始态不对：%+v", opened)
	}
	if opened.Path != home || opened.Parent != "/home" || opened.Status != "ready" {
		t.Fatalf("open 路径/状态不对：%+v", opened)
	}
	if len(opened.Shortcuts) != 5 || opened.Shortcuts[3].Label != "alpha/app" || opened.Shortcuts[4].Label != "beta/app" {
		t.Fatalf("open shortcuts 不对：%+v", opened.Shortcuts)
	}

	// 2. dirpicker.go reload 拉取初始目录（含隐藏目录、符号链接 target）
	var dirErrs map[string]error
	stubDirListings(d, map[string]coreapi.Listing{
		home: {
			Path:  home,
			Total: 3,
			Entries: []coreapi.DirEntry{
				{Name: ".config", Dir: true, Kind: "dir"},
				{Name: "Zeta", Dir: true, Kind: "dir"},
				{Name: "notes", Dir: true, Kind: "link", Target: "/mnt/data/notes"},
			},
		},
		home + "/Zeta": {
			Path:    home + "/Zeta",
			Total:   1,
			Entries: []coreapi.DirEntry{{Name: "hub", Dir: true, Kind: "dir"}},
		},
		"/": {
			Path:      "/",
			Total:     2500,
			Truncated: true,
			Entries:   []coreapi.DirEntry{{Name: "etc", Dir: true, Kind: "dir"}},
		},
	}, &dirErrs)
	got := call[DirPickerSnapshot](t, c, "dirpicker.go", map[string]string{
		"picker_id": opened.PickerID,
		"action":    "reload",
	})
	// 隐藏文件夹默认不列，total 仍是核心报的总数
	wantEntries := []dirpicker.Entry{
		{Name: "Zeta"},
		{Name: "notes", Target: "/mnt/data/notes"},
	}
	if got.StateSeq <= opened.StateSeq || got.Loading || !got.CanConfirm || got.Status != "ready" || got.ShowHidden {
		t.Fatalf("初始 reload 状态不对：%+v", got)
	}
	if got.Path != home || got.Parent != "/home" || !slices.Equal(got.Entries, wantEntries) || got.Total != 3 ||
		len(got.Shortcuts) != 5 {
		t.Fatalf("初始 reload 内容不对：%+v", got)
	}

	// 3. enter 子目录 + up 返回上级 + 前往根目录（parent 为空、truncated 为真）+ 根目录 up 不变
	entered := call[DirPickerSnapshot](t, c, "dirpicker.go", map[string]string{
		"picker_id": opened.PickerID,
		"action":    "enter",
		"name":      "Zeta",
	})
	if entered.Path != home+"/Zeta" || entered.Parent != home || len(entered.Entries) != 1 || entered.Entries[0].Name != "hub" {
		t.Fatalf("enter 不对：%+v", entered)
	}
	up := call[DirPickerSnapshot](t, c, "dirpicker.go", map[string]string{
		"picker_id": opened.PickerID,
		"action":    "up",
	})
	if up.Path != home || up.StateSeq <= entered.StateSeq {
		t.Fatalf("up 不对：%+v", up)
	}
	rootGot := call[DirPickerSnapshot](t, c, "dirpicker.go", map[string]string{
		"picker_id": opened.PickerID,
		"path":      "/",
	})
	if rootGot.Path != "/" || rootGot.Parent != "" || !rootGot.Truncated || rootGot.Total != 2500 {
		t.Fatalf("根目录 go 不对：%+v", rootGot)
	}
	upAtRoot := call[DirPickerSnapshot](t, c, "dirpicker.go", map[string]string{
		"picker_id": opened.PickerID,
		"action":    "up",
	})
	if upAtRoot.Path != "/" || upAtRoot.Parent != "" {
		t.Fatalf("根目录 up 应留在 /：%+v", upAtRoot)
	}

	// 4. 目录不存在 / 路径非法：entries 为 []（非 null），shortcuts 仍返回，can_confirm 为假
	dirErrs = map[string]error{"/missing": hubtest.Refuse("missing", coreapi.FileMissing)}
	raw := c.Call("dirpicker.go", []byte(`{"picker_id":"`+opened.PickerID+`","path":"/missing"}`))
	if !strings.Contains(string(raw), `"entries":[]`) {
		t.Fatalf("出错时 entries 应为 []：%s", raw)
	}
	var miss DirPickerSnapshot
	if err := json.Unmarshal(raw, &miss); err != nil {
		t.Fatal(err)
	}
	if miss.Status != "problem" || miss.ProblemKind != string(dirpicker.ProblemMissing) || miss.Problem == "" ||
		miss.Parent != "/" || miss.CanConfirm || len(miss.Shortcuts) != 5 {
		t.Fatalf("missing 快照不对：%+v", miss)
	}

	inv := call[DirPickerSnapshot](t, c, "dirpicker.go", map[string]string{
		"picker_id": opened.PickerID,
		"path":      "rel",
	})
	if inv.Status != "problem" || inv.ProblemKind != string(dirpicker.ProblemInvalid) ||
		inv.Problem == "" || inv.Input != "rel" || inv.CanConfirm || len(inv.Shortcuts) != 5 {
		t.Fatalf("invalid 快照不对：%+v", inv)
	}

	// 5. 连不上与「连接」关着：status=unreachable、can_confirm=true，带 input 重试切到新路径
	dirErrs = map[string]error{"": errors.New("connection refused")}
	unreach := call[DirPickerSnapshot](t, c, "dirpicker.go", map[string]string{
		"picker_id": opened.PickerID,
		"path":      home,
	})
	if unreach.Status != "unreachable" || unreach.Unreachable == "" || !unreach.CanConfirm || len(unreach.Shortcuts) != 5 {
		t.Fatalf("unreachable 快照不对：%+v", unreach)
	}

	dirErrs = nil
	retried := call[DirPickerSnapshot](t, c, "dirpicker.go", map[string]any{
		"picker_id": opened.PickerID,
		"action":    "reload",
		"input":     home + "/Zeta",
	})
	if retried.Status != "ready" || retried.Path != home+"/Zeta" || len(retried.Entries) != 1 {
		t.Fatalf("unreachable 带 input 重试不对：%+v", retried)
	}

	call[OKReply](t, c, "connect", map[string]any{"id": id, "on": false})
	off := call[DirPickerSnapshot](t, c, "dirpicker.go", map[string]string{
		"picker_id": opened.PickerID,
		"path":      home,
	})
	if off.Status != "unreachable" || off.Unreachable == "" || !off.CanConfirm || len(off.Shortcuts) != 5 {
		t.Fatalf("off 快照不对：%+v", off)
	}

	call[OKReply](t, c, "dirpicker.close", map[string]string{"picker_id": opened.PickerID})
}

func TestDirPickerConfirmModesAndUnreachableInput(t *testing.T) {
	c, d := newCore(t)
	id := addBareDevice(t, c)
	home := device(t, c, id).Home
	origCwd := device(t, c, id).DefaultCwd

	var dirErrs map[string]error
	stubDirListings(d, map[string]coreapi.Listing{
		home:          {Path: home},
		home + "/ok":  {Path: home + "/ok"},
		"/srv/denied": {Path: "/srv/denied"},
	}, &dirErrs)
	d.DirProblems = map[string]error{"/srv/denied": errors.New("无权限")}
	d.DirCheckErr = map[string]error{"/srv/timeout": errors.New("connection timed out")}

	// --- ModeNewChat ---
	chat := call[DirPickerSnapshot](t, c, "dirpicker.open", map[string]string{
		"id": id, "mode": "new_chat", "current": home + "/ok",
	})
	call[DirPickerSnapshot](t, c, "dirpicker.go", map[string]string{"picker_id": chat.PickerID, "action": "reload"})

	// 1. 正常确认：accept，且不改 DefaultCwd
	acc := call[DirPickerSnapshot](t, c, "dirpicker.confirm", map[string]string{"picker_id": chat.PickerID})
	if acc.ConfirmOutcome != dirConfirmAccept || acc.ConfirmPath != home+"/ok" {
		t.Fatalf("new_chat accept 不对：%+v", acc)
	}
	if device(t, c, id).DefaultCwd != origCwd {
		t.Fatalf("new_chat 不应改写 DefaultCwd：got %q want %q", device(t, c, id).DefaultCwd, origCwd)
	}

	// 2. 核对被拒：blocked + StatusProblem
	call[DirPickerSnapshot](t, c, "dirpicker.go", map[string]string{"picker_id": chat.PickerID, "path": "/srv/denied"})
	blk := call[DirPickerSnapshot](t, c, "dirpicker.confirm", map[string]string{"picker_id": chat.PickerID})
	if blk.ConfirmOutcome != dirConfirmBlocked || blk.Status != "problem" || blk.Problem != "无权限" || blk.CanConfirm {
		t.Fatalf("new_chat blocked 不对：%+v", blk)
	}

	// 3. StatusUnreachable 下传本地最新 input（~/proj/ 与非法路径）
	dirErrs = map[string]error{"": errors.New("offline")}
	call[DirPickerSnapshot](t, c, "dirpicker.go", map[string]string{"picker_id": chat.PickerID, "path": home})
	unreachAcc := call[DirPickerSnapshot](t, c, "dirpicker.confirm", map[string]string{
		"picker_id": chat.PickerID,
		"input":     "~/proj/",
	})
	if unreachAcc.ConfirmOutcome != dirConfirmAccept || unreachAcc.ConfirmPath != home+"/proj" {
		t.Fatalf("unreachable input accept 不对：%+v", unreachAcc)
	}
	unreachInv := call[DirPickerSnapshot](t, c, "dirpicker.confirm", map[string]string{
		"picker_id": chat.PickerID,
		"input":     "relative",
	})
	if unreachInv.ConfirmOutcome != dirConfirmBlocked || unreachInv.Status != "problem" ||
		unreachInv.ProblemKind != string(dirpicker.ProblemInvalid) {
		t.Fatalf("unreachable 非法 input 应 blocked + invalid：%+v", unreachInv)
	}
	call[OKReply](t, c, "dirpicker.close", map[string]string{"picker_id": chat.PickerID})

	// --- ModeDefaultCwd ---
	dirErrs = nil
	cwd := call[DirPickerSnapshot](t, c, "dirpicker.open", map[string]string{
		"id": id, "mode": "default_cwd", "current": origCwd,
	})
	// 未改动默认目录：即使连不上也直接 accept
	dirErrs = map[string]error{"": errors.New("offline")}
	call[DirPickerSnapshot](t, c, "dirpicker.go", map[string]string{"picker_id": cwd.PickerID, "action": "reload"})
	same := call[DirPickerSnapshot](t, c, "dirpicker.confirm", map[string]string{"picker_id": cwd.PickerID})
	if same.ConfirmOutcome != dirConfirmAccept || same.ConfirmPath != origCwd {
		t.Fatalf("default_cwd 未改应直接 accept：%+v", same)
	}

	// 改为超时路径：ask_save，不改 DefaultCwd
	ask := call[DirPickerSnapshot](t, c, "dirpicker.confirm", map[string]string{
		"picker_id": cwd.PickerID,
		"input":     "/srv/timeout",
	})
	if ask.ConfirmOutcome != dirConfirmAskSave || ask.ConfirmPath != "/srv/timeout" || ask.UncheckedReason == "" || ask.Off {
		t.Fatalf("default_cwd 超时应 ask_save：%+v", ask)
	}
	if device(t, c, id).DefaultCwd != origCwd {
		t.Fatalf("ask_save 不应改写 DefaultCwd：got %q", device(t, c, id).DefaultCwd)
	}

	// 设备「连接」关闭：ask_save 且 off=true
	call[OKReply](t, c, "connect", map[string]any{"id": id, "on": false})
	call[DirPickerSnapshot](t, c, "dirpicker.go", map[string]string{"picker_id": cwd.PickerID, "path": "/opt"})
	askOff := call[DirPickerSnapshot](t, c, "dirpicker.confirm", map[string]string{"picker_id": cwd.PickerID})
	if askOff.ConfirmOutcome != dirConfirmAskSave || !askOff.Off || askOff.ConfirmPath != "/opt" {
		t.Fatalf("default_cwd off 应 ask_save + off=true：%+v", askOff)
	}

	// 打开连接并确认有效新目录：accept 且自动写回 DefaultCwd
	call[OKReply](t, c, "connect", map[string]any{"id": id, "on": true})
	dirErrs = nil
	call[DirPickerSnapshot](t, c, "dirpicker.go", map[string]string{"picker_id": cwd.PickerID, "path": home + "/ok"})
	saved := call[DirPickerSnapshot](t, c, "dirpicker.confirm", map[string]string{"picker_id": cwd.PickerID})
	if saved.ConfirmOutcome != dirConfirmAccept || saved.ConfirmPath != home+"/ok" {
		t.Fatalf("default_cwd 有效目录应 accept：%+v", saved)
	}
	if device(t, c, id).DefaultCwd != home+"/ok" {
		t.Fatalf("default_cwd accept 后应写回 DefaultCwd：got %q want %q", device(t, c, id).DefaultCwd, home+"/ok")
	}
	call[OKReply](t, c, "dirpicker.close", map[string]string{"picker_id": cwd.PickerID})
}

func TestDirPickerStaleAndClosed(t *testing.T) {
	c, d := newCore(t)
	id := addBareDevice(t, c)

	slowStarted := make(chan struct{})
	slowRelease := make(chan struct{})
	closeStarted := make(chan struct{})
	closeRelease := make(chan struct{})

	d.Handle("files.ls", func(_ *hubtest.ChatLink, req hubtest.Call) (json.RawMessage, error) {
		path := req.Str("path")
		dirsOnly, _ := req.Params["dirs_only"].(bool)
		switch path {
		case "/slow":
			close(slowStarted)
			<-slowRelease
			return hubtest.ListingReply(path, coreapi.Listing{Path: "/slow", Entries: []coreapi.DirEntry{{Name: "old", Dir: true}}}, dirsOnly)
		case "/fast":
			return hubtest.ListingReply(path, coreapi.Listing{Path: "/fast", Entries: []coreapi.DirEntry{{Name: "new", Dir: true}}}, dirsOnly)
		case "/slow-close":
			close(closeStarted)
			<-closeRelease
			return hubtest.ListingReply(path, coreapi.Listing{Path: "/slow-close"}, dirsOnly)
		default:
			return hubtest.ListingReply(path, coreapi.Listing{Path: path}, dirsOnly)
		}
	})

	opened := call[DirPickerSnapshot](t, c, "dirpicker.open", map[string]string{"id": id})

	// 1. 慢请求 /slow 在途时发快请求 /fast：慢回包返回 stale=true（非 RPC error），且不覆盖 /fast
	slowDone := make(chan DirPickerSnapshot, 1)
	go func() {
		slowDone <- call[DirPickerSnapshot](t, c, "dirpicker.go", map[string]string{
			"picker_id": opened.PickerID,
			"path":      "/slow",
		})
	}()
	<-slowStarted

	fast := call[DirPickerSnapshot](t, c, "dirpicker.go", map[string]string{
		"picker_id": opened.PickerID,
		"path":      "/fast",
	})
	if fast.Stale || fast.Closed || fast.Path != "/fast" || len(fast.Entries) != 1 || fast.Entries[0].Name != "new" {
		t.Fatalf("快请求应正常落地：%+v", fast)
	}
	close(slowRelease)

	slow := <-slowDone
	if !slow.Stale || slow.Closed {
		t.Fatalf("在途慢请求应返回 stale=true：%+v", slow)
	}

	// 2. 在途请求期间 close：回包返回 closed=true（非 RPC error）
	closingDone := make(chan DirPickerSnapshot, 1)
	go func() {
		closingDone <- call[DirPickerSnapshot](t, c, "dirpicker.go", map[string]string{
			"picker_id": opened.PickerID,
			"path":      "/slow-close",
		})
	}()
	<-closeStarted

	call[OKReply](t, c, "dirpicker.close", map[string]string{"picker_id": opened.PickerID})
	close(closeRelease)

	closedReply := <-closingDone
	if !closedReply.Closed || closedReply.Stale {
		t.Fatalf("关闭后在途回包应返回 closed=true：%+v", closedReply)
	}

	// 3. 已关闭/不存在会话的 go、confirm 返回 closed=true 且 entries/shortcuts 为 []；close 幂等
	raw := c.Call("dirpicker.go", []byte(`{"picker_id":"`+opened.PickerID+`","path":"/fast"}`))
	if !strings.Contains(string(raw), `"closed":true`) || !strings.Contains(string(raw), `"entries":[]`) {
		t.Fatalf("已关闭会话应返回 closed=true 与空数组：%s", raw)
	}
	closedConfirm := call[DirPickerSnapshot](t, c, "dirpicker.confirm", map[string]string{"picker_id": "dp-unknown"})
	if !closedConfirm.Closed {
		t.Fatalf("未知会话 confirm 应返回 closed=true：%+v", closedConfirm)
	}
	call[OKReply](t, c, "dirpicker.close", map[string]string{"picker_id": opened.PickerID})
}

func TestDirPickerConfirmLocalDefaultCwdPersisted(t *testing.T) {
	c, d := newCore(t)
	env := map[string]any{
		"rootfs": hostlink.DebianOwnRootfs, "user": "zeta", "uid": 1000, "gid": 1000,
		"home": "/home/zeta", "default_cwd": "/home/zeta/a", "display_name": "Pixel 9",
	}
	call[LocalStatus](t, c, "local.set_env", env)
	stubDirListings(d, map[string]coreapi.Listing{
		"/home/zeta/a": {Path: "/home/zeta/a"},
		"/home/zeta/c": {Path: "/home/zeta/c"},
	}, nil)

	// 1. 主动确认与推导默认值相同的目录，必须持久化保存至 LocalCwd
	opened := call[DirPickerSnapshot](t, c, "dirpicker.open", map[string]string{
		"id": settings.Local, "mode": "default_cwd", "current": "/home/zeta/a",
	})
	call[DirPickerSnapshot](t, c, "dirpicker.go", map[string]string{"picker_id": opened.PickerID, "action": "reload"})
	acc := call[DirPickerSnapshot](t, c, "dirpicker.confirm", map[string]string{"picker_id": opened.PickerID})
	if acc.ConfirmOutcome != dirConfirmAccept || acc.ConfirmPath != "/home/zeta/a" {
		t.Fatalf("local default_cwd 应 accept：%+v", acc)
	}
	var saved string
	c.Do(func() { saved = c.hub.LocalCwd() })
	if saved != "/home/zeta/a" {
		t.Fatalf("local default_cwd 未落盘保存：got %q want /home/zeta/a", saved)
	}

	// 2. 切到新目录确认后同步更新 LocalCwd
	call[DirPickerSnapshot](t, c, "dirpicker.go", map[string]string{"picker_id": opened.PickerID, "path": "/home/zeta/c"})
	acc2 := call[DirPickerSnapshot](t, c, "dirpicker.confirm", map[string]string{"picker_id": opened.PickerID})
	if acc2.ConfirmOutcome != dirConfirmAccept || acc2.ConfirmPath != "/home/zeta/c" {
		t.Fatalf("local 新目录应 accept：%+v", acc2)
	}
	c.Do(func() { saved = c.hub.LocalCwd() })
	if saved != "/home/zeta/c" {
		t.Fatalf("local 新目录未更新 LocalCwd：got %q want /home/zeta/c", saved)
	}
	call[OKReply](t, c, "dirpicker.close", map[string]string{"picker_id": opened.PickerID})
}

func TestDirPickerConfirmWhileBusyDoesNotWedge(t *testing.T) {
	c, d := newCore(t)
	id := addBareDevice(t, c)
	home := device(t, c, id).Home

	dirErrs := map[string]error{"": errors.New("offline")}
	stubDirListings(d, nil, &dirErrs)
	opened := call[DirPickerSnapshot](t, c, "dirpicker.open", map[string]string{
		"id": id, "mode": "new_chat", "current": home,
	})
	unreach := call[DirPickerSnapshot](t, c, "dirpicker.go", map[string]string{
		"picker_id": opened.PickerID, "action": "reload",
	})
	if unreach.Status != "unreachable" {
		t.Fatalf("前置应处于 unreachable：%+v", unreach)
	}

	// 模拟 StatusUnreachable 且 Checking=true 时收到重复/并发 confirm（带合法 input）：
	// 必须直接返回当前快照，不得误调 BeginLoad 将会话卡死在 Loading=true，也不得递增 checkSeq 破坏在途核对。
	sess := c.dirPickers.get(opened.PickerID)
	sess.mu.Lock()
	target, seq, ok := sess.state.BeginCheck()
	sess.mu.Unlock()
	if !ok || target != home {
		t.Fatalf("前置 BeginCheck 失败：ok=%v target=%q", ok, target)
	}

	dup := call[DirPickerSnapshot](t, c, "dirpicker.confirm", map[string]string{
		"picker_id": opened.PickerID,
		"input":     home + "/other",
	})
	if dup.Loading || !dup.Checking || dup.ConfirmOutcome != "" {
		t.Fatalf("Checking 中并发 confirm 不应置 Loading 或改写状态：%+v", dup)
	}

	// 原在途核对的 checkSeq 仍有效，可正常收尾
	sess.mu.Lock()
	action, applied := sess.state.ApplyCheck(seq, dirpicker.CheckResult{Path: target})
	loading := sess.state.Loading
	checking := sess.state.Checking
	sess.mu.Unlock()
	if !applied || action != dirpicker.ConfirmAccept || loading || checking {
		t.Fatalf("在途核对不应被并发 confirm 作废：applied=%v action=%v loading=%v checking=%v", applied, action, loading, checking)
	}
	call[OKReply](t, c, "dirpicker.close", map[string]string{"picker_id": opened.PickerID})
}

// dirpicker.set 把路径栏文本与「显示隐藏文件夹」交给状态机：快照直接带出 dirty、dim_list、can_confirm 与过滤后的 entries，
// 各端不再自己比对输入或按名字过滤隐藏文件夹。
func TestDirPickerSetInputAndShowHidden(t *testing.T) {
	c, d := newCore(t)
	id := addBareDevice(t, c)
	home := device(t, c, id).Home

	var dirErrs map[string]error
	stubDirListings(d, map[string]coreapi.Listing{
		home: {Path: home, Total: 2, Entries: []coreapi.DirEntry{
			{Name: ".cache", Dir: true, Kind: "dir"},
			{Name: "src", Dir: true, Kind: "dir"},
		}},
	}, &dirErrs)
	opened := call[DirPickerSnapshot](t, c, "dirpicker.open", map[string]string{"id": id, "current": home})
	ready := call[DirPickerSnapshot](t, c, "dirpicker.go", map[string]string{"picker_id": opened.PickerID, "action": "reload"})
	if ready.Dirty || ready.DimList || !ready.CanConfirm || len(ready.Entries) != 1 || ready.Entries[0].Name != "src" {
		t.Fatalf("初始快照不对：%+v", ready)
	}
	set := func(params map[string]any) DirPickerSnapshot {
		params["picker_id"] = opened.PickerID
		return call[DirPickerSnapshot](t, c, "dirpicker.set", params)
	}

	// 1. 改了路径栏：dirty、列表变淡、不能确认；序号递增
	edited := set(map[string]any{"input": home + "/sr"})
	if !edited.Dirty || !edited.DimList || edited.CanConfirm || edited.Status != "editing" ||
		edited.Input != home+"/sr" || edited.StateSeq <= ready.StateSeq {
		t.Fatalf("改输入后快照不对：%+v", edited)
	}
	// 2. 改回原路径（两端带空白也算没改）：恢复可确认
	back := set(map[string]any{"input": "  " + home + " "})
	if back.Dirty || back.DimList || !back.CanConfirm || back.Status != "ready" {
		t.Fatalf("改回原路径后快照不对：%+v", back)
	}
	// 3. 打开隐藏文件夹：entries 带上 .cache；只改开关不动输入
	shown := set(map[string]any{"show_hidden": true})
	if !shown.ShowHidden || len(shown.Entries) != 2 || shown.Entries[0].Name != ".cache" || shown.Dirty {
		t.Fatalf("显示隐藏后快照不对：%+v", shown)
	}
	// 4. 非法路径停在 invalid 时，改回同一段文字不算改动、改成别的才算
	inv := call[DirPickerSnapshot](t, c, "dirpicker.go", map[string]string{"picker_id": opened.PickerID, "path": "rel"})
	if inv.ProblemKind != string(dirpicker.ProblemInvalid) || inv.Dirty {
		t.Fatalf("invalid 前置不对：%+v", inv)
	}
	if same := set(map[string]any{"input": "rel"}); same.Dirty {
		t.Fatalf("invalid 下没改文字不应 dirty：%+v", same)
	}
	if fixed := set(map[string]any{"input": home}); !fixed.Dirty || fixed.DimList || fixed.CanConfirm {
		t.Fatalf("invalid 下改了文字应 dirty 且不变淡：%+v", fixed)
	}
	// 5. 连不上时按输入判断能否确认：合法路径可确认，相对路径不行
	dirErrs = map[string]error{"": errors.New("offline")}
	unreach := call[DirPickerSnapshot](t, c, "dirpicker.go", map[string]string{"picker_id": opened.PickerID, "path": home})
	if unreach.Status != "unreachable" || !unreach.CanConfirm || unreach.DimList {
		t.Fatalf("unreachable 前置不对：%+v", unreach)
	}
	if rel := set(map[string]any{"input": "relative"}); rel.CanConfirm || rel.DimList || !rel.Dirty {
		t.Fatalf("unreachable 下相对路径不应可确认：%+v", rel)
	}
	if abs := set(map[string]any{"input": "~/proj"}); !abs.CanConfirm {
		t.Fatalf("unreachable 下合法路径应可确认：%+v", abs)
	}

	// 6. 已关闭的会话返回 closed
	call[OKReply](t, c, "dirpicker.close", map[string]string{"picker_id": opened.PickerID})
	if closed := set(map[string]any{"input": home}); !closed.Closed {
		t.Fatalf("关闭后 set 应返回 closed：%+v", closed)
	}
}

// 正常浏览时点「使用」带上的 input 若和当前目录不一致（dirpicker.set 还没到），按最新文本判断：不核对、不放行。
func TestDirPickerConfirmUsesLatestInput(t *testing.T) {
	c, d := newCore(t)
	id := addBareDevice(t, c)
	home := device(t, c, id).Home
	stubDirListings(d, map[string]coreapi.Listing{home: {Path: home}}, nil)
	opened := call[DirPickerSnapshot](t, c, "dirpicker.open", map[string]string{"id": id, "current": home})
	ready := call[DirPickerSnapshot](t, c, "dirpicker.go", map[string]string{"picker_id": opened.PickerID, "action": "reload"})

	stale := call[DirPickerSnapshot](t, c, "dirpicker.confirm", map[string]string{
		"picker_id": opened.PickerID, "input": home + "/typed",
	})
	if stale.ConfirmOutcome != "" || stale.CanConfirm || !stale.Dirty || stale.StateSeq <= ready.StateSeq {
		t.Fatalf("输入未提交时 confirm 不应放行：%+v", stale)
	}
	acc := call[DirPickerSnapshot](t, c, "dirpicker.confirm", map[string]string{
		"picker_id": opened.PickerID, "input": home,
	})
	if acc.ConfirmOutcome != dirConfirmAccept || acc.ConfirmPath != home {
		t.Fatalf("输入与当前目录一致时应 accept：%+v", acc)
	}
	call[OKReply](t, c, "dirpicker.close", map[string]string{"picker_id": opened.PickerID})
}
