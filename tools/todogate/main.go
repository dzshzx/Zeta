// todogate 机械校验仓根 TODO.md 与 docs/task/ 治理不变量，由 scripts/check.sh 调用。
package main

import (
	"bufio"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// Violation 描述一条 TODO.md / docs/task/ 门禁违规。
type Violation struct {
	Rule    string
	File    string
	Line    int
	Message string
}

func (v Violation) String() string {
	if v.Line > 0 {
		return fmt.Sprintf("[%s] %s:%d: %s", v.Rule, v.File, v.Line, v.Message)
	}
	return fmt.Sprintf("[%s] %s: %s", v.Rule, v.File, v.Message)
}

// Config 控制 TODO.md 与 docs/task/ 门禁阈值。
type Config struct {
	MaxNext        int
	MaxActiveTasks int
}

var (
	inlineCodeRe = regexp.MustCompile("`[^`]*`")
	mdLinkRe     = regexp.MustCompile(`!?\[[^\]]*\]\(([^)\s]+)`)
	h2Re         = regexp.MustCompile(`^##\s+(.+?)\s*$`)
	uncheckedRe  = regexp.MustCompile(`^\s*-\s+\[\s\]`)
	checkedRe    = regexp.MustCompile(`^\s*-\s+\[[xX]\]`)
	anyTaskRe    = regexp.MustCompile(`^\s*-\s+\[[\sxX]\]`)
)

func isExternalOrAnchor(raw string) bool {
	if raw == "" || strings.HasPrefix(raw, "#") || strings.HasPrefix(raw, "/") || strings.HasPrefix(raw, "~/") {
		return true
	}
	for _, p := range []string{"http://", "https://", "mailto:", "file://"} {
		if strings.HasPrefix(raw, p) {
			return true
		}
	}
	return false
}

// CheckRepo 检查指定仓库根下的 TODO.md 与 docs/task/ 治理不变量。
func CheckRepo(root string, cfg Config) ([]Violation, error) {
	var out []Violation
	todoPath := filepath.Join(root, "TODO.md")
	data, err := os.ReadFile(todoPath)
	if err != nil {
		return nil, err
	}

	taskLinkRefs := map[string]int{}
	scanner := bufio.NewScanner(strings.NewReader(string(data)))
	inFence := false
	inNextSection := false
	nextCount := 0
	nextHeaderLine := 0
	lineNo := 0

	for scanner.Scan() {
		lineNo++
		line := scanner.Text()
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
			inFence = !inFence
			continue
		}
		if inFence {
			continue
		}

		if m := h2Re.FindStringSubmatch(line); m != nil {
			if strings.TrimSpace(m[1]) == "接下来做" {
				inNextSection = true
				nextHeaderLine = lineNo
			} else {
				inNextSection = false
			}
		} else if inNextSection && anyTaskRe.MatchString(line) {
			nextCount++
		}

		clean := inlineCodeRe.ReplaceAllString(line, "")
		for _, m := range mdLinkRe.FindAllStringSubmatch(clean, -1) {
			raw := m[1]
			if isExternalOrAnchor(raw) {
				continue
			}
			target := raw
			if idx := strings.IndexByte(target, '#'); idx >= 0 {
				target = target[:idx]
			}
			if target == "" {
				continue
			}
			norm := filepath.ToSlash(filepath.Clean(target))
			if strings.HasPrefix(norm, "docs/task/archive/") || strings.Contains("/"+norm, "/archive/") {
				out = append(out, Violation{
					Rule:    "archive-ref",
					File:    "TODO.md",
					Line:    lineNo,
					Message: fmt.Sprintf("TODO.md 禁止引用归档文档：%s", raw),
				})
				continue
			}
			abs := filepath.Join(root, filepath.FromSlash(norm))
			if _, statErr := os.Stat(abs); statErr != nil {
				out = append(out, Violation{
					Rule:    "broken-link",
					File:    "TODO.md",
					Line:    lineNo,
					Message: fmt.Sprintf("TODO.md 存在断链：%s", raw),
				})
				continue
			}
			if strings.HasPrefix(norm, "docs/task/") && norm != "docs/task/README.md" && strings.HasSuffix(norm, ".md") {
				taskLinkRefs[norm]++
			}
		}
	}

	if cfg.MaxNext > 0 && nextCount > cfg.MaxNext {
		out = append(out, Violation{
			Rule:    "next-limit",
			File:    "TODO.md",
			Line:    nextHeaderLine,
			Message: fmt.Sprintf("「接下来做」当前 %d 条，超过上限 %d 条", nextCount, cfg.MaxNext),
		})
	}

	archiveDir := filepath.Join(root, "docs", "task", "archive")
	if _, statErr := os.Stat(archiveDir); statErr == nil {
		out = append(out, Violation{
			Rule:    "archive-dir",
			File:    "docs/task/archive",
			Message: "禁止保留 docs/task/archive/，完成的任务文档应直接删除靠 Git 留史",
		})
	}

	taskDir := filepath.Join(root, "docs", "task")
	entries, err := os.ReadDir(taskDir)
	if err == nil {
		sort.Slice(entries, func(i, j int) bool { return entries[i].Name() < entries[j].Name() })
		activeTasks := 0
		for _, e := range entries {
			if e.IsDir() || !strings.HasSuffix(e.Name(), ".md") || e.Name() == "README.md" {
				continue
			}
			activeTasks++
			rel := filepath.ToSlash(filepath.Join("docs", "task", e.Name()))
			b, rerr := os.ReadFile(filepath.Join(taskDir, e.Name()))
			if rerr != nil {
				return out, rerr
			}
			checked, unchecked := countCheckboxes(string(b))
			if checked > 0 && unchecked == 0 {
				out = append(out, Violation{
					Rule:    "task-all-checked",
					File:    rel,
					Message: fmt.Sprintf("任务文档全部 %d 项进度已勾选但未删除收尾", checked),
				})
			}
			refs := taskLinkRefs[rel]
			if refs != 1 {
				out = append(out, Violation{
					Rule:    "one-doc-one-pointer",
					File:    rel,
					Message: fmt.Sprintf("1 份任务文档须在 TODO.md 恰好对应 1 条指针，当前被引用 %d 次", refs),
				})
			}
		}
		if cfg.MaxActiveTasks > 0 && activeTasks > cfg.MaxActiveTasks {
			out = append(out, Violation{
				Rule:    "active-task-limit",
				File:    "docs/task",
				Message: fmt.Sprintf("活跃任务文档当前 %d 份，超过上限 %d 份", activeTasks, cfg.MaxActiveTasks),
			})
		}
	}

	return out, nil
}

func countCheckboxes(content string) (checked, unchecked int) {
	inFence := false
	sc := bufio.NewScanner(strings.NewReader(content))
	for sc.Scan() {
		line := sc.Text()
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
			inFence = !inFence
			continue
		}
		if inFence {
			continue
		}
		if uncheckedRe.MatchString(line) {
			unchecked++
		} else if checkedRe.MatchString(line) {
			checked++
		}
	}
	return checked, unchecked
}

func main() {
	root := flag.String("root", ".", "repository root")
	maxNext := flag.Int("max-next", 5, "max items allowed in ## 接下来做")
	maxTasks := flag.Int("max-tasks", 4, "max active docs/task/*.md files")
	flag.Parse()

	vs, err := CheckRepo(*root, Config{MaxNext: *maxNext, MaxActiveTasks: *maxTasks})
	if err != nil {
		fmt.Fprintf(os.Stderr, "todogate: %v\n", err)
		os.Exit(2)
	}
	if len(vs) > 0 {
		for _, v := range vs {
			fmt.Fprintln(os.Stderr, v.String())
		}
		os.Exit(1)
	}
}
