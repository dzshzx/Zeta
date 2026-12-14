package widget

import (
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/windows/internal/ui/uitest/tester"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestStep(t *testing.T) {
	base := time.Unix(1_000, 0) // 整秒：一圈的起点
	for _, c := range []struct {
		in    time.Duration
		phase float32
		next  time.Duration
	}{
		{0, 0, 50 * time.Millisecond},
		{49 * time.Millisecond, 0, time.Millisecond},
		{50 * time.Millisecond, 0.05, 50 * time.Millisecond},
		{999 * time.Millisecond, 0.95, time.Millisecond},
		{time.Second, 0, 50 * time.Millisecond},
	} {
		phase, next := Step(base.Add(c.in), time.Second, 20)
		if phase != c.phase || next != c.next {
			t.Errorf("一圈 1 秒 20 步，过了 %v：相位 %v、下一步 %v，要 %v、%v", c.in, phase, next, c.phase, c.next)
		}
	}
}

func TestStepAlignsToSharedTick(t *testing.T) {
	samples := []time.Time{
		time.Unix(1796260755, 0),
		time.Unix(1796260755, int64(37*time.Millisecond)),
		time.Unix(1796260755, int64(250*time.Millisecond)),
		time.Unix(1796260756, int64(999*time.Millisecond)),
	}
	for _, now := range samples {
		_, n10 := Step(now, 10*StepTick, 10)
		_, n12 := Step(now, 12*StepTick, 12)
		_, n16 := Step(now, 16*StepTick, 16)
		if n10 != n12 || n10 != n16 {
			t.Fatalf("now=%v 步进未对齐: 10步=%v 12步=%v 16步=%v", now, n10, n12, n16)
		}
		if n10 <= 0 || n10 > StepTick {
			t.Fatalf("now=%v 返回非法间隔: %v", now, n10)
		}
	}
}

func TestSpinnerRepaintsAtStepTickAndPauses(t *testing.T) {
	SetAnimationsPaused(false)
	SetAnimationsSlow(false)
	t.Cleanup(func() {
		SetAnimationsPaused(false)
		SetAnimationsSlow(false)
	})

	builds := 0
	tt := tester.New(t, func() {
		builds++
		Spinner().Style(s.Width(14), s.Height(14)).Label("加载中")
	}, 80, 80)
	tt.Frame()
	baseBuilds := builds
	tt.Advance(time.Second)
	if builds != baseBuilds {
		t.Fatalf("Spinner 转圈期间重建了 %d 次视图树，期望 0 次", builds-baseBuilds)
	}
	if n, ok := tt.AccessByRole(ui.RoleProgress, "加载中"); !ok || n.Now >= n.Min {
		t.Fatalf("未保留不定进度 RoleProgress 无障碍契约: ok=%v min=%v max=%v now=%v", ok, n.Min, n.Max, n.Now)
	}

	if tt.Timers() == 0 {
		t.Fatal("可见的转圈指示器没有预约下一次绘制")
	}
	shown := tt.Image().Pix
	SetAnimationsPaused(true)
	SetAnimationsSlow(true)
	tt.Advance(StepTick)
	if !bytes.Equal(shown, tt.Image().Pix) {
		t.Fatal("暂停后旧计时器到期、焦点变化时指示器仍在转")
	}
	if tt.FrameRequested() || tt.Timers() != 0 {
		t.Fatal("动画暂停后仍挂着待画帧")
	}
	SetAnimationsPaused(false)
	tt.Frame()
	if tt.Timers() == 0 {
		t.Fatal("恢复可见后指示器没有重新预约绘制")
	}
	resumed := tt.Image().Pix
	tt.Advance(SlowStepTick)
	if bytes.Equal(resumed, tt.Image().Pix) {
		t.Fatal("恢复可见后指示器仍停在同一格")
	}
}

// 桌面版的界面代码里不用 Loop、AnimationFrame 和 mygo 自带的 ui.Spinner 做一直转的动画：前两者按显示器刷新率出帧，
// 后者按 75ms 周期与其余动画错位叠加帧率。一直转的提示统一用 widget.Step / widget.Spinner 对齐到 StepTick。
func TestNoRefreshRateLoops(t *testing.T) {
	banned := regexp.MustCompile(`\.(Loop|AnimationFrame|AnimationFrameRate)\(|\bui\.Spinner\(`)
	root, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	seen := 0
	err = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		seen++
		src, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		for i, line := range strings.Split(string(src), "\n") {
			if banned.MatchString(line) {
				t.Errorf("%s:%d 用了未对齐节拍或按刷新率出帧的动画：%s", path, i+1, strings.TrimSpace(line))
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if seen < 50 {
		t.Fatalf("只扫到 %d 个文件，没找到界面代码", seen)
	}
}
