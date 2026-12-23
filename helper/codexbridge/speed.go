package codexbridge

import (
	"cmp"
	"slices"

	"github.com/dzshzx/Zeta/helper/sessionproto"
)

func normOrRawSpeed(raw string) string {
	if v, ok := sessionproto.NormalizeSpeed(raw); ok {
		return v
	}
	return raw
}

// speedState 是会话的速度档（Codex 的 service_tier）。
type speedState struct {
	chosen string
	config string
	// thread 是新会话继承的速度档，或续接时 Codex 恢复的速度档。
	thread    string
	inherited bool
	tiers     map[string][]string
}

func (s *speedState) setConfig(raw string) {
	s.config = normOrRawSpeed(raw)
}

func (s *speedState) openThread(reported string, fresh bool) {
	s.thread, s.inherited = normOrRawSpeed(reported), fresh
	if fresh {
		s.thread = cmp.Or(s.thread, s.config)
		// Codex 打开会话时可能已经按当前模型降档，保留配置里的首选档位供后续换模型使用。
		if slices.Contains(sessionproto.KnownSpeedTiers, s.config) {
			s.thread = s.config
		}
	}
}

// wanted 是当前模型实际使用的速度档。无速度档清单且未显式选择时返回标准档（与 override 不发 serviceTier 一致）；
// 有速度档清单但当前模型不在清单里时保留首选档位，由 Codex 判断。
func (s speedState) wanted(model string) string {
	if s.chosen == "" && !s.hasAnyTier() {
		return sessionproto.SpeedStandard
	}
	want := normOrRawSpeed(cmp.Or(s.chosen, s.thread, sessionproto.SpeedStandard))
	tiers, listed := s.tiers[model]
	if listed && slices.Contains(sessionproto.KnownSpeedTiers, want) {
		return sessionproto.SpeedForModel(want, tiers, s.inherited && s.chosen == "")
	}
	return want
}

func (s speedState) hasAnyTier() bool {
	for _, tiers := range s.tiers {
		if len(tiers) > 0 {
			return true
		}
	}
	return false
}

// override 是开轮时要告诉 Codex 的速度档；为空时不发。只要有模型能用标准以外的档位，清单里的模型每轮都明说，标准也说：
// 会话的首选速度档保存在桥接里，换模型时重新按模型支持的档位计算。
// 没有一个模型有速度档（旧版 Codex、不支持的服务商/中转）又没选过时不发：旧版与中转认不得 serviceTier。
func (s speedState) override(model string) string {
	if s.chosen != "" {
		return s.wanted(model)
	}
	if !s.hasAnyTier() {
		return ""
	}
	if s.thread != "" && s.thread != sessionproto.SpeedStandard {
		return s.wanted(model)
	}
	if _, listed := s.tiers[model]; listed {
		return s.wanted(model)
	}
	return ""
}
