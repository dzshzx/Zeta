package accounts

import (
	"testing"

	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/hub"
)

// 添加账号的说明照工具描述：登录哪家的账号看 names.provider，没有时只说要添加的账号；贴什么看登录格式。
func TestLoginTextFollowsDescriptor(t *testing.T) {
	for _, c := range []struct {
		name, footer, code string
	}{
		{sessionproto.HarnessClaude, "在浏览器中打开授权页面，登录要添加的账号，再将页面返回的授权码粘贴到此处。", "授权码"},
		{sessionproto.HarnessAgy, "在浏览器中打开授权页面，登录要添加的 Google 账号，完成后粘贴页面给出的授权码或完整回调网址（http://localhost:…/oauth-callback?code=…）。",
			"授权码或回调网址"},
		{sessionproto.HarnessCodex, "在浏览器中打开授权页面，登录要添加的 OpenAI 账号，完成后粘贴页面给出的授权码或完整回调网址（http://localhost:…/oauth-callback?code=…）。",
			"授权码或回调网址"},
	} {
		info, _ := sessionproto.FindHarness(hub.BuiltinHarnesses(), c.name)
		if footer, code := loginText(info); footer != c.footer || code != c.code {
			t.Errorf("%s：%q %q", c.name, footer, code)
		}
	}
}
