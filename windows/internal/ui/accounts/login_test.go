package accounts

import (
	"testing"

	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/hub"
)

func TestLoginTextFollowsDescriptor(t *testing.T) {
	for _, c := range []struct {
		info         sessionproto.HarnessInfo
		name, footer string
		code         string
	}{
		{
			info:   sessionproto.HarnessInfo{Name: "custom"},
			name:   "custom",
			footer: "在浏览器中打开授权页面，登录要添加的账号，再将页面返回的授权码粘贴到此处。",
			code:   "授权码",
		},
		{
			name:   sessionproto.HarnessAgy,
			footer: "在浏览器中打开授权页面，登录要添加的 Google 账号，完成后粘贴页面给出的授权码，或跳转后地址栏里的完整网址（跳到的本机页面打不开也没关系）。",
			code:   "授权码或回调网址",
		},
		{
			name:   sessionproto.HarnessCodex,
			footer: "在浏览器中打开授权页面，登录要添加的 OpenAI 账号，完成后粘贴页面给出的授权码，或跳转后地址栏里的完整网址（跳到的本机页面打不开也没关系）。",
			code:   "授权码或回调网址",
		},
	} {
		info := c.info
		if info.Name == "" {
			info, _ = sessionproto.FindHarness(hub.BuiltinHarnesses(), c.name)
		}
		if footer, code := loginText(info); footer != c.footer || code != c.code {
			t.Errorf("%s：%q %q", c.name, footer, code)
		}
	}
}
