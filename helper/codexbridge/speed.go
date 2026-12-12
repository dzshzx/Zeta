package codexbridge

import (
	"cmp"
	"maps"
	"slices"

	"github.com/dzshzx/Zeta/helper/sessionproto"
)

// speedState 是会话的速度档（Codex 的 service_tier）。
type speedState struct {
	// chosen 是用户在这个对话里选的，没选过时为空
	chosen string
	// config 是配置里的默认，没设时为空
	config string
	// thread 是会话原来的：续接的照会话记录恢复，新会话照配置；没设时为空。当前模型不支持时 Codex 打开会话不报它，新会话用 config 补上
	thread string
	// tiers 是各模型标准以外能用的速度档；没拿到模型清单时为空
	tiers map[string][]string
}

// wanted 是当前模型 model 实际该用的速度档：选过的优先，模型不支持时按标准（同 Codex 终端，选的仍记着，换回支持的模型又生效）。
// 清单里没列的模型（带服务商前缀的写法等）和没拿到清单时照原样，由 Codex 判断。
func (s speedState) wanted(model string) string {
	want := cmp.Or(s.chosen, s.thread, sessionproto.SpeedStandard)
	if v, ok := sessionproto.NormalizeSpeed(want); ok {
		want = v
	}
	tiers, listed := s.tiers[model]
	if listed && slices.Contains(sessionproto.KnownSpeedTiers, want) && !slices.Contains(tiers, want) {
		return sessionproto.SpeedStandard
	}
	return want
}

// override 是开轮时要告诉 Codex 的速度档；为空时不发。只要有模型能用标准以外的档位，清单里的模型每轮都明说，标准也说：
// 模型不支持会话设的那一档时 Codex 只是不用，仍记着，换到支持的模型会自己用起来，报给这边的却是没设。
// 没有一个模型有速度档（旧版 Codex、不支持的服务商）又没选过时不发：旧版认不得 default。
func (s speedState) override(model string) string {
	_, listed := s.tiers[model]
	explicit := listed && slices.ContainsFunc(slices.Collect(maps.Values(s.tiers)), func(t []string) bool { return len(t) > 0 })
	if !explicit && s.chosen == "" && (s.thread == "" || s.thread == sessionproto.SpeedStandard) {
		return ""
	}
	return s.wanted(model)
}
