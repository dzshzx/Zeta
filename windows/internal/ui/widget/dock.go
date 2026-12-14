package widget

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// 聊天底部停靠区几何参数：
// 托盘左右内缩 DockTrayInset，并通过 DockTrayOverlap 向下延展至底座顶角 G2 连续圆角弯弧之下
// （ShapeComposer r=28 在 x=16 处弯弧纵深约 2.4 DIP，远小于 8 DIP），由上层不透明底座遮盖衔接区，
// 避免底角悬空断线。

const (
	DockTrayInset   float32 = 20
	DockTrayOverlap float32 = 8
	DockRowHeight   float32 = ControlLG
)

// DockSurface 返回聊天底部主底座（输入栏、确认卡、接管卡）的统一连续圆角表面。
func DockSurface(k *Colors) Surface {
	return Surface{Shape: ShapeComposer, Fill: k.Field, Edge: k.Edge}
}

// DockShadow 为聊天底部主底座施加统一投影（全底部仅主底座带阴影，附着托盘不加阴影）。
func DockShadow(e ui.Element, k *Colors) ui.Element {
	return e.Style(s.Shadow(s.BoxShadow{Y: 2, Blur: 16, Color: k.PanelShadow}))
}

// DockTraySurface 返回紧贴主底座上方的无阴影附着托盘表面：仅保留顶角连续圆角，底边开放。
func DockTraySurface(k *Colors) Surface {
	return Surface{
		Shape:      Shape{Radii: [4]float32{RadiusCard, RadiusCard, 0, 0}},
		Fill:       k.DockTray,
		Edge:       k.Edge,
		OpenBottom: true,
	}
}

// DockTray 渲染附着在主底座顶部的单一无阴影托盘容器；调用方在 fn 内按需堆叠各段并用 1px Divider 分隔。
// 外层容器负责左右对称内缩，避免在 FillWidth 元素上叠加水平 Margin 导致宽度溢出。
func DockTray(fn func()) ui.Element {
	k := Of()
	var tray ui.Element
	ui.Box().Style(s.Width(s.Fill), s.Padding(0, DockTrayInset, 0, DockTrayInset), s.Margin(0, 0, -DockTrayOverlap, 0)).Children(func() {
		tray = DockTraySurface(k).Paint(ui.Column()).Style(s.Width(s.Fill), s.Overflow(s.Clip), s.Padding(0, 0, DockTrayOverlap, 0)).
			Children(fn)
	})
	return tray
}
