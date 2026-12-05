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
)

func TestDeviceListDirAndShortcuts(t *testing.T) {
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

	sc := call[DirShortcutsReply](t, c, "device.dirshortcuts", map[string]string{"id": id})
	if sc.Home != home || len(sc.Shortcuts) != 5 {
		t.Fatalf("dirshortcuts 不对：%+v", sc)
	}
	if sc.Shortcuts[3].Label != "alpha/app" || sc.Shortcuts[4].Label != "beta/app" {
		t.Fatalf("重名最近目录标签不对：%+v", sc.Shortcuts)
	}
	failed(t, c, "device.dirshortcuts", map[string]string{"id": "gone"})

	// 正常列目录（含隐藏目录、符号链接 target、空 path 默认停在默认/家目录）
	d.DirListings = map[string]coreapi.Listing{
		home: {
			Path:  home,
			Total: 3,
			Entries: []coreapi.DirEntry{
				{Name: ".config", Dir: true, Kind: "dir"},
				{Name: "Zeta", Dir: true, Kind: "dir"},
				{Name: "notes", Dir: true, Kind: "link", Target: "/mnt/data/notes"},
			},
		},
		"/": {
			Path:      "/",
			Total:     2500,
			Truncated: true,
			Entries:   []coreapi.DirEntry{{Name: "etc", Dir: true, Kind: "dir"}},
		},
	}
	got := call[DirListReply](t, c, "device.listdir", map[string]string{"id": id})
	wantEntries := []dirpicker.Entry{
		{Name: ".config"},
		{Name: "Zeta"},
		{Name: "notes", Target: "/mnt/data/notes"},
	}
	if got.Path != home || got.Parent != "/home" || !slices.Equal(got.Entries, wantEntries) || len(got.Shortcuts) != 5 {
		t.Fatalf("正常 listdir 不对：%+v", got)
	}

	// 根目录 parent 为空，超过 2000 项 truncated 为真
	rootGot := call[DirListReply](t, c, "device.listdir", map[string]string{"id": id, "path": "/"})
	if rootGot.Path != "/" || rootGot.Parent != "" || !rootGot.Truncated || rootGot.Total != 2500 {
		t.Fatalf("根目录 listdir 不对：%+v", rootGot)
	}

	// 目录不存在 / 路径非法：entries 为 []（非 null），shortcuts 仍返回
	d.DirsErr = map[string]error{"/missing": hubtest.Refuse("missing", coreapi.FileMissing)}
	raw := c.Call("device.listdir", []byte(`{"id":"`+id+`","path":"/missing"}`))
	if !strings.Contains(string(raw), `"entries":[]`) {
		t.Fatalf("出错时 entries 应为 []：%s", raw)
	}
	var miss DirListReply
	if err := json.Unmarshal(raw, &miss); err != nil {
		t.Fatal(err)
	}
	if miss.ProblemKind != string(dirpicker.ProblemMissing) || miss.Problem == "" || miss.Parent != "/" || len(miss.Shortcuts) != 5 {
		t.Fatalf("missing listdir 不对：%+v", miss)
	}

	inv := call[DirListReply](t, c, "device.listdir", map[string]string{"id": id, "path": "rel"})
	if inv.ProblemKind != string(dirpicker.ProblemInvalid) || inv.Problem == "" || len(inv.Shortcuts) != 5 {
		t.Fatalf("invalid listdir 不对：%+v", inv)
	}

	// 连不上与「连接」关着：返回 unreachable（及 off），shortcuts 仍返回
	d.DirsErr = map[string]error{"": errors.New("connection refused")}
	unreach := call[DirListReply](t, c, "device.listdir", map[string]string{"id": id, "path": home})
	if unreach.Unreachable == "" || unreach.Problem != "" || len(unreach.Shortcuts) != 5 {
		t.Fatalf("unreachable listdir 不对：%+v", unreach)
	}

	call[OKReply](t, c, "connect", map[string]any{"id": id, "on": false})
	off := call[DirListReply](t, c, "device.listdir", map[string]string{"id": id, "path": home})
	if !off.Off || off.Unreachable == "" || len(off.Shortcuts) != 5 {
		t.Fatalf("off listdir 不对：%+v", off)
	}
	failed(t, c, "device.listdir", map[string]string{"id": "gone", "path": "/"})
}

func TestDeviceCheckDirReadOnly(t *testing.T) {
	c, d := newCore(t)
	d.DirProblems = map[string]error{"/srv/denied": errors.New("无权限")}
	d.DirCheckErr = map[string]error{"/srv/timeout": errors.New("connection timed out")}
	id := addBareDevice(t, c)
	origCwd := device(t, c, id).DefaultCwd

	// 1. 进得去：不修改 DefaultCwd
	okRes := call[CwdCheck](t, c, "device.checkdir", map[string]string{"id": id, "path": "~/proj/"})
	if okRes.Path != device(t, c, id).Home+"/proj" || okRes.Problem != "" || okRes.Unchecked != "" || okRes.Off {
		t.Fatalf("checkdir ok 不对：%+v", okRes)
	}
	if device(t, c, id).DefaultCwd != origCwd {
		t.Fatalf("device.checkdir 不应改写 DefaultCwd：got %q want %q", device(t, c, id).DefaultCwd, origCwd)
	}

	// 2. 进不去：返回 problem
	prob := call[CwdCheck](t, c, "device.checkdir", map[string]string{"id": id, "path": "/srv/denied"})
	if prob.Problem != "无权限" || prob.Unchecked != "" || prob.Off {
		t.Fatalf("checkdir problem 不对：%+v", prob)
	}

	// 3. 查不成（连不上）与「连接」关着
	un := call[CwdCheck](t, c, "device.checkdir", map[string]string{"id": id, "path": "/srv/timeout"})
	if un.Unchecked == "" || un.Problem != "" || un.Off {
		t.Fatalf("checkdir unchecked 不对：%+v", un)
	}
	call[OKReply](t, c, "connect", map[string]any{"id": id, "on": false})
	off := call[CwdCheck](t, c, "device.checkdir", map[string]string{"id": id, "path": "/opt"})
	if !off.Off || off.Problem != "" {
		t.Fatalf("checkdir off 不对：%+v", off)
	}

	failed(t, c, "device.checkdir", map[string]string{"id": id, "path": "relative"})
	failed(t, c, "device.checkdir", map[string]string{"id": "gone", "path": "/"})
}
