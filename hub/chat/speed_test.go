package chat

import (
	"slices"
	"testing"

	"github.com/dzshzx/Zeta/helper/sessionproto"
)

func speedLabels(choices []MenuChoice) []string {
	var out []string
	for _, c := range choices {
		out = append(out, c.Value+"="+c.Name)
	}
	return out
}

// 能选哪几档照当前模型在清单里的声明；选的那档模型不支持时按标准显示。
func TestBuildSpeedSpec(t *testing.T) {
	models := []ModelOption{
		{Value: "default", ResolvedModel: "gpt-6.2-sol", SpeedTiers: []string{"priority", "ultrafast"}},
		{Value: "gpt-6.2-sol", SpeedTiers: []string{"priority", "ultrafast"}},
		{Value: "gpt-6.3-astra", SpeedTiers: []string{"priority"}},
		{Value: "plain"},
	}
	const std = "default=标准"
	for _, c := range []struct {
		name, model, speed string
		listed             bool
		active             string
		choices            []string
		faster             bool
	}{
		{"6.2 两档", "gpt-6.2-sol", "ultrafast", true, "ultrafast", []string{std, "priority=Fast", "ultrafast=Ultrafast"}, true},
		{"选的那档不支持", "gpt-6.3-astra", "ultrafast", true, "default", []string{std, "priority=Fast"}, false},
		{"模型只有标准", "plain", "priority", true, "", nil, false},
		{"走中转", "gpt-6.2-sol", "priority", false, "", nil, false},
		{"还不知道模型：列合集", "", "priority", true, "priority", []string{std, "priority=Fast", "ultrafast=Ultrafast"}, true},
	} {
		s := State{Harness: sessionproto.HarnessCodex, ReportedModel: c.model, Speed: &c.speed, Models: models}
		spec := BuildSpeedSpec(s, c.listed, "")
		if spec.Active != c.active || spec.Faster() != c.faster || !slices.Equal(speedLabels(spec.Choices), c.choices) {
			t.Errorf("%s：%+v", c.name, spec)
		}
	}
	if spec := BuildSpeedSpec(State{Harness: sessionproto.HarnessClaude, ReportedModel: "gpt-6.2-sol", Models: models}, true, ""); len(spec.Choices) != 0 {
		t.Errorf("没报速度档的对话不给选：%+v", spec)
	}
	// 空白对话自己还没有清单：照后备模型在后备清单里的声明
	priority := sessionproto.SpeedFast
	blank := BuildSpeedSpec(State{Harness: sessionproto.HarnessCodex, Speed: &priority}, true, "gpt-6.3-astra", models)
	if blank.Active != "priority" || len(blank.Choices) != 2 {
		t.Errorf("空白对话：%+v", blank)
	}
}

// 设置页的选项是各模型能用的合在一起；都只有标准时没有这一行。
func TestDefaultSpeedChoices(t *testing.T) {
	got := DefaultSpeedChoices([]ModelChoice{{SpeedTiers: []string{"priority"}}, {}, {SpeedTiers: []string{"priority", "ultrafast"}}})
	if want := []string{"default=标准", "priority=Fast", "ultrafast=Ultrafast"}; !slices.Equal(speedLabels(got), want) {
		t.Errorf("选项 %v，应为 %v", speedLabels(got), want)
	}
	if got := DefaultSpeedChoices([]ModelChoice{{Value: "a"}}); got != nil {
		t.Errorf("都只有标准时不该有选项：%v", got)
	}
}
