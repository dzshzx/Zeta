// 多工具统一读数入库：按 (tool, account) 读取 rate-limits*.jsonl，仅保留周限订阅池读数并显式保留精度步长。
package usagestats

import (
	"math"
	"os"

	"github.com/dzshzx/Zeta/helper/acctlog"
)

// collectReadingsFor 读取 src 对应的 rate-limits*.jsonl 并增量入库。
// 同一 limit_id（如 codex、claude_gpt）下含 5h 与周限两类窗口，仅入库周限窗口（window_minutes >= minWeeklyWindowMinutes）
// 且属于订阅池的读数，避免 5h 窗口污染周限周期估算。
func collectReadingsFor(ctx *Context, src Source) error {
	path := ctx.Args.rateLimitLogFor(src.Tool(), src.AccountName())
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return nil
	}
	_, err = ctx.SyncFiles(src, []string{path}, func(string) string { return "@rate-limits" }, func(ctx *Context, path, name string, offset int64, state *fileState) (int64, int, error) {
		return ingestReadingFile(ctx, src, path, offset)
	}, nil)
	return err
}

func ingestReadingFile(ctx *Context, src Source, path string, offset int64) (int64, int, error) {
	return readJSONL(ctx, src.Name(), path, offset, func(line []byte) (int, error) {
		return ingestReadingLine(ctx, src, line)
	})
}

func ingestReadingLine(ctx *Context, src Source, line []byte) (int, error) {
	rec, err := decodeObject(line)
	if err != nil {
		return 0, err
	}
	ts, err := requireNum(rec, "ts")
	if err != nil {
		return 0, err
	}
	used, err := requireNum(rec, "used_percentage")
	if err != nil {
		return 0, err
	}
	resets, err := requireNum(rec, "resets_at")
	if err != nil {
		return 0, err
	}
	var droppedFrom *float64
	if from, present, err := numField(rec, "dropped_from"); err != nil {
		return 0, err
	} else if present {
		droppedFrom = floatp(from)
	}
	limitID, err := readingLineLimitID(rec, src.Tool())
	if err != nil {
		return 0, err
	}
	winMins, err := readingLineWindowMinutes(rec, limitID)
	if err != nil {
		return 0, err
	}
	// 仅记周限订阅池周期，防止同 limit_id 的 5h 窗口污染周限 CycleIndex。
	if winMins < minWeeklyWindowMinutes || !isSubscriptionPool(limitID) {
		return 0, nil
	}
	step, err := readingLineStep(rec, used)
	if err != nil {
		return 0, err
	}
	acctID := strOr(rec, "account_id")
	added, err := ctx.AddReadingFull(
		src.Name(), src.Tool(), src.AccountName(), acctID,
		limitID, winMins, ts, used, step, int64(resets), droppedFrom,
	)
	if err != nil || !added {
		return 0, err
	}
	return 1, nil
}

func readingLineLimitID(rec map[string]any, tool string) (string, error) {
	if s, err := strField(rec, "limit_id"); err != nil {
		return "", err
	} else if s != nil && *s != "" {
		return normalizeReadingLimitID(tool, *s), nil
	}
	if s, err := strField(rec, "window"); err != nil {
		return "", err
	} else if s != nil && *s != "" {
		return normalizeReadingLimitID(tool, *s), nil
	}
	if tool == "" || tool == acctlog.ToolClaude {
		return weekLimitID, nil
	}
	return tool, nil
}

func normalizeReadingLimitID(tool, lid string) string {
	if tool != acctlog.ToolAgy {
		return lid
	}
	switch lid {
	case "seven_day_gemini":
		return "gemini"
	case "seven_day_claude_gpt":
		return "claude_gpt"
	default:
		return lid
	}
}

func readingLineWindowMinutes(rec map[string]any, limitID string) (int64, error) {
	n, present, err := numField(rec, "window_minutes")
	if err != nil {
		return 0, err
	}
	if present && n > 0 {
		return int64(n), nil
	}
	if limitID == "five_hour" || limitID == "session" {
		return 300, nil
	}
	return weekMinutes, nil
}

// readingLineStep 读取显式精度步长（含 step == 0 的连续精度）；历史缺省行按数值是否整数兼容回退。
func readingLineStep(rec map[string]any, used float64) (float64, error) {
	step, present, err := numField(rec, "step")
	if err != nil {
		return 0, err
	}
	if present {
		if step < 0 {
			return 0, nil
		}
		return step, nil
	}
	if used == math.Trunc(used) {
		return 1.0, nil
	}
	return 0.0, nil
}
