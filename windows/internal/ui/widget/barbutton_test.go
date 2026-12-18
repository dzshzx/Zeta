package widget

import (
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/hub/chat"
)

// 模型按钮按图标键画什么（同手机版 ModelButton 的 ModelIcon）：Claude、Codex 各系列有自己的图标，Antigravity 写元素符号，
// Orchestrator 是外框加中间的元素，「默认」是三笔星号，别的（含 codex.gpt、认不出的元素）一律是面具。
func TestModelMarkFor(t *testing.T) {
	cases := []struct {
		key  string
		want ModelMark
	}{
		{"claude.fable", ModelMark{Icon: IconModelClaudeFable}},
		{"claude.opus", ModelMark{Icon: IconModelClaudeOpus}},
		{"claude.sonnet", ModelMark{Icon: IconModelClaudeSonnet}},
		{"claude.haiku", ModelMark{Icon: IconModelClaudeHaiku}},
		{"claude.mythos", ModelMark{Icon: IconModelClaudeMythos}},
		{"codex.astra", ModelMark{Icon: IconModelCodexAstra}},
		{"codex.sol", ModelMark{Icon: IconModelCodexSol}},
		{"codex.terra", ModelMark{Icon: IconModelCodexTerra}},
		{"codex.luna", ModelMark{Icon: IconModelCodexLuna}},
		{"codex.gpt", ModelMark{Icon: IconModelGeneric}},
		{"agy.neon", ModelMark{Symbol: "Ne"}},
		{"agy.helium", ModelMark{Symbol: "He"}},
		{"agy.hydrogen", ModelMark{Symbol: "H"}},
		{"agy.carbon", ModelMark{Symbol: "C"}},
		{"agy.argon", ModelMark{Symbol: "Ar"}},
		{"agy.xenon", ModelMark{Icon: IconModelGeneric}},
		{"agy.orch", ModelMark{Halo: true}},
		{"agy.orch.neon", ModelMark{Halo: true, Symbol: "Ne"}},
		{"agy.orch.helium", ModelMark{Halo: true, Symbol: "He"}},
		{"agy.orch.argon", ModelMark{Halo: true, Symbol: "Ar"}},
		{"agy.orch.xenon", ModelMark{Halo: true}},
		{"default", ModelMark{Icon: IconModelDefault}},
		{"generic", ModelMark{Icon: IconModelGeneric}},
		{"", ModelMark{Icon: IconModelGeneric}},
		{"claude", ModelMark{Icon: IconModelGeneric}},
	}
	for _, tc := range cases {
		if got := ModelMarkFor(tc.key); got != tc.want {
			t.Errorf("%q：%+v，应为 %+v", tc.key, got, tc.want)
		}
	}
	// 和中枢的图标键接得上：模型 ID 经 chat.ModelIconKey 到图标
	ids := map[string]ModelMark{
		"claude-opus-5-5":                {Icon: IconModelClaudeOpus},
		"gpt-6.2-astra":                  {Icon: IconModelCodexAstra},
		"gemini-helium":                  {Symbol: "He"},
		"gemini-helium-tiered-xhigh":     {Symbol: "He"},
		"gemini-4-hydrogen-tiered-high":  {Symbol: "H"},
		"gemini-pro-orchestrator":        {Halo: true, Symbol: "C"},
		"gemini-pro-orchestrator-carbon": {Halo: true, Symbol: "C"},
		"":                               {Icon: IconModelDefault},
		"gpt-5.4":                        {Icon: IconModelGeneric},
	}
	for id, want := range ids {
		if got := ModelMarkFor(chat.ModelIconKey(id)); got != want {
			t.Errorf("%q（%s）：%+v，应为 %+v", id, chat.ModelIconKey(id), got, want)
		}
	}
}

const (
	zetaIconsKt   = "../../../../app/src/main/kotlin/com/dzshzx/zeta/ui/components/miuix/ZetaIcons.kt"
	modelButtonKt = "../../../../app/src/main/kotlin/com/dzshzx/zeta/ui/chat/ModelButton.kt"
)

func TestAgyElementsMatchAndroid(t *testing.T) {
	raw, err := os.ReadFile(modelButtonKt)
	if err != nil {
		t.Fatal(err)
	}
	block := regexp.MustCompile(`agyElements\s*=\s*mapOf\(([^)]*)\)`).FindSubmatch(raw)
	if block == nil {
		t.Fatal("ModelButton.kt 中未找到 agyElements = mapOf(...)")
	}
	got := map[string]string{}
	for _, m := range regexp.MustCompile(`"([^"]+)"\s+to\s+"([^"]+)"`).FindAllSubmatch(block[1], -1) {
		got[string(m[1])] = string(m[2])
	}
	if len(got) != len(agyElements) {
		t.Fatalf("Android agyElements (%v) 与 Windows (%v) 数量不一致", got, agyElements)
	}
	for el, sym := range agyElements {
		if got[el] != sym {
			t.Errorf("元素 %q：Android=%q，Windows=%q", el, got[el], sym)
		}
		if key := chat.ModelIconKey("gemini-" + el); key != "agy."+el {
			t.Errorf("中枢未识别元素 %q：ModelIconKey = %q，期望 %q", el, key, "agy."+el)
		}
	}
}

func TestBarIconsMatchAndroid(t *testing.T) {
	kt, err := os.ReadFile(zetaIconsKt)
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		"plus": "Plus", "server": "Server",
		"shield-m": "ShieldM", "shield-a": "ShieldA", "shield-p": "ShieldP", "shield-e": "ShieldE", "shield-alert": "ShieldAlert",
		"harness-claude": "HarnessClaude", "harness-agy": "HarnessAgy", "harness-codex": "HarnessCodex",
		"model-claude-fable": "ModelClaudeFable", "model-claude-opus": "ModelClaudeOpus", "model-claude-sonnet": "ModelClaudeSonnet",
		"model-claude-haiku": "ModelClaudeHaiku", "model-claude-mythos": "ModelClaudeMythos",
		"model-codex-astra": "ModelCodexAstra", "model-codex-sol": "ModelCodexSol", "model-codex-terra": "ModelCodexTerra",
		"model-codex-luna": "ModelCodexLuna", "model-orchestrator-halo": "ModelOrchestratorHalo",
		"model-default": "ModelDefault", "model-generic": "ModelGeneric",
		"ultracode-on": "UltracodeOn", "ultracode-off": "UltracodeOff", "bolt-double": "BoltDouble",
	}
	for file, name := range files {
		svg, err := os.ReadFile("icons/" + file + ".svg")
		if err != nil {
			t.Fatal(err)
		}
		want := ktStrokes(t, string(kt), name)
		got := svgStrokes(string(svg))
		if !slices.Equal(got, want) {
			t.Errorf("%s.svg 和 ZetaIcons.%s 不一样：\n svg %q\n  kt %q", file, name, got, want)
		}
	}
}

func TestUltracodeBoltIsSteerBolt(t *testing.T) {
	d := func(file string) string {
		svg, err := os.ReadFile("icons/" + file + ".svg")
		if err != nil {
			t.Fatal(err)
		}
		m := regexp.MustCompile(` d="([^"]*)"`).FindSubmatch(svg)
		if m == nil {
			t.Fatalf("%s.svg 没有路径", file)
		}
		return string(m[1])
	}
	if on, bolt := d("ultracode-on"), d("bolt"); on != bolt {
		t.Errorf("ultracode-on.svg 的闪电 %q 和 bolt.svg 的 %q 不是同一道", on, bolt)
	}
}

var (
	ktLiteral = regexp.MustCompile(`"([^"]*)"`)
	ktWidth   = regexp.MustCompile(`width = ([0-9.]+)f`)
	ktAlpha   = regexp.MustCompile(`alpha = ([0-9.]+)f`)
	ktCall    = regexp.MustCompile(`\b(line|solid|shield|addPath)\(`)
	svgPath   = regexp.MustCompile(`<path [^>]*/>`)
	svgAttr   = regexp.MustCompile(`([a-z-]+)="([^"]*)"`)
	subpath   = regexp.MustCompile(`M[^M]*`)
)

func stroke(kind string, width, opacity float64, rule, d string) []string {
	var out []string
	for _, s := range subpath.FindAllString(strings.Join(strings.Fields(d), " "), -1) {
		out = append(out, strings.Join([]string{kind, strconv.FormatFloat(width, 'g', -1, 64), strconv.FormatFloat(opacity, 'g', -1, 64), rule, strings.TrimSpace(s)}, "|"))
	}
	return out
}

func svgStrokes(svg string) []string {
	var out []string
	for _, p := range svgPath.FindAllString(svg, -1) {
		attr := map[string]string{}
		for _, m := range svgAttr.FindAllStringSubmatch(p, -1) {
			attr[m[1]] = m[2]
		}
		num := func(k string, def float64) float64 {
			if v, err := strconv.ParseFloat(attr[k], 64); err == nil {
				return v
			}
			return def
		}
		if attr["fill"] == "currentColor" {
			out = append(out, stroke("fill", 0, num("fill-opacity", 1), attr["fill-rule"], attr["d"])...)
		} else {
			out = append(out, stroke("line", num("stroke-width", 1.7), num("stroke-opacity", 1), "", attr["d"])...)
		}
	}
	slices.Sort(out)
	return out
}

func ktBlock(t *testing.T, kt, head string) string {
	t.Helper()
	i := strings.Index(kt, head)
	if i < 0 {
		t.Fatalf("ZetaIcons.kt 里没有 %q", head)
	}
	depth := 0
	for j := i; j < len(kt); j++ {
		switch kt[j] {
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				return kt[i : j+1]
			}
		}
	}
	t.Fatalf("%q 的大括号没配平", head)
	return ""
}

func ktArgs(s string, open int) string {
	depth := 0
	for j := open; j < len(s); j++ {
		switch s[j] {
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 {
				return s[open+1 : j]
			}
		}
	}
	return s[open+1:]
}

func ktStrokes(t *testing.T, kt, name string) []string {
	t.Helper()
	block := ktBlock(t, kt, "val "+name+": ImageVector")
	vars := map[string]string{}
	for _, m := range regexp.MustCompile(`val (\w+) =\s*((?:"[^"]*"\s*\+?\s*)+)`).FindAllStringSubmatch(block, -1) {
		vars[m[1]] = ktJoin(m[2])
	}
	var out []string
	for _, loc := range ktCall.FindAllStringSubmatchIndex(block, -1) {
		call := block[loc[2]:loc[3]]
		args := ktArgs(block, loc[1]-1)
		d := ktJoin(args)
		if d == "" {
			if v, ok := vars[strings.TrimSpace(strings.SplitN(args, ",", 2)[0])]; ok {
				d = v
			}
		}
		width, opacity := 1.7, 1.0
		if m := ktWidth.FindStringSubmatch(args); m != nil {
			width, _ = strconv.ParseFloat(m[1], 64)
		}
		if m := ktAlpha.FindStringSubmatch(args); m != nil {
			opacity, _ = strconv.ParseFloat(m[1], 64)
		}
		switch call {
		case "line":
			out = append(out, stroke("line", width, opacity, "", d)...)
		case "solid":
			out = append(out, stroke("fill", 0, opacity, "", d)...)
		case "addPath":
			rule := ""
			if strings.Contains(args, "EvenOdd") {
				rule = "evenodd"
			}
			out = append(out, stroke("fill", 0, 1, rule, d)...)
		case "shield":
			outline := ktJoin(ktBlock(t, kt, "private fun shield("))
			out = append(out, stroke("line", 1.7, 1, "", outline)...)
			out = append(out, stroke("line", 1.7, 1, "", d)...)
		}
	}
	slices.Sort(out)
	return out
}

func ktJoin(s string) string {
	var b strings.Builder
	for _, m := range ktLiteral.FindAllStringSubmatch(s, -1) {
		b.WriteString(m[1])
	}
	return b.String()
}

func TestGaugeMatchesAndroid(t *testing.T) {
	one := gaugeSVG(1, 1, 0)
	for _, want := range []string{`M3.100 12.000A8.9 8.9 0 0 1 20.900 12.000" stroke-opacity="1.0"`, `M12 12L12.000 6.500`, `cx="12" cy="12" r="1.7"`} {
		if !strings.Contains(one, want) {
			t.Errorf("一格亮着的表盘没有 %q：%s", want, one)
		}
	}
	if dim := gaugeSVG(0, 1, 0); !strings.Contains(dim, `stroke-opacity="0.4"`) || !strings.Contains(dim, `L12.000 6.500`) {
		t.Errorf("不知道档位时格子应是暗的、指针朝上：%s", dim)
	}
	// 四格亮两格：每格 60°，指针指着第二格的正中 150+1.5×60=240°
	two := gaugeSVG(2, 4, 0)
	if n := strings.Count(two, `stroke-opacity="1.0"`); n != 2 || strings.Count(two, `stroke-opacity="0.4"`) != 2 {
		t.Errorf("四格亮两格：亮 %d 格：%s", n, two)
	}
	if !strings.Contains(two, `L9.250 7.237`) {
		t.Errorf("四格亮两格的指针没指着 240°：%s", two)
	}
	if Gauge(5, 4, 0) != Gauge(4, 4, 0) || Gauge(-1, 4, 0) != Gauge(0, 4, 0) {
		t.Error("档位超出格数时应按满格、负数按不知道画")
	}
}

// Ultracode 开着时表盘压在闪电上：先画闪电（在刻度底下），路径和手机版 ZetaIcons 的 ULTRACODE_UNDER_GAUGE 一字不差；按开没开分开缓存。
func TestGaugeUltracodeBoltMatchesAndroid(t *testing.T) {
	kt, err := os.ReadFile(zetaIconsKt)
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`ULTRACODE_UNDER_GAUGE = "([^"]*)"`).FindSubmatch(kt)
	if m == nil {
		t.Fatal("ZetaIcons.kt 里没有 ULTRACODE_UNDER_GAUGE")
	}
	want := `<path d="` + string(m[1]) + `" stroke-width="1.5"/>`
	on := gaugeSVG(2, 4, 1)
	if i := strings.Index(on, want); i < 0 || i > strings.Index(on, `stroke-opacity`) {
		t.Errorf("开着时应先画和手机版一样的闪电 %q：%s", want, on)
	}
	if strings.Contains(gaugeSVG(2, 4, 0), want) {
		t.Error("关着时不该画闪电")
	}
	bolt := Gauge(2, 4, 1)
	if bolt == Gauge(2, 4, 0) || bolt != Gauge(2, 4, 1) {
		t.Error("表盘应按 Ultracode 开没开分开缓存")
	}
}

func TestGaugeUltrafastBoltsMatchAndroid(t *testing.T) {
	kt, err := os.ReadFile(zetaIconsKt)
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`ULTRAFAST_UNDER_GAUGE\s*=\s*"([^"]*)"`).FindSubmatch(kt)
	if m == nil {
		t.Fatal("ZetaIcons.kt 里没有 ULTRAFAST_UNDER_GAUGE")
	}
	path := string(m[1])
	if strings.Count(path, "M") != 2 || !strings.Contains(gaugeSVG(2, 4, 2), `d="`+path+`" fill="currentColor" stroke="none"`) {
		t.Fatal("Ultrafast 表盘应包含与 Android 一致的两道实心闪电")
	}
	if dual := Gauge(2, 4, 2); dual == Gauge(2, 4, 0) || dual == Gauge(2, 4, 1) || dual != Gauge(2, 4, 2) {
		t.Fatal("双闪电表盘的缓存应与其他表盘分开")
	}
}
