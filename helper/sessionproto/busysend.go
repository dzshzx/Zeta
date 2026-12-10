package sessionproto

import "strings"

// BusySendMode 是回复进行中发送新消息的时机（跨端、跨引擎统一为 3 档）。
type BusySendMode string

const (
	// BusySendAfterStep 默认档：不掐断当前步骤，在当前步骤刚完成时立即并入本轮。
	BusySendAfterStep BusySendMode = "after_step"
	// BusySendInterrupt 立即打断当前轮，并用新消息自动开启下一轮。
	BusySendInterrupt BusySendMode = "interrupt"
	// BusySendAfterTurn 暂扣在 Zeta 会话层，等当前整轮回复彻底结束后再开启新一轮。
	BusySendAfterTurn BusySendMode = "after_turn"
)

// ParseBusySendMode 规整字符串为合法的 BusySendMode。
// 历史默认值 "queue"、空值与未知值一律落入默认档 BusySendAfterStep；
// 历史立即发送值 "steer" 迁入 BusySendInterrupt；
// 仅显式 "after_turn" 启用整轮回复完成后发送。
func ParseBusySendMode(v string) BusySendMode {
	switch strings.TrimSpace(v) {
	case string(BusySendInterrupt), "steer":
		return BusySendInterrupt
	case string(BusySendAfterTurn):
		return BusySendAfterTurn
	default:
		return BusySendAfterStep
	}
}
