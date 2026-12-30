package designsync

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

func blockBeginMarker(id string) string { return fmt.Sprintf("<!-- designsync:begin %s -->", id) }
func blockEndMarker(id string) string   { return fmt.Sprintf("<!-- designsync:end %s -->", id) }

// VerifyManagedBlocks 逐字节比对规范文档内的托管块与代码真源渲染结果（Gate 1）。
func VerifyManagedBlocks(fileLabel, md string, want map[string]string) []Drift {
	keys := make([]string, 0, len(want))
	for k := range want {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	lines := strings.Split(md, "\n")
	var drifts []Drift
	for _, k := range keys {
		begin, end := blockBeginMarker(k), blockEndMarker(k)
		startIdx, endIdx, begins, ends := -1, -1, 0, 0
		for i, ln := range lines {
			t := strings.TrimSpace(ln)
			if t == begin {
				begins++
				if startIdx < 0 {
					startIdx = i
				}
			} else if t == end {
				ends++
				if startIdx >= 0 && endIdx < 0 {
					endIdx = i
				}
			}
		}
		if begins != 1 || ends != 1 || startIdx < 0 || endIdx <= startIdx {
			drifts = append(drifts, Drift{
				File:    fileLabel,
				Rule:    "managed-block",
				Message: fmt.Sprintf("托管块 %s 标记异常（begin=%d end=%d），请运行 designsync generate", k, begins, ends),
			})
			continue
		}
		got := strings.Join(lines[startIdx+1:endIdx], "\n")
		if got != want[k] {
			gLines := strings.Split(got, "\n")
			wLines := strings.Split(want[k], "\n")
			maxLen := max(len(gLines), len(wLines))
			for i := 0; i < maxLen; i++ {
				hasG := i < len(gLines)
				hasW := i < len(wLines)
				if !hasG || !hasW {
					wl := "<missing>"
					if hasW {
						wl = fmt.Sprintf("%q", wLines[i])
					}
					gl := "<missing>"
					if hasG {
						gl = fmt.Sprintf("%q", gLines[i])
					}
					drifts = append(drifts, Drift{
						File:    fileLabel,
						Rule:    "token-drift",
						Line:    startIdx + 2 + i,
						Message: fmt.Sprintf("block=%s 代码=%s 文档=%s", k, wl, gl),
					})
					continue
				}
				if gLines[i] != wLines[i] {
					drifts = append(drifts, Drift{
						File:    fileLabel,
						Rule:    "token-drift",
						Line:    startIdx + 2 + i,
						Message: fmt.Sprintf("block=%s 代码=%q 文档=%q", k, wLines[i], gLines[i]),
					})
				}
			}
		}
	}
	return drifts
}

// UpdateManagedBlocks 将规范文档中所有托管块原地替换为最新代码真源内容。
func UpdateManagedBlocks(md string, want map[string]string) (string, error) {
	keys := make([]string, 0, len(want))
	for k := range want {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	lines := strings.Split(md, "\n")
	for _, k := range keys {
		begin, end := blockBeginMarker(k), blockEndMarker(k)
		startIdx, endIdx, begins, ends := -1, -1, 0, 0
		for i, ln := range lines {
			t := strings.TrimSpace(ln)
			if t == begin {
				begins++
				if startIdx < 0 {
					startIdx = i
				}
			} else if t == end {
				ends++
				if startIdx >= 0 && endIdx < 0 {
					endIdx = i
				}
			}
		}
		if begins != 1 || ends != 1 || startIdx < 0 || endIdx <= startIdx {
			return "", fmt.Errorf("托管块 %s 标记缺失或重复（begin=%d end=%d）", k, begins, ends)
		}
		replacement := strings.Split(want[k], "\n")
		next := make([]string, 0, len(lines)-(endIdx-startIdx-1)+len(replacement))
		next = append(next, lines[:startIdx+1]...)
		next = append(next, replacement...)
		next = append(next, lines[endIdx:]...)
		lines = next
	}
	return strings.Join(lines, "\n"), nil
}

var (
	reBlurFunc        = regexp.MustCompile(`(?i)backdrop-filter\s*:[^;\n]*\bblur\s*\(`)
	reBackdropProp    = regexp.MustCompile(`(?i)\bbackdrop-filter\b`)
	reAndroidBlurID   = regexp.MustCompile(`(?i)\b(miuix-glass|miuix-blur|ClearGlass|clearGlass|clearPanelGlass|ClearGlassButton|rememberLayerBackdrop|layerBackdrop|drawBackdrop|PageLayerBackdrop|pageBlurSource|rememberPageBackdrop)\b`)
	reFractionalSp    = regexp.MustCompile(`[0-9]+\.[0-9]+\.sp\b`)
	reLetterSpacingSp = regexp.MustCompile(`letterSpacing\s*=\s*\(?-?[0-9]+\.[0-9]+\)?\.sp\b`)
	reFracTypePx      = regexp.MustCompile(`(?i)\b(fontSize|lineHeight)\s*:\s*[0-9]+\.[0-9]+px\b`)
	reWindowsBleed    = regexp.MustCompile(`\b(NestedBlockSurface|widget\.Frost|ChatGPT|Cascadia Mono|RadiusComposer|StatusDotSM|TableHeaderAttrs|RowFeedback)\b`)
	reSingleCanvas    = regexp.MustCompile(`(?i)(Single Canvas Project|one Zeta Android Stitch Canvas project)`)
	reSpacingClaim    = regexp.MustCompile(`(?i)([0-9]+)-tier\s+(?:` + "`?4dp`?" + `\s+)?(?:baseline|spacing|ZetaSpacing)`)
	reSpacingParens   = regexp.MustCompile(`(?i)` + "`?" + `\bZetaSpacing\b` + "`?" + `\s*\(([0-9]+)\s+tiers?\)`)
	reControlClaim    = regexp.MustCompile(`(?i)([0-9]+)-tier\s+(?:` + "`?ZetaControlSize`?" + `|control)`)
	reControlParens   = regexp.MustCompile(`(?i)` + "`?" + `\bZetaControlSize\b` + "`?" + `\s*\(([0-9]+)\s+tiers?\)`)
	reCornerClaim     = regexp.MustCompile(`(?i)([0-9]+)-tier\s+(?:` + "`?ZetaCorner`?" + `|corner)`)
	reCornerParens    = regexp.MustCompile(`(?i)` + "`?" + `\bZetaCorner\b` + "`?" + `\s*\(([0-9]+)\s+tiers?\)`)
	reAndroidBleed    = regexp.MustCompile(`\b(MiuixTheme|ZetaCorner|SolidSurface|miuix-glass|miuix-blur|ClearGlass)\b`)
	reSurfaceBlur     = regexp.MustCompile(`\bSurface\.Blur\b`)
	reBanCtx          = regexp.MustCompile(`(?i)(?:\b(?:ban|bans|banned|forbid|forbids|forbidden|never|prohibit|prohibits|prohibited|removed|deleted)\b|禁|严禁|禁止|废除|移除|删除)`)
)

func parseFence(ln string) (ch byte, count int, rest string, ok bool) {
	i := 0
	for i < len(ln) && ln[i] == ' ' && i < 3 {
		i++
	}
	if i >= len(ln) || (ln[i] != '`' && ln[i] != '~') {
		return 0, 0, "", false
	}
	ch = ln[i]
	j := i
	for j < len(ln) && ln[j] == ch {
		j++
	}
	count = j - i
	if count < 3 {
		return 0, 0, "", false
	}
	rest = ln[j:]
	return ch, count, rest, true
}

func checkTierClaim(drifts *[]Drift, fileLabel string, lineNo int, ln string, re *regexp.Regexp, label string, want int) {
	for _, m := range re.FindAllStringSubmatch(ln, -1) {
		if n, err := strconv.Atoi(m[1]); err == nil && n != want {
			*drifts = append(*drifts, Drift{
				File:    fileLabel,
				Rule:    "prose-tier-mismatch",
				Line:    lineNo,
				Message: fmt.Sprintf("散文宣称 %d 档 %s，但实为 %d 档", n, label, want),
			})
		}
	}
}

// ValidateRedlines 执行零外部依赖的平台红线预检（Gate 2）。
func ValidateRedlines(fileLabel, md, platform string, androidTokens *AndroidTokens) []Drift {
	var drifts []Drift
	lines := strings.Split(md, "\n")
	inFence := false
	var fenceChar byte
	fenceLen := 0
	inTypographyYAML := false
	for i, ln := range lines {
		lineNo := i + 1
		trim := strings.TrimSpace(ln)
		if ch, count, rest, ok := parseFence(ln); ok {
			if !inFence {
				if ch != '`' || !strings.ContainsRune(rest, '`') {
					inFence = true
					fenceChar = ch
					fenceLen = count
					continue
				}
			} else if ch == fenceChar && count >= fenceLen && strings.Trim(rest, " \t\r") == "" {
				inFence = false
				fenceChar = 0
				fenceLen = 0
				inTypographyYAML = false
				continue
			}
		}
		if inFence {
			if trim == "typography:" {
				inTypographyYAML = true
			} else if len(ln) > 0 && ln[0] != ' ' && ln[0] != '\t' && strings.HasSuffix(trim, ":") {
				inTypographyYAML = false
			}
		}
		isBanProse := !inFence && reBanCtx.MatchString(ln)

		switch platform {
		case "android":
			// 零模糊：全文禁止出现 backdrop-filter: ... blur(...)；代码块内禁止出现 backdrop-filter。
			if reBlurFunc.MatchString(ln) || (inFence && reBackdropProp.MatchString(ln)) {
				drifts = append(drifts, Drift{File: fileLabel, Rule: "zero-blur", Line: lineNo, Message: "Android 规范严禁出现 backdrop-filter blur 声明（120Hz 零实时模糊红线）"})
			}
			if m := reAndroidBlurID.FindString(ln); m != "" && (inFence || !isBanProse) {
				drifts = append(drifts, Drift{File: fileLabel, Rule: "zero-blur", Line: lineNo, Message: fmt.Sprintf("Android 规范严禁非禁用语境提及 %s", m)})
			}
			if !isBanProse {
				noLetterSpacing := reLetterSpacingSp.ReplaceAllString(ln, "")
				if m := reFractionalSp.FindString(noLetterSpacing); m != "" {
					drifts = append(drifts, Drift{File: fileLabel, Rule: "fractional-sp", Line: lineNo, Message: fmt.Sprintf("禁止小数 .sp 字号或行高：%s", m)})
				}
			}
			if inTypographyYAML {
				if m := reFracTypePx.FindString(ln); m != "" {
					drifts = append(drifts, Drift{File: fileLabel, Rule: "fractional-sp", Line: lineNo, Message: fmt.Sprintf("typography 块禁止小数 px：%s", m)})
				}
			}
			if m := reWindowsBleed.FindString(ln); m != "" {
				drifts = append(drifts, Drift{File: fileLabel, Rule: "platform-bleed", Line: lineNo, Message: fmt.Sprintf("Android 规范混入 Windows 专属标识符：%s", m)})
			}
			if m := reSingleCanvas.FindString(ln); m != "" {
				drifts = append(drifts, Drift{File: fileLabel, Rule: "single-canvas-regression", Line: lineNo, Message: fmt.Sprintf("检测到已废弃的单 Canvas 限制表述：%q", m)})
			}
			if androidTokens != nil {
				checkTierClaim(&drifts, fileLabel, lineNo, ln, reSpacingClaim, "ZetaSpacing", len(androidTokens.Spacing))
				checkTierClaim(&drifts, fileLabel, lineNo, ln, reSpacingParens, "ZetaSpacing", len(androidTokens.Spacing))
				checkTierClaim(&drifts, fileLabel, lineNo, ln, reControlClaim, "ZetaControlSize", len(androidTokens.ControlSize))
				checkTierClaim(&drifts, fileLabel, lineNo, ln, reControlParens, "ZetaControlSize", len(androidTokens.ControlSize))
				checkTierClaim(&drifts, fileLabel, lineNo, ln, reCornerClaim, "ZetaCorner", len(androidTokens.Corner))
				checkTierClaim(&drifts, fileLabel, lineNo, ln, reCornerParens, "ZetaCorner", len(androidTokens.Corner))
			}
		case "windows":
			if m := reAndroidBleed.FindString(ln); m != "" {
				drifts = append(drifts, Drift{File: fileLabel, Rule: "platform-bleed", Line: lineNo, Message: fmt.Sprintf("Windows 规范混入 Android 专属标识符：%s", m)})
			}
			if reSurfaceBlur.MatchString(ln) && (inFence || !isBanProse) {
				drifts = append(drifts, Drift{File: fileLabel, Rule: "removed-surface-blur", Line: lineNo, Message: "Windows 已移除 Surface.Blur，不得作为有效接口或字段记录"})
			}
		}
	}
	return drifts
}

// checkPlatformBytes 使用内存中的规范文本快照执行 Gate 1 + Gate 2，避免二次读盘 TOCTOU。
func checkPlatformBytes(repoRoot, platform, docContent string) ([]Drift, error) {
	switch platform {
	case "android":
		tok, err := ExtractAndroid(repoRoot)
		if err != nil {
			return nil, err
		}
		drifts := VerifyManagedBlocks(AndroidSpecPath, docContent, RenderAndroidBlocks(tok))
		drifts = append(drifts, ValidateRedlines(AndroidSpecPath, docContent, "android", &tok)...)
		return drifts, nil
	case "windows":
		tok, err := ExtractWindows(repoRoot)
		if err != nil {
			return nil, err
		}
		drifts := VerifyManagedBlocks(WindowsSpecPath, docContent, RenderWindowsBlocks(tok))
		drifts = append(drifts, ValidateRedlines(WindowsSpecPath, docContent, "windows", nil)...)
		return drifts, nil
	default:
		return nil, fmt.Errorf("未知平台 %q（仅支持 android 或 windows）", platform)
	}
}

// CheckPlatform 对单个平台执行 Gate 1 + Gate 2。
func CheckPlatform(repoRoot, platform string) ([]Drift, error) {
	var relDoc string
	switch platform {
	case "android":
		relDoc = AndroidSpecPath
	case "windows":
		relDoc = WindowsSpecPath
	default:
		return nil, fmt.Errorf("未知平台 %q（仅支持 android 或 windows）", platform)
	}
	raw, err := os.ReadFile(filepath.Join(repoRoot, filepath.FromSlash(relDoc)))
	if err != nil {
		return nil, err
	}
	return checkPlatformBytes(repoRoot, platform, string(raw))
}

// CheckRepo 对 Android 与 Windows 两份规范执行纯 Go 门禁（Gate 1 + Gate 2）。
func CheckRepo(repoRoot string) ([]Drift, error) {
	var all []Drift
	for _, p := range []string{"android", "windows"} {
		ds, err := CheckPlatform(repoRoot, p)
		if err != nil {
			return nil, err
		}
		all = append(all, ds...)
	}
	return all, nil
}

// GenerateRepo 就地刷新两份设计规范内的托管块。
func GenerateRepo(repoRoot string) error {
	a, err := ExtractAndroid(repoRoot)
	if err != nil {
		return err
	}
	if err := updateSpecFile(filepath.Join(repoRoot, filepath.FromSlash(AndroidSpecPath)), RenderAndroidBlocks(a)); err != nil {
		return err
	}
	w, err := ExtractWindows(repoRoot)
	if err != nil {
		return err
	}
	return updateSpecFile(filepath.Join(repoRoot, filepath.FromSlash(WindowsSpecPath)), RenderWindowsBlocks(w))
}

func updateSpecFile(path string, blocks map[string]string) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	updated, err := UpdateManagedBlocks(string(raw), blocks)
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	if updated == string(raw) {
		return nil
	}
	return os.WriteFile(path, []byte(updated), 0o644)
}
