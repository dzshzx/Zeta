package hub

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/hub/dirpicker"
	"github.com/dzshzx/Zeta/hub/hubtest"
	"github.com/dzshzx/Zeta/hub/locales"
)

// TestListDirsUnlistedDevice 验证侧栏仅列设备 A 时，对未列出的设备 B 调用 DirLister 仍经 Remote(B).Core 正常工作，
// 且快捷入口正确区分两台设备（A 含最近会话目录、B 仅含固定三项）。
func TestListDirsUnlistedDevice(t *testing.T) {
	f, until := queuedFixture(t)
	bHost, err := f.hub.AddHost("me@other", "", f.devices.Found("other"))
	if err != nil {
		t.Fatal(err)
	}
	// 侧栏只看第一台设备 f.id，不包含 bHost.ID
	f.hub.ListOnly(f.id)
	f.hub.Start()
	f.devices.Push(f.id, hostlink.SessionsUpdate{
		Full: true,
		Upsert: []hostlink.Session{
			{ID: "s-old", Cwd: "/home/box/old", Updated: 1000},
			{ID: "s-new", Cwd: "/home/box/new", Updated: 2000},
		},
	})
	until("sessions pushed", func() bool { return len(f.hub.Sessions()) == 2 })

	if slices.Contains(f.hub.Listed(), bHost.ID) {
		t.Fatalf("前提不对：%s 不应在侧栏 Listed 里", bHost.ID)
	}

	var gotHost, gotPath string
	var gotDirsOnly bool
	f.devices.Handle("files.ls", func(l *hubtest.ChatLink, c hubtest.Call) (json.RawMessage, error) {
		gotHost = l.Host
		gotPath = c.Str("path")
		gotDirsOnly, _ = c.Params["dirs_only"].(bool)
		return hubtest.ListingReply(gotPath, coreapi.Listing{
			Path:      gotPath,
			Total:     2,
			Truncated: false,
			Entries: []coreapi.DirEntry{
				{Name: "proj", Dir: true, Kind: "dir"},
				{Name: "notes", Dir: true, Kind: "link", Target: "/mnt/data/notes"},
				{Name: "ignored.txt", Dir: false, Kind: "file"},
			},
		}, gotDirsOnly)
	})

	res := f.hub.DirLister(bHost.ID)(context.Background(), "~/work/")

	if gotHost != bHost.ID || gotPath != "/home/other/work" || !gotDirsOnly {
		t.Fatalf("files.ls 参数不对：host=%q path=%q dirsOnly=%v", gotHost, gotPath, gotDirsOnly)
	}
	wantEntries := []dirpicker.Entry{
		{Name: "proj"},
		{Name: "notes", Target: "/mnt/data/notes"},
	}
	if res.Path != "/home/other/work" || res.Problem != "" || res.Unreachable != "" || !slices.Equal(res.Entries, wantEntries) {
		t.Fatalf("未列设备列目录结果不对：%+v", res)
	}

	// 设备 A 有内存会话，最近目录按 Updated 降序；未列出的设备 B 仅剩默认/家/根三项
	aShortcuts := f.hub.DirShortcuts(f.id)
	if len(aShortcuts) != 5 || aShortcuts[3].Path != "/home/box/new" || aShortcuts[4].Path != "/home/box/old" {
		t.Fatalf("设备 A 快捷入口不对：%+v", aShortcuts)
	}
	bShortcuts := f.hub.DirShortcuts(bHost.ID)
	if len(bShortcuts) != 3 || bShortcuts[0].Kind != dirpicker.ShortcutDefault || bShortcuts[2].Kind != dirpicker.ShortcutRoot {
		t.Fatalf("未列设备 B 快捷入口不对：%+v", bShortcuts)
	}
}

func TestDirListerProblemsUnreachableAndRetry(t *testing.T) {
	f, until := queuedFixture(t)
	hostName := f.hub.Name(f.id)

	// 1. 核心回复的 missing / not_dir / denied 映射到对应种类码与本地化文案
	dirErrs := map[string]error{
		"/no":     hubtest.Refuse("missing", coreapi.FileMissing),
		"/a.txt":  hubtest.Refuse("not dir", coreapi.FileNotDir),
		"/secret": hubtest.Refuse("denied", coreapi.FileDenied),
	}
	f.devices.Handle("files.ls", func(_ *hubtest.ChatLink, c hubtest.Call) (json.RawMessage, error) {
		if err := dirErrs[c.Str("path")]; err != nil {
			return nil, err
		}
		return json.RawMessage(`{}`), nil
	})
	lister := f.hub.DirLister(f.id)
	if r := lister(context.Background(), "/no"); r.ProblemKind != dirpicker.ProblemMissing || r.Problem != locales.HostDirMissing(hostName, "/no") {
		t.Fatalf("missing: %+v", r)
	}
	if r := lister(context.Background(), "/a.txt"); r.ProblemKind != dirpicker.ProblemNotDir || r.Problem != locales.HostDirIsFile("/a.txt") {
		t.Fatalf("not_dir: %+v", r)
	}
	if r := lister(context.Background(), "/secret"); r.ProblemKind != dirpicker.ProblemDenied || r.Problem != locales.HostDirDenied(hostName, "/secret") {
		t.Fatalf("denied: %+v", r)
	}
	if r := lister(context.Background(), "relative"); r.ProblemKind != dirpicker.ProblemInvalid || r.Problem != locales.MobileCwdNotAbsolute() {
		t.Fatalf("invalid: %+v", r)
	}

	// 2. 首次就未连上的传输错误（!ever）走 Unreachable，并经 dropDeadConn 丢弃死连接；下次重试再取 DirLister 重建并成功
	f.devices.OnChat = nil // 新建设备不自动 Connect，模拟首次就未连上
	neverHost, err := f.hub.AddHost("me@never", "", f.devices.Found("never"))
	if err != nil {
		t.Fatal(err)
	}
	f.devices.FailMethod("files.ls", context.DeadlineExceeded)
	r := f.hub.DirLister(neverHost.ID)(context.Background(), "/home/never")
	if r.Unreachable != locales.HostNoResponse(f.hub.Name(neverHost.ID)) || r.Problem != "" {
		t.Fatalf("timeout: %+v", r)
	}
	until("dead conn dropped", func() bool { return f.hub.conns[neverHost.ID] == nil })

	f.devices.Handle("files.ls", func(_ *hubtest.ChatLink, c hubtest.Call) (json.RawMessage, error) {
		if c.Str("path") == "/home/never" {
			return hubtest.ListingReply("/home/never", coreapi.Listing{
				Path:      "/home/never",
				Total:     2100,
				Truncated: true,
				Entries:   []coreapi.DirEntry{{Name: "repo", Dir: true, Kind: "dir"}},
			}, true)
		}
		return nil, hubtest.Refuse("no such directory", coreapi.FileMissing)
	})
	r = f.hub.DirLister(neverHost.ID)(context.Background(), "/home/never")
	if r.Unreachable != "" || r.Problem != "" || !r.Truncated || r.Total != 2100 || len(r.Entries) != 1 {
		t.Fatalf("重试恢复失败：%+v", r)
	}

	// 3. 「连接」关着时不发起网络请求，直接答 Unreachable + Off
	if err := f.hub.SetConnected(f.id, false); err != nil {
		t.Fatal(err)
	}
	f.devices.FailMethod("files.ls", errors.New("should not be called"))
	r = f.hub.DirLister(f.id)(context.Background(), "/home/box")
	if !r.Off || r.Unreachable == "" || r.Problem != "" {
		t.Fatalf("连接关闭时结果不对：%+v", r)
	}
}

func TestNormalizeCwd(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{"~": "/h", "~/a/": "/h/a", " /x//y ": "/x/y", "rel": "", "": ""} {
		got, ok := NormalizeCwd(in, "/h")
		if got != want || ok != (want != "") {
			t.Errorf("%q: %q %v", in, got, ok)
		}
	}
}
