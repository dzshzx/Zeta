package chatpage

import (
	"fmt"
	"strconv"
	"strings"
	"sync"

	"github.com/dzshzx/Zeta/helper/agentavatar"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func agentAvatar(id string, size float32) {
	shape := agentShapes[agentavatar.Index(id)]
	src := shape.light
	if widget.Of().Dark {
		src = shape.dark
	}
	ui.Image(src()).Style(style.Width(size), style.Height(size), style.NoShrink(true)).AccessHidden(true)
}

type agentShape struct {
	light, dark func() *ui.SVG
}

// 第一条路径绕圆心等分，后面的路径只画一次。每种配色只在第一次显示时解析 SVG。
func buildAgentShape(render agentavatar.Render, colorHex string, shape agentavatar.Shape) agentShape {
	center := render.ViewBox / 2
	strokeWidth := formatSVGFloat(render.StrokeWidth)
	draw := func(fillAlpha float64, strokeColor string, strokeAlpha float64) *ui.SVG {
		var svg strings.Builder
		fmt.Fprintf(
			&svg,
			`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %d %d" fill="#%s" fill-opacity="%s" stroke-width="%s" stroke-linejoin="round" stroke="%s" stroke-opacity="%s">`,
			render.ViewBox,
			render.ViewBox,
			colorHex,
			formatSVGFloat(fillAlpha),
			strokeWidth,
			strokeColor,
			formatSVGFloat(strokeAlpha),
		)
		for j := range shape.Copies {
			fmt.Fprintf(&svg, `<path transform="rotate(%d %d %d)" d="%s"/>`, 360*j/shape.Copies, center, center, shape.Paths[0])
		}
		for _, path := range shape.Paths[1:] {
			fmt.Fprintf(&svg, `<path d="%s"/>`, path)
		}
		svg.WriteString("</svg>")
		return ui.MustParseSVG([]byte(svg.String()))
	}
	return agentShape{
		light: sync.OnceValue(func() *ui.SVG { return draw(render.LightFillAlpha*0.68, "#fff", render.LightStrokeAlpha) }),
		dark:  sync.OnceValue(func() *ui.SVG { return draw(render.DarkFillAlpha*0.72, "#000", render.DarkStrokeAlpha) }),
	}
}

func formatSVGFloat(v float64) string {
	return strconv.FormatFloat(v, 'f', -1, 64)
}

var agentShapes = func() []agentShape {
	render := agentavatar.RenderSpec()
	shapes := agentavatar.Shapes()
	out := make([]agentShape, len(shapes))
	for i, s := range shapes {
		out[i] = buildAgentShape(render, agentavatar.ColorHex(s.Color), s)
	}
	return out
}()
