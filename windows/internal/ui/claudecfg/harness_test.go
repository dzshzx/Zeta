package claudecfg

import (
	"encoding/json"
	"testing"

	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/windows/internal/locales"
)

// futureDescriptor 是比本版新的核心可能下发的描述：叫法、能力都和编进去的不同，还带着本版不认识的字段和配置页。
// 照 JSON 解出来，和从核心收到的一样走一遍解码。
const futureDescriptor = `{
  "name": "claude",
  "names": {"title": "Foo Code", "short": "Foo", "cli": "Foo CLI", "command": "foo", "nickname": "F"},
  "files": {"instructions": "FOO.md", "config_dir": "~/.foo", "agents": "~/.foo/agents", "skills": "~/.foo/skills", "cache": "~/.foo/cache"},
  "login": "code_or_url",
  "relay": {"protocol": "Foo API", "key_hint": "foo-…", "region": "eu"},
  "rule_example": "shell(ls)",
  "caps": {"rule_files": true, "effort": "fixed", "effort_levels": ["low", "high"],
           "pages": ["agy_hooks", "foo_dashboard"], "time_travel": true},
  "permission_modes": ["default", "plan"],
  "default_mode": "plan",
  "subagent_models": [{"value": "", "label": "默认", "label_code": "harnessModelDefault"}, {"value": "turbo", "label": "Turbo"}],
  "tools": [{"name": "shell", "label": "跑命令", "label_code": "harnessToolFromTheFuture", "common": true, "danger": 3}],
  "telemetry": {"enabled": false}
}`

// 设备页照工具描述画，不看工具名：工具名是 claude，描述说的是另一种叫法、没有自动压缩和自动标题、记忆页列规则文件、
// 另有一页钩子；描述里本版不认识的字段和配置页（foo_dashboard）不报错、不画。
func TestSectionsFollowDescriptorNotName(t *testing.T) {
	var info sessionproto.HarnessInfo
	if err := json.Unmarshal([]byte(futureDescriptor), &info); err != nil {
		t.Fatal(err)
	}
	f := newFixture(t, Options{Harness: "claude", Describe: func(string) sessionproto.HarnessInfo { return info }})
	f.see(locales.ClaudecfgConfigTitle("Foo Code"), "Foo CLI", locales.ClaudecfgAgyRules(), locales.ClaudecfgAgyHooks(), locales.ClaudecfgDefaultEffort())
	for _, absent := range []string{locales.ClaudecfgAutoCompact(), locales.ClaudecfgAutoTitle(), locales.ClaudecfgMemory(), "Sidecars", "foo_dashboard"} {
		if f.tt.HasText(absent) {
			t.Errorf("描述里没有的不该显示 %q；%q", absent, f.tt.Texts())
		}
	}

	// Subagent 的模型和常用工具两张表照描述；叫法的种类码本版不认识时用描述里的原文
	if got := labels(f.page.agentModelList()); len(got) != 2 || got[0] != "默认" || got[1] != "Turbo" {
		t.Errorf("模型选项：%q", got)
	}
	if got := labels(f.page.agentToolList()); len(got) != 1 || got[0] != "跑命令" {
		t.Errorf("常用工具：%q", got)
	}
	if got := agentEfforts(info.Caps.EffortLevels); len(got) != 3 || got[1].value != "low" || got[2].value != "high" {
		t.Errorf("思考强度选项：%+v", got)
	}
}

func labels(list []option) []string {
	out := make([]string, len(list))
	for i, o := range list {
		out[i] = o.label()
	}
	return out
}
