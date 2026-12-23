package widget

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// StatusTone 是全应用唯一的状态语义枚举。各领域只负责把领域状态映射到 StatusTone，
// 颜色、淡底、细边与图标统一由此处给出。状态色只放在图标、圆点、淡底细边和短状态词上，
// 成句的正文、副标题和统计行一律用默认字色或次要灰。

type StatusTone int

const (
	// StatusNeutral 是常态（已完成、空闲等不上色的中性状态）。
	StatusNeutral StatusTone = iota
	// StatusRunning 是进行中（回答中、运行中、连接中）：主题蓝。
	StatusRunning
	// StatusSuccess 是显式成功/在线（如已连接、已通过）：绿色。
	StatusSuccess
	// StatusWarning 是需要注意或等你确认：橙/琥珀色。
	StatusWarning
	// StatusError 是出错或失败：红色。
	StatusError
	// StatusDisabled 是已关闭、已停止或不可用：弱灰。
	StatusDisabled
)

// StatusDotSM 与 StatusDotMD 是状态圆点的两档标准直径。
const (
	StatusDotSM float32 = 6
	StatusDotMD float32 = 8
)

// StatusColor 返回画图形（圆点、图标）用的状态色。
func StatusColor(k *Colors, tone StatusTone) s.Color {
	switch tone {
	case StatusRunning:
		return k.PrimaryText
	case StatusSuccess:
		return k.Success
	case StatusWarning:
		return k.WarningGraphic
	case StatusError:
		return k.Error
	case StatusDisabled:
		return k.Quaternary
	default:
		return k.Tertiary
	}
}

// StatusTextColor 返回写一两个字状态词用的颜色。常态不额外染色，返回次要灰。
func StatusTextColor(k *Colors, tone StatusTone) s.Color {
	switch tone {
	case StatusRunning:
		return k.PrimaryText
	case StatusSuccess:
		return k.Success
	case StatusWarning:
		return k.Warning
	case StatusError:
		return k.Error
	case StatusDisabled:
		return k.DisabledText
	default:
		return k.Secondary
	}
}

// StatusFill 返回提示块、告警条等状态表面的淡底色。
func StatusFill(k *Colors, tone StatusTone) s.Color {
	switch tone {
	case StatusRunning, StatusSuccess, StatusWarning, StatusError:
		alpha := float32(0.08)
		if k.Dark {
			alpha = 0.14
		}
		return StatusColor(k, tone).Alpha(alpha)
	default:
		return k.Tint
	}
}

// StatusEdge 返回状态表面的柔和细边色。
func StatusEdge(k *Colors, tone StatusTone) s.Color {
	switch tone {
	case StatusRunning, StatusSuccess, StatusWarning, StatusError:
		alpha := float32(0.24)
		if k.Dark {
			alpha = 0.32
		}
		return StatusColor(k, tone).Alpha(alpha)
	default:
		return k.Divider
	}
}

// StatusDot 画一个实心状态圆点，直径建议传 StatusDotSM 或 StatusDotMD。
func StatusDot(tone StatusTone, size float32) ui.Element {
	return ui.Box().Style(s.Width(size), s.Height(size), s.Radius(size/2), s.Background(StatusColor(Of(), tone)), s.NoShrink(true))
}

// StatusDotHollow 画一个空心状态圆点（用于等待/空闲态）。
func StatusDotHollow(tone StatusTone, size float32) ui.Element {
	return ui.Box().Style(s.Width(size), s.Height(size), s.Radius(size/2), s.BorderWidth(1.5), s.BorderColor(StatusColor(Of(), tone)), s.NoShrink(true))
}

// StatusText 画行尾状态短标签（13 DIP + 语义状态色，不换行且不压缩）。
func StatusText(text string, tone StatusTone) ui.Element {
	return ui.Text(text).Style(s.FontSize(SizeBodyS), s.TextColor(StatusTextColor(Of(), tone)), s.SingleLine(true), s.NoShrink(true))
}
