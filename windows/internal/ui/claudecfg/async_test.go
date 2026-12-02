package claudecfg

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/windows/internal/locales"
)

// scripted 是夹在页面和真 serve 之间的核心连接：answer 认得的方法（handled 为真）按它回，给了 err 时当核心报错，别的照常交给 serve。
type scripted struct {
	coreapi.Caller
	answer func(method string, params map[string]any) (any, bool, error)
}

func (s scripted) Call(ctx context.Context, method string, params map[string]any) (json.RawMessage, error) {
	if v, ok, err := s.answer(method, params); ok {
		if err != nil {
			return nil, err
		}
		return json.Marshal(v)
	}
	return s.Caller.Call(ctx, method, params)
}

// script 让 answer 认得的方法不经 serve，按它回。
func (f *fixture) script(answer func(method string, params map[string]any) (any, bool, error)) {
	f.page.opts.Core = coreapi.New(scripted{Caller: f.serve, answer: answer}).WithHarness(f.page.opts.Harness)
}

// queued 让后台的活不再当场跑：排进返回的队列，测试按想要的先后逐个执行（每个连同交回主线程的那步一起做完）。
func (f *fixture) queued() *[]func() {
	var q []func()
	f.page.opts.Run = func(fn func()) { q = append(q, fn) }
	return &q
}

// drain 按先后执行队列里的活，执行中又排进来的也接着执行，直到空。
func (f *fixture) drain(q *[]func()) {
	for len(*q) > 0 {
		fn := (*q)[0]
		*q = (*q)[1:]
		fn()
	}
	f.tt.Frame()
}

// take 取出队列里最早的一个活（不执行）。
func take(t *testing.T, q *[]func()) func() {
	t.Helper()
	if len(*q) == 0 {
		t.Fatal("队列是空的")
	}
	fn := (*q)[0]
	*q = (*q)[1:]
	return fn
}

var twoServers = []coreapi.McpServer{
	{Name: "alpha", Scope: "user", Type: "http", URL: "https://alpha.invalid/mcp"},
	{Name: "beta", Scope: "user", Type: "http", URL: "https://beta.invalid/mcp"},
}

// 先点开 alpha、它的工具还在取时返回、再点开 beta：alpha 的工具晚于 beta 的到，beta 的页上仍是 beta 的工具。
func TestLateToolsOfAnotherServerAreDropped(t *testing.T) {
	f := newFixture(t, Options{})
	f.script(func(method string, params map[string]any) (any, bool, error) {
		switch method {
		case "config.mcp.list":
			return twoServers, true, nil
		case "config.mcp.status":
			return coreapi.McpStatus{}, true, nil
		case "config.mcp.tools":
			return []coreapi.McpTool{{Name: params["name"].(string) + "-tool"}}, true, nil
		}
		return nil, false, nil
	})
	q := f.queued()
	f.press(locales.ClaudecfgOpenEntry(locales.ClaudecfgMcpServers()))
	f.drain(q)
	f.press(locales.ClaudecfgOpenEntry("alpha"))
	alphaTools := take(t, q)
	f.press(locales.WidgetBack())
	f.press(locales.ClaudecfgOpenEntry("beta"))
	f.drain(q)
	f.see("beta-tool")
	alphaTools()
	f.tt.Frame()
	f.see("beta-tool")
	if f.tt.HasText("alpha-tool") {
		t.Errorf("beta 的页上出现了 alpha 的工具：%q", f.tt.Texts())
	}
}

// 打开服务器列表、健康检查还没回来时返回再打开：后一次检查先回来，前一次晚到的结果不盖掉它。
func TestLateHealthCheckIsDropped(t *testing.T) {
	f := newFixture(t, Options{})
	state := "connected" // 检查回什么：测试在执行前一次检查前换成 failed，当作它在早先的时刻查到的
	f.script(func(method string, _ map[string]any) (any, bool, error) {
		switch method {
		case "config.mcp.list":
			return twoServers[:1], true, nil
		case "config.mcp.status":
			return coreapi.McpStatus{Servers: map[string]coreapi.McpState{"user/alpha": {State: state}}}, true, nil
		}
		return nil, false, nil
	})
	q := f.queued()
	f.press(locales.ClaudecfgOpenEntry(locales.ClaudecfgMcpServers()))
	take(t, q)() // 列表读回来，接着排上第一次检查
	firstCheck := take(t, q)
	f.press(locales.WidgetBack())
	f.press(locales.ClaudecfgOpenEntry(locales.ClaudecfgMcpServers()))
	f.drain(q)
	f.see(locales.ClaudecfgMcpStateConnected())
	state = "failed"
	firstCheck()
	f.tt.Frame()
	f.see(locales.ClaudecfgMcpStateConnected())
	if f.tt.HasText(locales.ClaudecfgMcpStateFailed()) {
		t.Errorf("前一次检查晚到的结果盖掉了后一次的：%q", f.tt.Texts())
	}
}

// 工具权限页同样：先点开 alpha、它的工具还在取时返回、再点开 beta，alpha 的工具晚到时不算进 beta 的页。
func TestLateToolsOfAnotherPermissionServerAreDropped(t *testing.T) {
	f := newFixture(t, Options{})
	f.script(func(method string, params map[string]any) (any, bool, error) {
		if method == "config.mcp.tools" {
			return []coreapi.McpTool{{Name: params["name"].(string) + "-tool"}}, true, nil
		}
		return nil, false, nil
	})
	q := f.queued()
	f.page.openPermServer(coreapi.ServerView{Name: "alpha", Scope: "user"})
	alphaTools := take(t, q)
	f.page.back()
	f.page.openPermServer(coreapi.ServerView{Name: "beta", Scope: "user"})
	f.drain(q)
	alphaTools()
	f.drain(q)
	if got := f.page.perm.tools; len(got) != 1 || got[0].Name != "beta-tool" {
		t.Errorf("beta 的页上的工具：%+v", got)
	}
}
