package uidlint

import (
	"bufio"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// Slot 表示受监控的设计 Token 语义槽。
type Slot string

const (
	SlotSpacing  Slot = "spacing"
	SlotIconSize Slot = "icon_size"
	SlotRawSp    Slot = "raw_sp"
)

// Hit 记录一处未收敛至 Token 的硬编码字面量。
type Hit struct {
	Package string
	File    string
	Line    int
	Slot    Slot
	Value   string
}

func (h Hit) String() string {
	return fmt.Sprintf("[%s] %s:%d: %s", h.Slot, h.File, h.Line, h.Value)
}

// Counts 记录某个包在三个语义槽上的命中数。
type Counts struct {
	Spacing  int
	IconSize int
	RawSp    int
}

// Report 汇总整仓扫描结果。
type Report struct {
	ByPackage map[string]Counts
	Hits      []Hit
}

// BudgetRelPath 是签入仓库的分包分槽绝对上限表路径。
const BudgetRelPath = "scripts/uidlint-budget.txt"

const androidPrefix = "app/src/main/kotlin/com/dzshzx/zeta/"

// tokenSourceExempt 为设计 Token 真源定义文件本身，允许直接书写字面量。
var tokenSourceExempt = map[string]bool{
	androidPrefix + "ui/components/ZetaSpacing.kt":    true,
	androidPrefix + "ui/components/ZetaSizing.kt":     true,
	androidPrefix + "ui/components/ZetaType.kt":       true,
	androidPrefix + "ui/components/ZetaFonts.kt":      true,
	androidPrefix + "ui/components/ZetaAlpha.kt":      true,
	androidPrefix + "ui/components/ZetaMotion.kt":     true,
	androidPrefix + "ui/components/ZetaColors.kt":     true,
	androidPrefix + "ui/components/StatusTone.kt":     true,
	androidPrefix + "ui/components/miuix/Surfaces.kt": true,
	androidPrefix + "ui/components/miuix/Dividers.kt": true,
}

// ScanSource 对单个 Kotlin 源码文本扫描三类语义槽。
func ScanSource(pkg, relPath, src string) []Hit {
	toks := lexKotlin(src)
	var hits []Hit
	seen := map[hitKey]bool{}
	addHit := func(tokIdx int, line int, slot Slot, val string) {
		k := hitKey{tokIdx: tokIdx, slot: slot}
		if seen[k] {
			return
		}
		seen[k] = true
		hits = append(hits, Hit{
			Package: pkg,
			File:    relPath,
			Line:    line,
			Slot:    slot,
			Value:   val,
		})
	}

	n := len(toks)
	for i := 0; i < n; i++ {
		t := toks[i]

		// 1. spacing：padding(...) / PaddingValues(...) / spacedBy(...) 里的直接非零 .dp 实参
		if t.kind == tokIdent && (t.text == "padding" || t.text == "PaddingValues" || t.text == "spacedBy") &&
			i+1 < n && toks[i+1].kind == tokLParen {
			if end := matchParen(toks, i+1); end > i+1 {
				scanDirectDpArgs(toks, i+2, end, func(tokIdx, line int, num string) {
					addHit(tokIdx, line, SlotSpacing, num+".dp")
				})
			}
		}

		// 2. spacing：Spacer(Modifier.width/height/size(N.dp))
		if t.kind == tokIdent && t.text == "Spacer" && i+1 < n && toks[i+1].kind == tokLParen {
			if end := matchParen(toks, i+1); end > i+1 {
				for j := i + 2; j < end; j++ {
					if toks[j].kind == tokIdent &&
						(toks[j].text == "width" || toks[j].text == "height" || toks[j].text == "size") &&
						j+1 < end && toks[j+1].kind == tokLParen {
						if subEnd := matchParen(toks, j+1); subEnd > j+1 && subEnd < end {
							scanDirectDpArgs(toks, j+2, subEnd, func(tokIdx, line int, num string) {
								addHit(tokIdx, line, SlotSpacing, num+".dp")
							})
						}
					}
				}
			}
		}

		// 3. icon_size：Icon(...) 跨行实参中 modifier 的 .size/.requiredSize/.width/.height(N.dp)
		if t.kind == tokIdent && t.text == "Icon" && i+1 < n && toks[i+1].kind == tokLParen {
			if end := matchParen(toks, i+1); end > i+1 {
				for j := i + 2; j < end; j++ {
					if toks[j].kind == tokIdent &&
						(toks[j].text == "size" || toks[j].text == "requiredSize" ||
							toks[j].text == "width" || toks[j].text == "height") &&
						j+1 < end && toks[j+1].kind == tokLParen {
						if subEnd := matchParen(toks, j+1); subEnd > j+1 && subEnd < end {
							scanDirectDpArgs(toks, j+2, subEnd, func(tokIdx, line int, num string) {
								addHit(tokIdx, line, SlotIconSize, num+".dp")
							})
						}
					}
				}
			}
		}

		// 4. raw_sp：任意非零 <num>.sp（排除 letterSpacing = ... 字距微调）
		if t.kind == tokNumber && i+2 < n &&
			toks[i+1].kind == tokDot &&
			toks[i+2].kind == tokIdent && toks[i+2].text == "sp" {
			if !isZeroNumber(t.text) && !isLetterSpacingValue(toks, i) {
				addHit(i, t.line, SlotRawSp, t.text+".sp")
			}
		}
	}

	return hits
}

type hitKey struct {
	tokIdx int
	slot   Slot
}

// matchParen 返回 toks[open] ('(') 对应的闭合 ')' 下标；找不到返回 -1。
func matchParen(toks []token, open int) int {
	depth := 0
	for i := open; i < len(toks); i++ {
		switch toks[i].kind {
		case tokLParen:
			depth++
		case tokRParen:
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}

// scanDirectDpArgs 扫描括号内顶层实参列表中的直接非零 <num>.dp（跳过嵌套调用与算术表达式）。
func scanDirectDpArgs(toks []token, start, end int, onHit func(tokIdx, line int, num string)) {
	depth := 0
	for i := start; i < end; i++ {
		switch toks[i].kind {
		case tokLParen, tokLBrace:
			depth++
			continue
		case tokRParen, tokRBrace:
			if depth > 0 {
				depth--
			}
			continue
		}
		if depth != 0 {
			continue
		}
		if toks[i].kind == tokNumber && i+2 < end &&
			toks[i+1].kind == tokDot &&
			toks[i+2].kind == tokIdent && toks[i+2].text == "dp" {
			if isZeroNumber(toks[i].text) {
				continue
			}
			prevOK := i == start ||
				toks[i-1].kind == tokComma ||
				toks[i-1].kind == tokAssign
			nextIdx := i + 3
			nextOK := nextIdx == end || toks[nextIdx].kind == tokComma
			if prevOK && nextOK {
				onHit(i, toks[i].line, toks[i].text)
			}
		}
	}
}

func isZeroNumber(s string) bool {
	clean := strings.TrimRight(strings.ReplaceAll(s, "_", ""), "fF")
	v, err := strconv.ParseFloat(clean, 64)
	return err == nil && v == 0
}

// isLetterSpacingValue 判断 toks[numIdx] 是否处于 letterSpacing = ...（含负数 (-0.2).sp 或 -0.2.sp）。
func isLetterSpacingValue(toks []token, numIdx int) bool {
	j := numIdx - 1
	// 允许 (-0.2).sp 或 -0.2.sp 形式
	for j >= 0 && (toks[j].kind == tokOp || toks[j].kind == tokLParen) {
		j--
	}
	if j >= 1 && toks[j].kind == tokAssign && toks[j-1].kind == tokIdent && toks[j-1].text == "letterSpacing" {
		return true
	}
	return false
}

// packageForRelPath 把仓库相对路径归类到分包预算键（如 ui/chat、ui/components/miuix、assistant）。
func packageForRelPath(rel string) (string, bool) {
	rel = filepath.ToSlash(rel)
	if !strings.HasPrefix(rel, androidPrefix) || !strings.HasSuffix(rel, ".kt") {
		return "", false
	}
	if tokenSourceExempt[rel] {
		return "", false
	}
	rest := strings.TrimPrefix(rel, androidPrefix)
	dir := filepath.ToSlash(filepath.Dir(rest))
	if dir == "assistant" || strings.HasPrefix(dir, "assistant/") {
		return "assistant", true
	}
	if dir == "ui" || strings.HasPrefix(dir, "ui/") {
		return dir, true
	}
	return "", false
}

// ScanRepo 扫描仓库中全部 Android UI / assistant Kotlin 文件。
func ScanRepo(root string) (Report, error) {
	rep := Report{ByPackage: map[string]Counts{}}
	roots := []string{
		filepath.Join(root, filepath.FromSlash(androidPrefix+"ui")),
		filepath.Join(root, filepath.FromSlash(androidPrefix+"assistant")),
	}
	for _, base := range roots {
		if _, err := os.Stat(base); os.IsNotExist(err) {
			continue
		}
		err := filepath.WalkDir(base, func(path string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if d.IsDir() || !strings.HasSuffix(d.Name(), ".kt") {
				return nil
			}
			rel, err := filepath.Rel(root, path)
			if err != nil {
				return err
			}
			relSlash := filepath.ToSlash(rel)
			pkg, ok := packageForRelPath(relSlash)
			if !ok {
				return nil
			}
			if _, exists := rep.ByPackage[pkg]; !exists {
				rep.ByPackage[pkg] = Counts{}
			}
			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			hits := ScanSource(pkg, relSlash, string(data))
			c := rep.ByPackage[pkg]
			for _, h := range hits {
				switch h.Slot {
				case SlotSpacing:
					c.Spacing++
				case SlotIconSize:
					c.IconSize++
				case SlotRawSp:
					c.RawSp++
				}
			}
			rep.ByPackage[pkg] = c
			rep.Hits = append(rep.Hits, hits...)
			return nil
		})
		if err != nil {
			return rep, err
		}
	}
	sort.Slice(rep.Hits, func(i, j int) bool {
		if rep.Hits[i].File != rep.Hits[j].File {
			return rep.Hits[i].File < rep.Hits[j].File
		}
		if rep.Hits[i].Line != rep.Hits[j].Line {
			return rep.Hits[i].Line < rep.Hits[j].Line
		}
		return rep.Hits[i].Slot < rep.Hits[j].Slot
	})
	return rep, nil
}

// ParseBudget 解析 scripts/uidlint-budget.txt 预算文件。
func ParseBudget(content string) (map[string]Counts, error) {
	out := map[string]Counts{}
	sc := bufio.NewScanner(strings.NewReader(content))
	lineNo := 0
	for sc.Scan() {
		lineNo++
		line := sc.Text()
		if idx := strings.IndexByte(line, '#'); idx >= 0 {
			line = line[:idx]
		}
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) != 4 {
			return nil, fmt.Errorf("第 %d 行格式无效（期望 <包名> spacing=N icon_size=N raw_sp=N）：%s", lineNo, line)
		}
		pkg := fields[0]
		if _, dup := out[pkg]; dup {
			return nil, fmt.Errorf("第 %d 行包名重复：%s", lineNo, pkg)
		}
		var c Counts
		seen := map[string]bool{}
		for _, kv := range fields[1:] {
			parts := strings.SplitN(kv, "=", 2)
			if len(parts) != 2 {
				return nil, fmt.Errorf("第 %d 行字段无效：%s", lineNo, kv)
			}
			v, err := strconv.Atoi(parts[1])
			if err != nil || v < 0 {
				return nil, fmt.Errorf("第 %d 行数值无效：%s", lineNo, kv)
			}
			if seen[parts[0]] {
				return nil, fmt.Errorf("第 %d 行槽位重复：%s", lineNo, parts[0])
			}
			seen[parts[0]] = true
			switch parts[0] {
			case string(SlotSpacing):
				c.Spacing = v
			case string(SlotIconSize):
				c.IconSize = v
			case string(SlotRawSp):
				c.RawSp = v
			default:
				return nil, fmt.Errorf("第 %d 行未知槽位：%s", lineNo, parts[0])
			}
		}
		out[pkg] = c
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

// FormatBudget 按字典序输出标准预算表内容。
func FormatBudget(byPkg map[string]Counts) string {
	pkgs := make([]string, 0, len(byPkg))
	for p := range byPkg {
		pkgs = append(pkgs, p)
	}
	sort.Strings(pkgs)
	var b strings.Builder
	b.WriteString("# Android UI 设计 Token 跨行语义槽分包棘轮预算（只许降不许升，由 tools/uidlint/ 校验）\n")
	b.WriteString("# 刷新清单可运行：go run ./tools/uidlint/cmd/uidlint\n")
	for _, p := range pkgs {
		c := byPkg[p]
		fmt.Fprintf(&b, "%s spacing=%d icon_size=%d raw_sp=%d\n", p, c.Spacing, c.IconSize, c.RawSp)
	}
	return b.String()
}

// Violation 描述一条预算超限违规。
type Violation struct {
	Package string
	Slot    Slot
	Actual  int
	Cap     int
	Message string
	Samples []Hit
}

func (v Violation) String() string {
	var b strings.Builder
	b.WriteString(v.Message)
	for _, s := range v.Samples {
		b.WriteString("\n  ")
		b.WriteString(s.String())
	}
	return b.String()
}

// CheckRepo 对照 scripts/uidlint-budget.txt 校验整仓分包分槽预算（只许降不许升）。
func CheckRepo(root string) ([]Violation, error) {
	budgetData, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(BudgetRelPath)))
	if err != nil {
		return nil, fmt.Errorf("读取预算文件 %s 失败：%w", BudgetRelPath, err)
	}
	budget, err := ParseBudget(string(budgetData))
	if err != nil {
		return nil, fmt.Errorf("解析 %s 失败：%w", BudgetRelPath, err)
	}
	rep, err := ScanRepo(root)
	if err != nil {
		return nil, err
	}

	pkgs := make([]string, 0, len(rep.ByPackage))
	for p := range rep.ByPackage {
		pkgs = append(pkgs, p)
	}
	sort.Strings(pkgs)

	var vs []Violation
	for _, pkg := range pkgs {
		actual := rep.ByPackage[pkg]
		capCounts, ok := budget[pkg]
		if !ok {
			if actual.Spacing > 0 || actual.IconSize > 0 || actual.RawSp > 0 {
				vs = append(vs, Violation{
					Package: pkg,
					Message: fmt.Sprintf(
						"uidlint: %s 未在 %s 登记预算，新增 UI 包默认零硬编码预算（当前 spacing=%d icon_size=%d raw_sp=%d），请改用 ZetaSpacing/ZetaIconSize/ZetaType",
						pkg, BudgetRelPath, actual.Spacing, actual.IconSize, actual.RawSp,
					),
					Samples: sampleHits(rep.Hits, pkg, "", 8),
				})
			}
			continue
		}
		checkSlot := func(slot Slot, got, capVal int) {
			if got > capVal {
				vs = append(vs, Violation{
					Package: pkg,
					Slot:    slot,
					Actual:  got,
					Cap:     capVal,
					Message: fmt.Sprintf(
						"uidlint: %s 的 %s 槽硬编码数从上限 %d 涨到 %d（只许降不许升，请改用设计 Token）",
						pkg, slot, capVal, got,
					),
					Samples: sampleHits(rep.Hits, pkg, slot, 8),
				})
			}
		}
		checkSlot(SlotSpacing, actual.Spacing, capCounts.Spacing)
		checkSlot(SlotIconSize, actual.IconSize, capCounts.IconSize)
		checkSlot(SlotRawSp, actual.RawSp, capCounts.RawSp)
	}

	return vs, nil
}

func sampleHits(hits []Hit, pkg string, slot Slot, limit int) []Hit {
	var out []Hit
	for _, h := range hits {
		if h.Package != pkg {
			continue
		}
		if slot != "" && h.Slot != slot {
			continue
		}
		out = append(out, h)
		if len(out) >= limit {
			break
		}
	}
	return out
}
