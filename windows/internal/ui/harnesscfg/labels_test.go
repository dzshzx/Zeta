package harnesscfg

import (
	"testing"

	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/egoist/mygo/i18n"
)

func TestEffortLevelsMatchCoreAndLabelNone(t *testing.T) {
	if len(EffortLevels) != len(sessionproto.KnownEffortLevels) {
		t.Fatalf("EffortLevels 有 %d 档，核心认得 %d 档", len(EffortLevels), len(sessionproto.KnownEffortLevels))
	}
	for i, lv := range sessionproto.KnownEffortLevels {
		if EffortLevels[i].Value != lv {
			t.Errorf("第 %d 档 = %q，want %q", i, EffortLevels[i].Value, lv)
		}
	}
	if got := EffortLabel("none"); got != "不思考" {
		t.Errorf("EffortLabel(none) = %q，want 不思考", got)
	}
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })
	i18n.SetLocaleFunc(func() string { return "en" })
	if got := EffortLabel("none"); got != "None" {
		t.Errorf("英文 EffortLabel(none) = %q，want None", got)
	}
}

func TestFastGUIEffortOptionsExcludeMaxAndIncludeFollowDefault(t *testing.T) {
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })
	i18n.SetLocaleFunc(func() string { return "zh-Hans" })

	opts := FastGUIEffortOptions()
	want := []string{"", "none", "low", "medium", "high", "xhigh"}
	if len(opts) != len(want) {
		t.Fatalf("FastGUIEffortOptions 长度 = %d，want %d（%+v）", len(opts), len(want), opts)
	}
	for i, v := range want {
		if opts[i].Value != v {
			t.Errorf("第 %d 项 Value = %q，want %q", i, opts[i].Value, v)
		}
		if opts[i].Value == "max" {
			t.Fatal("FastGUIEffortOptions 绝不能包含 max")
		}
	}
	if got := FastGUIEffortLabel(""); got != "跟随默认" {
		t.Errorf("FastGUIEffortLabel(\"\") = %q，want 跟随默认", got)
	}
	if got := FastGUIEffortLabel("low"); got != "低" {
		t.Errorf("FastGUIEffortLabel(\"low\") = %q，want 低", got)
	}
	i18n.SetLocaleFunc(func() string { return "en" })
	if got := FastGUIEffortLabel(""); got != "Follow default" {
		t.Errorf("英文 FastGUIEffortLabel(\"\") = %q，want Follow default", got)
	}
}
