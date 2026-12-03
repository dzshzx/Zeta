package settings_test

import (
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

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

	// 设备清单
	want := []sshlink.Host{{ID: "r-upgrade", CustomName: "升级测试主机", Target: "ssh://zeta-upgrade@127.0.0.1:1",
		Home: "/home/zeta-upgrade", DefaultCwd: "/home/zeta-upgrade", Via: sshlink.ViaDebian, Off: true}}
	if got := s.Hosts(); !slices.Equal(got, want) {
		t.Errorf("设备清单：%+v，要 %+v", got, want)
	}

	// 设置：都和默认不同，读出来是默认值就是没读到
	if got := s.Backend(); got != settings.Local {
		t.Errorf("backend：%q", got)
	}
	if !s.PaneAll() {
		t.Error("paneAll 没读到")
	}
	if dark, set := s.Dark(); !dark || !set {
		t.Errorf("dark：%v %v", dark, set)
	}
	if got := s.SessionSort(); got != settings.SortCreated {
		t.Errorf("desktopSessionSort：%q", got)
	}
	if !s.AutoLoadRemoteImages() {
		t.Error("autoLoadRemoteImages 没读到")
	}
	if s.AutoUpdateCheck() {
		t.Error("autoUpdateCheck 应是关的")
	}
	if got := s.UpdateCheckedAt(); !got.Equal(time.UnixMilli(1767225600000)) {
		t.Errorf("updateCheckedAt：%v", got)
	}
	if got := s.UpdateNotified(); got != 990 {
		t.Errorf("updateNotified：%d", got)
	}
	if got := s.LocalCwd(); got != "/tmp" {
		t.Errorf("localCwd：%q", got)
	}
	if got := s.LocalName(); got != "升级测试手机" {
		t.Errorf("localName（本机自定义名称）：%q", got)
	}
	local := claudecfg.DeviceSettings(s.Store(), settings.Local)
	if local.AutoTitle() || local.CompactPercent() != 42 || local.DefaultHarness() != "agy" {
		t.Errorf("本机的 remoteClaude：autoTitle %v，压缩时机 %d，默认工具 %q", local.AutoTitle(), local.CompactPercent(),
			local.DefaultHarness())
	}
	if claudecfg.DeviceSettings(s.Store(), "r-upgrade").AutoTitle() {
		t.Error("r-upgrade 的 autoTitle 应是关的")
	}

	// 常用指令
	prompts := []settings.SavedPrompt{{ID: "upgrade-prompt-1", Name: "升级测试指令", Text: "upgrade test prompt"}}
	if got := s.Prompts(); !slices.Equal(got, prompts) {
		t.Errorf("常用指令：%+v", got)
	}

	// 草稿和草稿里的图片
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
