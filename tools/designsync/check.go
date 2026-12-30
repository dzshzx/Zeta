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
				var gl, wl string
				if i < len(gLines) {
					gl = gLines[i]
				}
				if i < len(wLines) {
					wl = wLines[i]
				}
				if gl != wl {
					drifts = append(drifts, Drift{
						File:    fileLabel,
						Rule:    "token-drift",
						Line:    startIdx + 2 + i,
						Message: fmt.Sprintf("block=%s 代码=%q 文档=%q", k, wl, gl),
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
	reBlurFunc      = regexp.MustCompile(`(?i)backdrop-filter\s*:\s*blur`)
	reBackdropProp  = regexp.MustCompile(`(?i)\bbackdrop-filter\b`)
	reAndroidBlurID = regexp.MustCompile(`(?i)\b(miuix-glass|miuix-blur|ClearGlass|rememberLayerBackdrop|layerBackdrop|drawBackdrop)\b`)
	reFractionalSp  = regexp.MustCompile(`[0-9]+\.[0-9]+\.sp\b`)
	reFracTypePx    = regexp.MustCompile(`(?i)\b(fontSize|lineHeight)\s*:\s*[0-9]+\.[0-9]+px\b`)
	reWindowsBleed  = regexp.MustCompile(`\b(NestedBlockSurface|widget\.Frost|ChatGPT|Cascadia Mono|RadiusComposer|StatusDotSM|TableHeaderAttrs|RowFeedback)\b`)
	reSingleCanvas  = regexp.MustCompile(`(?i)(Single Canvas Project|one Zeta Android Stitch Canvas project)`)
	reSpacingClaim  = regexp.MustCompile(`(?i)([0-9]+)-tier\s+(?:` + "`4dp`" + `\s+)?(?:baseline|spacing|ZetaSpacing)`)
	reControlClaim  = regexp.MustCompile(`(?i)([0-9]+)-tier\s+(?:` + "`?ZetaControlSize`?" + `|control)`)
	reAndroidBleed  = regexp.MustCompile(`\b(MiuixTheme|ZetaCorner|SolidSurface|miuix-glass|miuix-blur|ClearGlass)\b`)
	reSurfaceBlur   = regexp.MustCompile(`\bSurface\.Blur\b`)
	reBanCtx        = regexp.MustCompile(`(?i)(ban|bans|banned|forbid|forbids|forbidden|never|prohibit|prohibits|prohibited|zero-blur|without|removed|deleted|禁|严禁|禁止|废除|移除|删除)`)
)

// ValidateRedlines 执行零外部依赖的平台红线预检（Gate 2）。
func ValidateRedlines(fileLabel, md, platform string, androidTokens *AndroidTokens) []Drift {
	var drifts []Drift
	lines := strings.Split(md, "\n")
	inFence := false
	inTypographyYAML := false
	for i, ln := range lines {
		lineNo := i + 1
		trim := strings.TrimSpace(ln)
		if strings.HasPrefix(trim, "```") {
			inFence = !inFence
			if !inFence {
				inTypographyYAML = false
			}
			continue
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
			// 零模糊：全文禁止出现字面量 backdrop-filter: blur；代码块内禁止出现 backdrop-filter。
			if reBlurFunc.MatchString(ln) || (inFence && reBackdropProp.MatchString(ln)) {
				drifts = append(drifts, Drift{File: fileLabel, Rule: "zero-blur", Line: lineNo, Message: "Android 规范严禁出现 backdrop-filter blur 声明（120Hz 零实时模糊红线）"})
			}
			if m := reAndroidBlurID.FindString(ln); m != "" && (inFence || !isBanProse) {
				drifts = append(drifts, Drift{File: fileLabel, Rule: "zero-blur", Line: lineNo, Message: fmt.Sprintf("Android 规范严禁非禁用语境提及 %s", m)})
			}
			if m := reFractionalSp.FindString(ln); m != "" && !strings.Contains(ln, "letterSpacing") && !isBanProse {
				drifts = append(drifts, Drift{File: fileLabel, Rule: "fractional-sp", Line: lineNo, Message: fmt.Sprintf("禁止小数 .sp 字号或行高：%s", m)})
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
				if m := reSpacingClaim.FindStringSubmatch(ln); m != nil {
					if n, err := strconv.Atoi(m[1]); err == nil && n != len(androidTokens.Spacing) {
						drifts = append(drifts, Drift{File: fileLabel, Rule: "prose-tier-mismatch", Line: lineNo, Message: fmt.Sprintf("散文宣称 %d-tier 间距，但 ZetaSpacing 实为 %d 档", n, len(androidTokens.Spacing))})
					}
				}
				if m := reControlClaim.FindStringSubmatch(ln); m != nil {
					if n, err := strconv.Atoi(m[1]); err == nil && n != len(androidTokens.ControlSize) {
						drifts = append(drifts, Drift{File: fileLabel, Rule: "prose-tier-mismatch", Line: lineNo, Message: fmt.Sprintf("散文宣称 %d-tier 控件高度，但 ZetaControlSize 实为 %d 档", n, len(androidTokens.ControlSize))})
					}
				}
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

// CheckPlatform 对单个平台执行 Gate 1 + Gate 2。
func CheckPlatform(repoRoot, platform string) ([]Drift, error) {
	switch platform {
	case "android":
		tok, err := ExtractAndroid(repoRoot)
		if err != nil {
			return nil, err
		}
		raw, err := os.ReadFile(filepath.Join(repoRoot, filepath.FromSlash(AndroidSpecPath)))
		if err != nil {
			return nil, err
		}
		md := string(raw)
		drifts := VerifyManagedBlocks(AndroidSpecPath, md, RenderAndroidBlocks(tok))
		drifts = append(drifts, ValidateRedlines(AndroidSpecPath, md, "android", &tok)...)
		return drifts, nil
	case "windows":
		tok, err := ExtractWindows(repoRoot)
		if err != nil {
			return nil, err
		}
		raw, err := os.ReadFile(filepath.Join(repoRoot, filepath.FromSlash(WindowsSpecPath)))
		if err != nil {
			return nil, err
		}
		md := string(raw)
		drifts := VerifyManagedBlocks(WindowsSpecPath, md, RenderWindowsBlocks(tok))
		drifts = append(drifts, ValidateRedlines(WindowsSpecPath, md, "windows", nil)...)
		return drifts, nil
	default:
		return nil, fmt.Errorf("未知平台 %q（仅支持 android 或 windows）", platform)
	}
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
