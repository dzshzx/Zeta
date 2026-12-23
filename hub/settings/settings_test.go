package settings

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/client/sshlink"
	"github.com/dzshzx/Zeta/client/sshtest"
	"github.com/dzshzx/Zeta/hub/appversion"
)

func sampleFile(t *testing.T) (dir string, hostKey string) {
	t.Helper()
	hostKey = sshlink.EncodeHostKey(sshtest.NewKey(t).PublicKey())
	hosts := `[{"id":"r-1","name":"工作站","target":"box","home":"/home/zeta","cwd":"/home/zeta/src","via":"direct","hostKey":"` + hostKey + `"},` +
		`{"id":"r-2","hostname":"lab","target":"zeta@lab:2222","home":"/root","cwd":"/root","via":"direct","hostKey":"` + hostKey + `","key":"~/.ssh/lab"}]`
	encoded, _ := json.Marshal(hosts)
	text := `{"remoteHosts":{"t":"s","v":` + string(encoded) + `},` +
		`"backend":{"t":"s","v":"r-2"},"paneAll":{"t":"b","v":true},` +
		`"pinnedSessions":{"t":"set","v":["r-1/aaa","r-2/bbb"]},` +
		`"interfaceScale":{"t":"f","v":1.25},"updateNotified":{"t":"i","v":7},"updateCheckedAt":{"t":"l","v":1700000000000},` +
		`"contextWindows":{"t":"set","v":["r-1/opus=200000"]},` +
		`"commands":{"t":"s","v":"{\"r-1\":[],\"r-2\":[{\"name\":\"x\"}]}"},` +
		`"prompts":{"t":"s","v":"[{\"text\":\"<b>&\"}]"},"broken":{"x":1}}`
	dir = t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "zeta.json"), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir, hostKey
}

func TestSettingsFileIsRead(t *testing.T) {
	dir, _ := sampleFile(t)
	s, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	hosts := s.Hosts()
	if len(hosts) != 2 || hosts[0].Name() != "工作站" || hosts[1].Name() != "lab" || hosts[1].Key != "~/.ssh/lab" {
		t.Errorf("hosts %+v", hosts)
	}
	if s.Backend() != "r-2" || !s.PaneAll() || !reflect.DeepEqual(s.Pins(), []string{"r-1/aaa", "r-2/bbb"}) {
		t.Errorf("backend %q, all %v, pins %v", s.Backend(), s.PaneAll(), s.Pins())
	}
	if v, ok := s.store.Int("updateCheckedAt"); !ok || v != 1700000000000 {
		t.Errorf("long %d %v", v, ok)
	}
	if v, ok := s.store.Int("updateNotified"); !ok || v != 7 {
		t.Errorf("int %d %v", v, ok)
	}
}

func TestWritingKeepsWhatThisVersionDoesNotUse(t *testing.T) {
	dir, _ := sampleFile(t)
	s, _ := Load(dir)
	if err := s.SetPins([]string{"r-1/aaa"}); err != nil {
		t.Fatal(err)
	}
	raw := readRaw(t, dir)
	for key, want := range map[string]string{
		"interfaceScale": `{"t":"f","v":1.25}`,
		"prompts":        `{"t":"s","v":"[{\"text\":\"<b>&\"}]"}`,
		"pinnedSessions": `{"t":"set","v":["r-1/aaa"]}`,
	} {
		if got := string(raw[key]); got != want {
			t.Errorf("%s = %s, want %s", key, got, want)
		}
	}
	if _, ok := raw["broken"]; ok {
		t.Error("an entry that is not {\"t\",\"v\"} was kept")
	}
	if _, err := os.Stat(filepath.Join(dir, "zeta.json.tmp")); !os.IsNotExist(err) {
		t.Error("temporary file left behind")
	}
	again, _ := Load(dir)
	if !reflect.DeepEqual(again.Pins(), []string{"r-1/aaa"}) || len(again.Hosts()) != 2 {
		t.Errorf("reloaded pins %v", again.Pins())
	}
}

func TestRemovingAHostForgetsItsSettings(t *testing.T) {
	dir, _ := sampleFile(t)
	s, _ := Load(dir)
	if err := s.SetWorkspace("r-1", "agy", "s1", Workspace{Open: true}); err != nil {
		t.Fatal(err)
	}
	if err := s.SetWorkspace("r-2", "agy", "s2", Workspace{Open: true}); err != nil {
		t.Fatal(err)
	}
	if err := s.SetHosts(s.Hosts()[1:]); err != nil {
		t.Fatal(err)
	}
	if _, ok := s.Workspace("r-1", "agy", "s1"); ok {
		t.Error("已删除设备 r-1 的工作区应被清理")
	}
	if _, ok := s.Workspace("r-2", "agy", "s2"); !ok {
		t.Error("保留设备 r-2 的工作区不应被清理")
	}
	if len(s.Pins()) != 2 {
		t.Errorf("pins %v", s.Pins())
	}
}

func TestOpenRejectsFutureSchemaVersion(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "zeta.json")
	content := `{"schemaVersion":{"t":"i","v":99}}`
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := Load(dir)
	if !errors.Is(err, ErrUnsupportedSchema) {
		t.Fatalf("Load future schema err = %v, want %v", err, ErrUnsupportedSchema)
	}
	if !errors.Is(s.LoadError(), ErrUnsupportedSchema) {
		t.Fatalf("LoadError = %v, want %v", s.LoadError(), ErrUnsupportedSchema)
	}
	after, rerr := os.ReadFile(path)
	if rerr != nil || string(after) != content {
		t.Fatalf("原文件不应被修改：%q (err=%v)", after, rerr)
	}
}

func TestMissingAndBrokenFiles(t *testing.T) {
	s, err := Load(t.TempDir())
	if err != nil || s.LoadError() != nil || s.Backend() != "" || s.PaneAll() || s.Hosts() != nil || s.Pins() != nil {
		t.Errorf("empty settings: %v loadErr=%v backend=%q", err, s.LoadError(), s.Backend())
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "zeta.json")
	if err := os.WriteFile(path, []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	s, err = Load(dir)
	if err == nil || s.LoadError() == nil || s.Backend() != "" {
		t.Errorf("broken file: %v loadErr=%v backend=%q", err, s.LoadError(), s.Backend())
	}
	if err := s.SetBackend("r-1"); err != nil {
		t.Fatal(err)
	}
	if s.LoadError() == nil {
		t.Error("仅写 backend 不应清除设备清单降级标记")
	}
	if err := s.SetHosts([]sshlink.Host{{ID: "r-1", Target: "me@box"}}); err != nil {
		t.Fatal(err)
	}
	if s.LoadError() != nil {
		t.Errorf("重写主机清单后应清除降级标记：%v", s.LoadError())
	}
	if data, _ := os.ReadFile(path); !strings.Contains(string(data), `"backend":{"t":"s","v":"r-1"}`) {
		t.Errorf("rewritten %s", data)
	}
	kept, _ := filepath.Glob(path + ".bad-*")
	if len(kept) != 1 {
		t.Fatalf("坏文件该留一份在旁边：%v", kept)
	}
	if data, _ := os.ReadFile(kept[0]); string(data) != "{not json" {
		t.Errorf("留下的坏文件内容变了：%q", data)
	}
}

func TestUnreadableFileIsNotOverwritten(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "zeta.json")
	if err := os.Mkdir(path, 0o700); err != nil {
		t.Fatal(err)
	}
	s, err := Load(dir)
	if err == nil || s.LoadError() == nil || s.Backend() != "" {
		t.Fatalf("读不出来的设置文件：%v loadErr=%v backend=%q", err, s.LoadError(), s.Backend())
	}
	hosts := []sshlink.Host{{ID: "r-1", Target: "me@box"}}
	if err := s.SetHosts(hosts); err == nil {
		t.Fatal("设置文件没读出来，写主机清单却没报错")
	}
	if err := s.SetHosts(hosts); err == nil {
		t.Fatal("重复写入相同主机清单不应短路返回 nil")
	}
	if s.LoadError() == nil {
		t.Fatal("写主机清单失败后不应清除降级标记")
	}
	if err := s.SetBackend("r-1"); err == nil {
		t.Fatal("设置文件没读出来，写它却没报错")
	}
	if info, err := os.Stat(path); err != nil || !info.IsDir() {
		t.Fatalf("原来的那份被动了：%v", err)
	}
	if _, err := os.Stat(path + ".tmp"); !os.IsNotExist(err) {
		t.Errorf("不该写临时文件：%v", err)
	}
}

func TestPinKey(t *testing.T) {
	if PinKey("r-1", "abc") != "r-1/abc" {
		t.Error("pin keys")
	}
	if hostOf("abc") != "" || hostOf("r-1/abc") != "r-1" {
		t.Error("hostOf")
	}
}

func readRaw(t *testing.T, dir string) map[string]json.RawMessage {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, "zeta.json"))
	if err != nil {
		t.Fatal(err)
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestUpdatePrefsKeysAndTypes(t *testing.T) {
	dir, _ := sampleFile(t)
	s, _ := Load(dir)
	if !s.AutoUpdateCheck() || s.UpdateCheckedAt().UnixMilli() != 1700000000000 || s.UpdateNotified() != 7 {
		t.Errorf("read %v %v %d", s.AutoUpdateCheck(), s.UpdateCheckedAt(), s.UpdateNotified())
	}
	s.SetAutoUpdateCheck(false)
	s.SetUpdateCheckedAt(time.UnixMilli(1800000000123))
	s.SetUpdateNotified(42)
	raw := readRaw(t, dir)
	for key, want := range map[string]string{
		"autoUpdateCheck": `{"t":"b","v":false}`,
		"updateCheckedAt": `{"t":"l","v":1800000000123}`,
		"updateNotified":  `{"t":"i","v":42}`,
	} {
		if got := string(raw[key]); got != want {
			t.Errorf("%s = %s, want %s", key, got, want)
		}
	}
	empty, _ := Load(t.TempDir())
	if !empty.AutoUpdateCheck() || !empty.UpdateCheckedAt().IsZero() || empty.UpdateNotified() != 0 {
		t.Error("defaults")
	}
}

func TestDarkKey(t *testing.T) {
	dir := t.TempDir()
	s, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, set := s.Dark(); set {
		t.Fatal("没设过时应该跟随系统")
	}
	dark := true
	if err := s.SetDark(&dark); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "zeta.json"))
	if err != nil || !strings.Contains(string(data), `"dark":{"t":"b","v":true}`) {
		t.Fatalf("写出来的：%s %v", data, err)
	}
	if err := s.SetDark(nil); err != nil {
		t.Fatal(err)
	}
	if again, _ := Load(dir); again != nil {
		if _, set := again.Dark(); set {
			t.Fatal("改回跟随系统后还留着 dark")
		}
	}
}

func TestAutoLoadRemoteImagesKey(t *testing.T) {
	dir := t.TempDir()
	s, _ := Load(dir)
	if s.AutoLoadRemoteImages() {
		t.Fatal("没设过应该是关着")
	}
	if err := s.SetAutoLoadRemoteImages(true); err != nil {
		t.Fatal(err)
	}
	if got := string(readRaw(t, dir)["autoLoadRemoteImages"]); got != `{"t":"b","v":true}` {
		t.Fatalf("写出来的：%s", got)
	}
	if again, _ := Load(dir); !again.AutoLoadRemoteImages() {
		t.Fatal("重新读回来不对")
	}
}

func TestWrapLinesKey(t *testing.T) {
	dir := t.TempDir()
	s, _ := Load(dir)
	if !s.WrapLines() {
		t.Fatal("没设过应该是开着")
	}
	if err := s.SetWrapLines(false); err != nil {
		t.Fatal(err)
	}
	if got := string(readRaw(t, dir)["wrapLines"]); got != `{"t":"b","v":false}` {
		t.Fatalf("写出来的：%s", got)
	}
	if again, _ := Load(dir); again.WrapLines() {
		t.Fatal("重新读回来不对")
	}
}

func TestTranslucentKey(t *testing.T) {
	dir := t.TempDir()
	s, _ := Load(dir)
	if !s.Translucent() {
		t.Fatal("没设过应该是开着")
	}
	if err := s.SetTranslucent(false); err != nil {
		t.Fatal(err)
	}
	if got := string(readRaw(t, dir)["desktopTranslucent"]); got != `{"t":"b","v":false}` {
		t.Fatalf("写出来的：%s", got)
	}
	if again, _ := Load(dir); again.Translucent() {
		t.Fatal("重新读回来不对")
	}
}

func TestDirName(t *testing.T) {
	release, dev := appversion.Version{Code: 812, Name: "0.7.6"}, appversion.Version{Code: 815, Name: "0.7.7-dev.3+gabc1234"}
	for _, tc := range []struct {
		goos string
		v    appversion.Version
		want string
	}{
		{"windows", release, "Zeta"},
		{"windows", dev, "Zeta Dev"},
		{"windows", appversion.Version{}, "Zeta Dev"},
		{"linux", release, "zeta-desktop"},
		{"linux", dev, "zeta-desktop-dev"},
	} {
		if got := dirName(tc.goos, tc.v); got != tc.want {
			t.Errorf("dirName(%s, %+v) = %q, want %q", tc.goos, tc.v, got, tc.want)
		}
	}
	t.Setenv("XDG_CONFIG_HOME", "/cfg")
	if dir, err := Dir(); err != nil || dir != filepath.Join("/cfg", "zeta-desktop-dev") {
		t.Errorf("a test build's Dir() = %q, %v", dir, err)
	}
}

func TestBusySendMode(t *testing.T) {
	dir := t.TempDir()
	s, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := s.BusySendMode(); got != BusySendAfterStep {
		t.Fatalf("default BusySendMode = %q, want %q", got, BusySendAfterStep)
	}
	for _, tc := range []struct {
		in   string
		want BusySendMode
	}{
		{"", BusySendAfterStep},
		{"queue", BusySendAfterStep},
		{"steer", BusySendInterrupt},
		{" steer ", BusySendInterrupt},
		{"after_step", BusySendAfterStep},
		{"interrupt", BusySendInterrupt},
		{"after_turn", BusySendAfterTurn},
		{" after_turn ", BusySendAfterTurn},
		{"unknown", BusySendAfterStep},
	} {
		if got := ParseBusySendMode(tc.in); got != tc.want {
			t.Fatalf("ParseBusySendMode(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
	for _, mode := range []BusySendMode{BusySendAfterStep, BusySendInterrupt, BusySendAfterTurn} {
		if err := s.SetBusySendMode(mode); err != nil {
			t.Fatal(err)
		}
		again, err := Load(dir)
		if err != nil {
			t.Fatal(err)
		}
		if got := again.BusySendMode(); got != mode {
			t.Fatalf("reloaded BusySendMode = %q, want %q", got, mode)
		}
	}
	if err := s.SetBusySendMode(BusySendMode("unknown")); err != nil {
		t.Fatal(err)
	}
	if got := s.BusySendMode(); got != BusySendAfterStep {
		t.Fatalf("invalid BusySendMode = %q, want %q", got, BusySendAfterStep)
	}
	for _, tc := range []struct {
		stored string
		want   BusySendMode
	}{
		{"", BusySendAfterStep},
		{"queue", BusySendAfterStep},
		{"steer", BusySendInterrupt},
		{"after_turn", BusySendAfterTurn},
		{"unknown", BusySendAfterStep},
	} {
		legacyDir := t.TempDir()
		raw := `{"busySendMode":{"t":"s","v":` + jsonString(t, tc.stored) + `}}`
		if err := os.WriteFile(filepath.Join(legacyDir, "zeta.json"), []byte(raw), 0o644); err != nil {
			t.Fatal(err)
		}
		loaded, err := Load(legacyDir)
		if err != nil {
			t.Fatal(err)
		}
		if got := loaded.BusySendMode(); got != tc.want {
			t.Fatalf("legacy stored %q -> %q, want %q", tc.stored, got, tc.want)
		}
	}
}

func jsonString(t *testing.T, v string) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
