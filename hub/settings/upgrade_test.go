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
	"github.com/dzshzx/Zeta/hub/claudecfg"
	"github.com/dzshzx/Zeta/hub/settings"
)

// UpgradeFixture 是上一个正式版（v0.7.35）的测试版在手机上存下的数据，照手机上的目录摆：files/hub 下是中枢的设置
// （zeta.json：设备清单、设置、常用指令）和草稿（zeta_drafts.json、drafts/<图片号>），home/.config/zeta-dev/pinned 是核心的置顶，
// shared_prefs/zeta.xml 是 Android 自己的设置。中枢那几份是用 v0.7.35 的 hub/settings 代码按它的存法写出来的（在那个 tag 的
// worktree 里调 Settings 的 SetHosts、SetLocalName、SetPrompts、Drafts.Save 等），设置都取和默认不同的值；
// 设备清单里那台经 Debian 连（直连的没有主机指纹，读的时候当坏条目跳过，旧版也是）。置顶和 zeta.xml 照 v0.7.35 的读法
// （helper 的 readMarks、Settings.kt）手写。核心（helper）和 Robolectric（UpgradeFixtureTest）也读它。
// 发了新的正式版、存法变了时，在新 tag 的 worktree 里照样写一份新的样例放在旁边（目录名带版本），旧的留着。
const UpgradeFixture = "testdata/upgrade-v0.7.35"

// copyFixture 把样例拷到临时目录：读设置时可能改写文件，样例本身不动。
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

// 从 v0.7.35 升上来：设备清单、设置、常用指令、草稿（连图片）都按现在的代码读得出来。
func TestReadsDataFromPreviousRelease(t *testing.T) {
	hub := filepath.Join(copyFixture(t), "files", "hub")
	s, err := settings.Load(hub)
	if err != nil {
		t.Fatal(err)
	}
	dark, darkSet := s.Dark()
	local := claudecfg.DeviceSettings(s.Store(), settings.Local)
	// 设置都和默认不同，读出来是默认值就是没读到
	for _, c := range []struct {
		what      string
		got, want any
	}{
		{"设备清单", s.Hosts(), []sshlink.Host{{ID: "r-upgrade", CustomName: "升级测试主机",
			Target: "ssh://zeta-upgrade@127.0.0.1:1", Home: "/home/zeta-upgrade", DefaultCwd: "/home/zeta-upgrade",
			Via: sshlink.ViaDebian, Off: true}}},
		{"backend", s.Backend(), settings.Local},
		{"paneAll", s.PaneAll(), true},
		{"dark", [2]bool{dark, darkSet}, [2]bool{true, true}},
		{"autoLoadRemoteImages", s.AutoLoadRemoteImages(), true},
		{"autoUpdateCheck", s.AutoUpdateCheck(), false},
		{"updateCheckedAt", s.UpdateCheckedAt().UnixMilli(), int64(1767225600000)},
		{"updateNotified", s.UpdateNotified(), 990},
		{"localCwd", s.LocalCwd(), "/tmp"},
		{"localName（本机自定义名称）", s.LocalName(), "升级测试手机"},
		{"本机的 autoTitle", local.AutoTitle(), false},
		{"本机的压缩时机", local.CompactPercent(), 42},
		{"本机的默认工具", local.DefaultHarness(), "agy"},
		{"r-upgrade 的 autoTitle", claudecfg.DeviceSettings(s.Store(), "r-upgrade").AutoTitle(), false},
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
}

// 旧版 zeta.json 中的 busySendMode（""、"queue"、"steer"、"after_turn"、未知值）升级后按 3 档规则迁入。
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

// checkDrafts：新对话的草稿和会话里带图的草稿都在，图片读得出来。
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
