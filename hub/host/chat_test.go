package host

import (
	"context"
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

func TestDevicesTracksConnectedEndpointAndOpenBulkFailsFast(t *testing.T) {
	d := &Devices{}
	h := sshlink.Host{ID: "r-1", Via: sshlink.ViaDirect, Target: "u@box:22", Key: "k1", HostKey: "hk1"}
	if d.hasConnected(h) {
		t.Fatal("未连接过的设备不应标记为已连接")
	}
	d.markConnected(h)
	if !d.hasConnected(h) {
		t.Fatal("markConnected 后同端点应返回 true")
	}
	for _, mutated := range []sshlink.Host{
		{ID: h.ID, Via: h.Via, Target: "u@box2:22", Key: h.Key, HostKey: h.HostKey},
		{ID: h.ID, Via: h.Via, Target: h.Target, Key: "k2", HostKey: h.HostKey},
		{ID: h.ID, Via: h.Via, Target: h.Target, Key: h.Key, HostKey: "hk2"},
	} {
		if d.hasConnected(mutated) {
			t.Fatalf("修改端点属性后不应复用旧连接记录: %+v", mutated)
		}
	}
	// 手动断开触发 Retain 不应抹掉历史连通记录，重新开启连接时仍保留冷拆自动重试能力
	d.Retain([]string{"r-other"})
	if !d.hasConnected(h) {
		t.Fatal("Retain 不应清空历史连通端点记录")
	}

	// 自动选钥模式首次连通记下 key=""，随后 SetHostMatchedKey 回填 keyID 仍视为同端点；再改到另一把显式密钥才失效
	autoHost := sshlink.Host{ID: "r-auto", Via: sshlink.ViaDirect, Target: "u@box:22", Key: "", HostKey: "hk1"}
	d.markConnected(autoHost)
	resolved := autoHost
	resolved.Key = "k-matched"
	if !d.hasConnected(resolved) {
		t.Fatal("自动选钥首次回填 keyID 后应仍命中已连通端点")
	}

	// OpenChat 与 OpenBulk 即便对已连通端点也必须快速失败（RetryInitial=false），避免复用连接的目录/搜索/大块请求在主机离线时阻塞至超时
	b := newBox(t)
	b.server.Close()
	offlineDevices := &Devices{Links: b.links}
	offlineDevices.markConnected(b.host)
	chatLink := offlineDevices.OpenChat(b.host, func([]byte) {}, nil, func(string) {})
	defer chatLink.Close()
	if _, err := chatLink.Call(context.Background(), "files.ls", nil); err == nil {
		t.Fatal("离线主机上的 OpenChat.Call 应立即失败")
	}
	bulkLink := offlineDevices.OpenBulk(b.host)
	defer bulkLink.Close()
	if _, err := bulkLink.Call(context.Background(), "sessions.image", nil); err == nil {
		t.Fatal("离线主机上的 OpenBulk.Call 应立即失败")
	}
}
