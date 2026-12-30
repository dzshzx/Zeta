// Package designsync 实现双端设计规范的代码真源提取、托管块渲染、红线预检与多项目 Stitch Canvas 同步守卫。
package designsync

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
)

// AndroidSpecPath 与 WindowsSpecPath 是仓内双端规范的相对路径真源。
const (
	AndroidSpecPath = "docs/design/android-design.md"
	WindowsSpecPath = "docs/design/windows-design.md"
	StateRelPath    = ".stitch/designsync-state.json"
)

// DimToken 表示带单位的尺寸或描边令牌。
type DimToken struct {
	Name  string
	Value string
	Unit  string
	File  string
	Line  int
}

// FloatToken 表示无量纲浮点令牌（如透明度）。
type FloatToken struct {
	Name  string
	Value string
	File  string
	Line  int
}

// IntToken 表示整数令牌（如字号或字重）。
type IntToken struct {
	Name  string
	Value int
	File  string
	Line  int
}

// TypeRole 表示排版语义角色。
type TypeRole struct {
	Name       string
	FontFamily string
	FontSize   int // 单位 px（Android 上等价整数 sp）
	LineHeight int // 0 表示继承上游默认行高
	FontWeight int
	Tnum       bool
	Note       string
	File       string
	Line       int
}

// MotionSpring 表示一条物理弹簧或过渡参数记录。
type MotionSpring struct {
	Name         string
	Kind         string // "folme" 或 "window"
	Damping      string
	Response     string // 单位秒，window 弹簧为空
	Stiffness    string // window 弹簧直存值，folme 弹簧由 (2*pi/response)^2 推导
	TweenMs      int    // 非零时表示同时配对的 tween 时长
	TimingFunc   string
	DurationNote string
	File         string
	Line         int
}

// ColorPair 表示双态颜色令牌（均以 CSS #RRGGBB 或 #RRGGBBAA 存储）。
type ColorPair struct {
	Name   string
	Light  string
	Dark   string
	Source string // "miuix" 或 "zeta" 或 "windows"
	File   string
	Line   int
}

// AndroidTokens 汇总从 gradle/libs.versions.toml、Miuix 基线与 Kotlin 真源提取的 Android 设计令牌。
type AndroidTokens struct {
	MiuixVersion  string
	MiuixColors   []ColorPair
	ZetaColors    []ColorPair
	TypeRoles     []TypeRole
	FontWeights   []IntToken
	Spacing       []DimToken
	Stroke        []DimToken
	IconSize      []DimToken
	ControlSize   []DimToken
	HandleSize    []DimToken
	DotSize       []DimToken
	Elevation     []DimToken
	Corner        []DimToken
	Alpha         []FloatToken
	MotionSprings []MotionSpring
	EffectsFastMs int
}

// WindowsTokens 汇总经 go/ast 从 windows/internal/ui/widget 提取的桌面端设计令牌。
type WindowsTokens struct {
	Colors      []ColorPair
	FontSizes   []IntToken
	FontWeights []IntToken
	Radii       []DimToken
	StatusDots  []DimToken
	Sans        string
	Mono        string
}

// Drift 描述代码真源、规范文档或红线门禁中的一项不一致。
type Drift struct {
	File    string
	Rule    string
	Line    int
	Message string
}

func (d Drift) String() string {
	loc := d.File
	if d.Line > 0 {
		if loc != "" {
			loc = fmt.Sprintf("%s:%d", loc, d.Line)
		} else {
			loc = fmt.Sprintf("line %d", d.Line)
		}
	}
	if loc != "" {
		return fmt.Sprintf("[%s] %s: %s", d.Rule, loc, d.Message)
	}
	return fmt.Sprintf("[%s] %s", d.Rule, d.Message)
}

func kebab(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= 'A' && c <= 'Z' {
			if i > 0 && ((s[i-1] >= 'a' && s[i-1] <= 'z') || (s[i-1] >= '0' && s[i-1] <= '9')) {
				b.WriteByte('-')
			}
			b.WriteByte(c + 32)
		} else {
			b.WriteByte(c)
		}
	}
	return b.String()
}

func sha256Hex(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

func unifiedLineDiff(labelA, a, labelB, b string) string {
	la := strings.Split(a, "\n")
	lb := strings.Split(b, "\n")
	var out strings.Builder
	fmt.Fprintf(&out, "--- %s\n+++ %s\n", labelA, labelB)
	maxLen := max(len(la), len(lb))
	diffs := 0
	for i := 0; i < maxLen; i++ {
		var sa, sb string
		if i < len(la) {
			sa = la[i]
		}
		if i < len(lb) {
			sb = lb[i]
		}
		if sa != sb {
			fmt.Fprintf(&out, "@@ line %d @@\n- %s\n+ %s\n", i+1, sa, sb)
			diffs++
			if diffs >= 20 {
				out.WriteString("... (truncated)\n")
				break
			}
		}
	}
	return out.String()
}
