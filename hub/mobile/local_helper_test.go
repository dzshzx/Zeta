package mobile

import (
	"testing"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/hub/locales"
)

// local.ensure_helper：手机端跑 zeta-helper 单次子命令前经中枢装好它，答装好的那一份相对家目录的路径；
// 没配本机 Debian 时答未就绪。
func TestLocalEnsureHelper(t *testing.T) {
	c, d := newCore(t)
	if got := failed(t, c, "local.ensure_helper", nil); got != locales.HubLocalNotReady() {
		t.Fatalf("没配本机 Debian 时：%q，要 %q", got, locales.HubLocalNotReady())
	}
	call[LocalStatus](t, c, "local.set_env", map[string]any{
		"rootfs": hostlink.DebianOwnRootfs, "user": "zeta", "uid": 1000, "gid": 1000, "home": "/home/zeta",
	})
	want, _ := d.EnsureLocalHelper()
	if got := call[HelperReply](t, c, "local.ensure_helper", nil); got.Path != want {
		t.Fatalf("local.ensure_helper：%q，要 %q", got.Path, want)
	}
}
