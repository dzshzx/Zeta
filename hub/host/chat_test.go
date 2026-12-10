package host

import (
	"testing"

	"github.com/dzshzx/Zeta/client/sshlink"
	"github.com/dzshzx/Zeta/hub/locales"
	"github.com/egoist/mygo/i18n"
)

func TestCheckDirExplainsWhyItCannotEnter(t *testing.T) {
	b := newBox(t)
	b.file(t, "proj/a.txt", "x", 0o644)
	devices := &Devices{Links: b.links}
	for path, want := range map[string]string{
		b.server.Home + "/proj":       "",
		b.server.Home + "/proj/a.txt": b.server.Home + "/proj/a.txt 是文件，不是目录",
		b.server.Home + "/没有 '这个'":    "「" + b.host.Name() + "」上不存在目录 " + b.server.Home + "/没有 '这个'",
	} {
		got, err := devices.CheckDir(b.host, path)
		if err != nil || locales.ErrorText(got) != want {
			t.Errorf("%s：%q、%v，要 %q", path, locales.ErrorText(got), err, want)
		}
	}
	denied := DirProblem("Welcome!\nzeta_dir denied\n", "box", "/srv")
	if got := locales.ErrorText(denied); got != "无权限访问「box」上的 /srv" {
		t.Errorf("没有权限：%q", got)
	}
	// 切换界面语言后，已存下的目录错误应按新语言重新出字
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })
	i18n.SetLocaleFunc(func() string { return "en" })
	if got := locales.ErrorText(denied); got != locales.In("en").HostDirDenied("box", "/srv") {
		t.Errorf("切换英文后：%q，要 %q", got, locales.In("en").HostDirDenied("box", "/srv"))
	}
	missing := DirProblem("zeta_dir missing\n", "box", "/srv/gone")
	if got := locales.ErrorText(missing); got != locales.In("en").HostDirMissing("box", "/srv/gone") {
		t.Errorf("英文 missing：%q", got)
	}
	i18n.SetLocaleFunc(func() string { return "zh-Hans" })
	if got := locales.ErrorText(missing); got != locales.In("zh-Hans").HostDirMissing("box", "/srv/gone") {
		t.Errorf("切回中文 missing：%q", got)
	}
}

func TestDevicesTracksConnectedEndpointAndInvalidatesOnChangeOrRemoval(t *testing.T) {
	d := &Devices{}
	h := sshlink.Host{ID: "r-1", Via: sshlink.ViaDirect, Target: "u@box:22", Key: "k1"}
	if d.hasConnected(h) {
		t.Fatal("未连接过的设备不应标记为已连接")
	}
	d.markConnected(h)
	if !d.hasConnected(h) {
		t.Fatal("markConnected 后同端点应返回 true")
	}
	changed := h
	changed.Target = "u@box2:22"
	if d.hasConnected(changed) {
		t.Fatal("修改目标地址后不应复用旧连接记录")
	}
	d.Retain([]string{"r-other"})
	if d.hasConnected(h) {
		t.Fatal("Retain 移除主机后应清理连接记录")
	}
}
