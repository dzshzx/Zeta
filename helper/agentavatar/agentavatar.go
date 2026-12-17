// Package agentavatar 提供跨端（Android 与 Windows）共享的子代理头像配色、图案与哈希选型。
// 定义只维护在 agent_avatars.json 一处：Go 端通过 go:embed 加载，Android 端构建时打包进资源根目录。
package agentavatar

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"unicode/utf16"
)

//go:embed agent_avatars.json
var catalogJSON []byte

// Render 是两端共用的矢量渲染常量（画布尺寸、描边宽度与浅/深色透明度）。
type Render struct {
	ViewBox          int     `json:"view_box"`
	StrokeWidth      float64 `json:"stroke_width"`
	LightFillAlpha   float64 `json:"light_fill_alpha"`
	DarkFillAlpha    float64 `json:"dark_fill_alpha"`
	LightStrokeAlpha float64 `json:"light_stroke_alpha"`
	DarkStrokeAlpha  float64 `json:"dark_stroke_alpha"`
}

// Shape 是一种子代理头像的配色索引、第一条路径的旋转等分数与 SVG 路径列表。
// 第一条路径绕画布中心旋转 Copies 次，后续路径只绘制一次。
type Shape struct {
	Color  int      `json:"color"`
	Copies int      `json:"copies"`
	Paths  []string `json:"paths"`
}

// Catalog 是 agent_avatars.json 的完整结构。
type Catalog struct {
	Render Render   `json:"render"`
	Colors []string `json:"colors"`
	Shapes []Shape  `json:"shapes"`
}

var bundled = mustParse(catalogJSON)

func mustParse(data []byte) Catalog {
	c, err := parse(data)
	if err != nil {
		panic(fmt.Sprintf("agentavatar: 解析内嵌 agent_avatars.json 失败：%v", err))
	}
	return c
}

func parse(data []byte) (Catalog, error) {
	var c Catalog
	if err := json.Unmarshal(data, &c); err != nil {
		return Catalog{}, err
	}
	if err := validate(c); err != nil {
		return Catalog{}, err
	}
	return c, nil
}

func validate(c Catalog) error {
	if c.Render.ViewBox <= 0 {
		return fmt.Errorf("view_box 非法：%d", c.Render.ViewBox)
	}
	if c.Render.StrokeWidth <= 0 {
		return fmt.Errorf("stroke_width 非法：%v", c.Render.StrokeWidth)
	}
	for name, alpha := range map[string]float64{
		"light_fill_alpha":   c.Render.LightFillAlpha,
		"dark_fill_alpha":    c.Render.DarkFillAlpha,
		"light_stroke_alpha": c.Render.LightStrokeAlpha,
		"dark_stroke_alpha":  c.Render.DarkStrokeAlpha,
	} {
		if alpha <= 0 || alpha > 1 {
			return fmt.Errorf("%s 超出 (0, 1]：%v", name, alpha)
		}
	}
	if len(c.Colors) == 0 {
		return fmt.Errorf("colors 为空")
	}
	for i, hex := range c.Colors {
		if !isHexRGB(hex) {
			return fmt.Errorf("colors[%d] 不是 6 位十六进制 RGB：%q", i, hex)
		}
	}
	if len(c.Shapes) == 0 {
		return fmt.Errorf("shapes 为空")
	}
	for i, s := range c.Shapes {
		if s.Color < 0 || s.Color >= len(c.Colors) {
			return fmt.Errorf("shapes[%d].color=%d 越界（共 %d 色）", i, s.Color, len(c.Colors))
		}
		if s.Copies <= 0 {
			return fmt.Errorf("shapes[%d].copies=%d 必须大于 0", i, s.Copies)
		}
		if len(s.Paths) == 0 {
			return fmt.Errorf("shapes[%d].paths 为空", i)
		}
		for j, p := range s.Paths {
			if strings.TrimSpace(p) == "" {
				return fmt.Errorf("shapes[%d].paths[%d] 为空", i, j)
			}
		}
	}
	return nil
}

func isHexRGB(s string) bool {
	if len(s) != 6 {
		return false
	}
	for i := range len(s) {
		ch := s[i]
		if !((ch >= '0' && ch <= '9') || (ch >= 'a' && ch <= 'f') || (ch >= 'A' && ch <= 'F')) {
			return false
		}
	}
	return true
}

// RenderSpec 返回两端共用的矢量渲染常量。
func RenderSpec() Render {
	return bundled.Render
}

// Colors 返回全部头像配色（6 位十六进制 RGB，不含 #）的副本。
func Colors() []string {
	return slices.Clone(bundled.Colors)
}

// ColorHex 返回第 index 个配色的 6 位十六进制 RGB（不含 #）。
func ColorHex(index int) string {
	return bundled.Colors[index]
}

// ShapeCount 返回头像图案总数。
func ShapeCount() int {
	return len(bundled.Shapes)
}

// Shapes 返回全部头像图案定义的深拷贝。
func Shapes() []Shape {
	out := make([]Shape, len(bundled.Shapes))
	for i, s := range bundled.Shapes {
		out[i] = Shape{
			Color:  s.Color,
			Copies: s.Copies,
			Paths:  slices.Clone(s.Paths),
		}
	}
	return out
}

// ShapeAt 返回第 index 个头像图案定义的深拷贝。
func ShapeAt(index int) Shape {
	s := bundled.Shapes[index]
	return Shape{
		Color:  s.Color,
		Copies: s.Copies,
		Paths:  slices.Clone(s.Paths),
	}
}

// Index 按子代理 ID 的 UTF-16 码元序列计算确定性头像索引，确保含补充平面字符时两端结果一致。
func Index(id string) int {
	var hash uint64
	for _, unit := range utf16.Encode([]rune(id)) {
		hash = (hash*31 + uint64(unit)) % 2147483647
	}
	return int(hash % uint64(len(bundled.Shapes)))
}

// For 返回子代理 ID 对应的头像图案定义。
func For(id string) Shape {
	return ShapeAt(Index(id))
}
