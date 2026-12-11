package conv

import "testing"

func TestModelFallbackMsg(t *testing.T) {
	for _, tc := range []struct {
		e            event
		code, zh, en string
	}{
		{event{OriginalModel: "claude-opus-5-5", FallbackModel: "claude-opus-5", Trigger: "overloaded"}, "noticeModelFallbackTrigger",
			"模型已从 claude-opus-5-5 降级为 claude-opus-5（overloaded）", "Model fell back from claude-opus-5-5 to claude-opus-5 (overloaded)"},
		{event{OriginalModel: "claude-opus-5-5", FallbackModel: "claude-opus-5"}, "noticeModelFallback",
			"模型已从 claude-opus-5-5 降级为 claude-opus-5", "Model fell back from claude-opus-5-5 to claude-opus-5"},
		{event{FallbackModel: "claude-opus-5"}, "noticeModelFallbackTo", "模型已降级为 claude-opus-5", "Model fell back to claude-opus-5"},
		{event{Trigger: " overloaded "}, "noticeModelFallbackTrigger", "模型已触发降级（overloaded）", "Model fallback triggered (overloaded)"},
		{event{}, "noticeModelFallbackUnknown", "模型已触发降级", "Model fallback triggered"},
	} {
		m := modelFallbackMsg(tc.e)
		if m.Key != tc.code || m.In("") != tc.zh || m.In("en") != tc.en {
			t.Errorf("%+v：种类码 %q、中文 %q、英文 %q，想要 %q、%q、%q", tc.e, m.Key, m.In(""), m.In("en"), tc.code, tc.zh, tc.en)
		}
	}
}
