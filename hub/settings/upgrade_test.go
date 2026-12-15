package settings_test

import (
	"bytes"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/dzshzx/Zeta/client/drafts"
	"github.com/dzshzx/Zeta/client/sshlink"
	"github.com/dzshzx/Zeta/hub/settings"
)

const UpgradeFixture = "testdata/upgrade-v0.7.35"

func copyFixture(t *testing.T) string {
	t.Helper()
	dst := t.TempDir()
	err := filepath.WalkDir(UpgradeFixture, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(UpgradeFixture, path)
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		return os.WriteFile(target, data, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
	return dst
}

func TestReadsDataFromPreviousRelease(t *testing.T) {
	hub := filepath.Join(copyFixture(t), "files", "hub")
	s, err := settings.Load(hub)
	if err != nil {
		t.Fatal(err)
	}
	dark, darkSet := s.Dark()
	local := s.LegacyHostSettings(settings.Local, "", "")
	remote := s.LegacyHostSettings("r-upgrade", "/home/zeta-upgrade", "/home/zeta-upgrade")
	for _, c := range []struct {
		what      string
		got, want any
	}{
		{"设备清单", s.Hosts(), []sshlink.Host{{ID: "r-upgrade", CustomName: "升级测试主机",
			Target: "ssh://zeta-upgrade@127.0.0.1:1", Home: "/home/zeta-upgrade", DefaultCwd: "/home/zeta-upgrade",
			Via: sshlink.ViaDebian, Off: true}}},
		{"backend", s.Backend(), settings.Local},
		{"paneAll", s.PaneAll(), true},
		{"升级后沿用对话列表", s.GroupSessionsByProject(), false},
		{"dark", [2]bool{dark, darkSet}, [2]bool{true, true}},
		{"autoLoadRemoteImages", s.AutoLoadRemoteImages(), true},
		{"autoUpdateCheck", s.AutoUpdateCheck(), false},
		{"updateCheckedAt", s.UpdateCheckedAt().UnixMilli(), int64(1767225600000)},
		{"updateNotified", s.UpdateNotified(), 990},
		{"localCwd（待迁旧值）", *local.DefaultCwd, "/tmp"},
		{"localName（本机自定义名称）", s.LocalName(), "升级测试手机"},
		{"本机的 autoTitle（待迁旧值）", *local.AutoTitle, false},
		{"本机的压缩时机（待迁旧值）", *local.AutoCompactPercent, 42},
		{"本机的默认工具（待迁旧值）", *local.DefaultHarness, "agy"},
		{"r-upgrade 的 autoTitle（待迁旧值）", *remote.AutoTitle, false},
		{"常用指令", s.Prompts(), []settings.SavedPrompt{{ID: "upgrade-prompt-1", Name: "升级测试指令",
			Text: "upgrade test prompt"}}},
	} {
		if !reflect.DeepEqual(c.got, c.want) {
			t.Errorf("%s：%+v，要 %+v", c.what, c.got, c.want)
		}
	}
	if got := s.BusySendMode(); got != settings.BusySendAfterStep {
		t.Errorf("busySendMode（v0.7.35 未设时默认）：%q，要 %q", got, settings.BusySendAfterStep)
	}
	if !s.WrapLines() {
		t.Errorf("wrapLines（v0.7.35 未设时默认）：false，要 true")
	}
	checkDrafts(t, hub)
	if !s.SummaryPinned() {
		t.Error("升级后默认固定摘要")
	}
	if err := s.SetGroupSessionsByProject(true); err != nil {
		t.Fatal(err)
	}
	if err := s.SetSummaryPinned(false); err != nil {
		t.Fatal(err)
	}
	if _, ok := s.Workspace("r-upgrade", "codex", "s1"); ok {
		t.Error("旧版本不应有右栏布局")
	}
	if err := s.SetWorkspace("r-upgrade", "codex", "s1", settings.Workspace{Width: .4, Collapsed: true, Docked: true}); err != nil {
		t.Fatal(err)
	}
	again, err := settings.Load(hub)
	if err != nil {
		t.Fatal(err)
	}
	if !again.GroupSessionsByProject() {
		t.Error("重新打开时丢失了会话列表的分组偏好")
	}
	if again.SummaryPinned() || again.Zoom() != 110 {
		t.Error("摘要偏好和原来的界面缩放应分别保存")
	}
	// 旧版保存的 280 即使恰好是当时默认值，也不能跟着新版默认宽度改成 260。
	if right, ok := again.Workspace("r-upgrade", "codex", "s1"); !ok || !right.Docked || right.Width != .4 || !right.Collapsed || again.SidebarWidth() != 280 || !again.SidebarHidden() {
		t.Error("升级后保存右栏时应保留原来的左栏宽度和收起状态")
	}
}

func TestUpgradeMigratesBusySendMode(t *testing.T) {
	for _, tc := range []struct {
		stored string
		want   settings.BusySendMode
	}{
		{"", settings.BusySendAfterStep},
		{"queue", settings.BusySendAfterStep},
		{"steer", settings.BusySendInterrupt},
		{"after_step", settings.BusySendAfterStep},
		{"interrupt", settings.BusySendInterrupt},
		{"after_turn", settings.BusySendAfterTurn},
		{"unknown", settings.BusySendAfterStep},
	} {
		hub := filepath.Join(copyFixture(t), "files", "hub")
		path := filepath.Join(hub, "zeta.json")
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		var doc map[string]json.RawMessage
		if err := json.Unmarshal(raw, &doc); err != nil {
			t.Fatal(err)
		}
		val, _ := json.Marshal(tc.stored)
		doc["busySendMode"] = json.RawMessage(`{"t":"s","v":` + string(val) + `}`)
		updated, err := json.Marshal(doc)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, updated, 0o644); err != nil {
			t.Fatal(err)
		}
		s, err := settings.Load(hub)
		if err != nil {
			t.Fatal(err)
		}
		if got := s.BusySendMode(); got != tc.want {
			t.Errorf("legacy busySendMode=%q -> %q, want %q", tc.stored, got, tc.want)
		}
	}
}

func checkDrafts(t *testing.T, hub string) {
	t.Helper()
	d, err := settings.OpenDrafts(hub)
	if err != nil {
		t.Fatal(err)
	}
	list := d.Load()
	byKey := map[string]drafts.Draft{}
	for _, x := range list {
		byKey[x.Key] = x
	}
	if x := byKey[drafts.NewKey]; x.Text != "upgrade new draft" || x.Selection != [2]int{17, 17} {
		t.Errorf("新对话的草稿：%+v", x)
	}
	session := byKey["0a7c3e5d-1b2f-4c6a-9d8e-7f6a5b4c3d2e"]
	if session.Text != "upgrade session draft" || len(session.Images) != 1 || session.Images[0].ID != "upgrade-image-1" {
		t.Fatalf("会话的草稿：%+v（全部 %+v）", session, list)
	}
	image, err := d.Image("upgrade-image-1")
	if err != nil || !bytes.HasPrefix(image, []byte("\x89PNG")) || int64(len(image)) != session.Images[0].Bytes {
		t.Errorf("草稿图片：%d 字节 %v", len(image), err)
	}
}
