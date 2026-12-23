package usagestats

import (
	"reflect"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/helper/acctlog"
)

func TestReadingLineAcceptanceRules(t *testing.T) {
	ctx := newTestContext(t)
	lines := []string{
		`{"ts": 1790000001, "used_percentage": 31.0, "resets_at": 1790442000.0}`,
		`{"ts": 1790000002, "used_percentage": 31.0, "resets_at": 1.790442e9}`,
		`{"ts": "1790000003", "used_percentage": "31.5", "resets_at": 1790442000}`,
		`{"ts": 1790000004, "used_percentage": true, "resets_at": 1790442000.7}`,
		`{"ts": 1790000005, "used_percentage": 32, "resets_at": 1790442000, "dropped_from": null}`,
		`{"ts": 1790000006, "used_percentage": 33, "resets_at": 1790442000, "dropped_from": 40}`,
		`{"ts": 1790000007, "used_percentage": "abc", "resets_at": 1790442000}`,
		`{"ts": 1790000008, "used_percentage": null, "resets_at": 1790442000}`,
		`{"ts": 1790000009, "used_percentage": 34}`,
		`{"ts": 1790000010, "used_percentage": 35, "resets_at": 1790442000, "dropped_from": "x"}`,
		`[1]`,
	}
	writeFile(t, ctx.Args.rateLimitLogFor(acctlog.ToolCodex, "codex-a"), strings.Join(lines, "\n")+"\n")
	if err := toolSource(acctlog.ToolCodex, "codex-a").CollectReadings(ctx); err != nil {
		t.Fatal(err)
	}
	type reading struct {
		Ts, Used    float64
		Resets      int64
		DroppedFrom *float64
	}
	var got []reading
	for _, r := range mustQuery(t, ctx, "SELECT * FROM readings ORDER BY ts") {
		got = append(got, reading{r.Float("ts"), r.Float("used_percent"), r.Int("resets_at"), r.FloatP("dropped_from")})
	}
	want := []reading{
		{1790000001, 31, 1790442000, nil},
		{1790000002, 31, 1790442000, nil},
		{1790000003, 31.5, 1790442000, nil},
		{1790000004, 1, 1790442000, nil},
		{1790000005, 32, 1790442000, nil},
		{1790000006, 33, 1790442000, floatp(40)},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("读数 = %+v，期望 %+v", got, want)
	}
	if len(ctx.Warnings) != 1 || !strings.Contains(ctx.Warnings[0], "跳过 5 行") ||
		!strings.Contains(ctx.Warnings[0], "第 7, 8, 9, 10, 11 行") {
		t.Errorf("warnings = %q", ctx.Warnings)
	}
}

func TestLineErrorsNameFieldAndType(t *testing.T) {
	if _, err := decodeObject([]byte(`["usage", "assistant"]`)); err == nil || !isLineError(err) || err.Error() != "顶层应为对象，实际是数组" {
		t.Errorf("decodeObject err = %v", err)
	}
	if _, err := requireNum(obj{"used_percentage": "abc"}, "used_percentage"); err == nil ||
		!isLineError(err) || err.Error() != `字段 used_percentage 的值 "abc" 不是数字` {
		t.Errorf("requireNum err = %v", err)
	}
	if _, err := parseTs("bad"); err == nil || !isLineError(err) || err.Error() != `时间戳 "bad" 不是 ISO 8601 写法` {
		t.Errorf("parseTs err = %v", err)
	}
}
