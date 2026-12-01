package agybridge

import "testing"

// agy 的自动压缩窗口：环境变量的三种写法、超过模型窗口时封顶、没给或写错时（混合后缀、Inf、NaN、溢出）按默认、模型窗口比默认小时不放大。
func TestCompactWindow(t *testing.T) {
	const gemini = 1048576
	for _, c := range []struct {
		size     int64
		override string
		want     int64
	}{
		{gemini, "", 512000},
		{gemini, "400K", 400000},
		{gemini, " 400k ", 400000},
		{gemini, "700000", 700000},
		{gemini, "0.5M", 500000},
		{gemini, "80%", 838860},
		{gemini, "2M", gemini},
		{gemini, "150%", gemini},
		{gemini, "abc", 512000},
		{gemini, "-5K", 512000},
		{gemini, "0", 512000},
		{gemini, "5KM", 512000},
		{gemini, "80%M", 512000},
		{gemini, "400KK", 512000},
		{gemini, "Inf", 512000},
		{gemini, "+Inf%", 512000},
		{gemini, "NaN", 512000},
		{gemini, "nanK", 512000},
		{gemini, "1e400", 512000},
		{gemini, "400 K", 512000},
		{gemini, "K", 512000},
		{200000, "", 200000},
		{200000, "400K", 200000},
		{200000, "50%", 100000},
		{100, "50%", 50},
		{100, "50%%", 100},
		{0, "400K", 0},
	} {
		if got := compactWindow(c.size, c.override); got != c.want {
			t.Errorf("compactWindow(%d, %q) = %d，应为 %d", c.size, c.override, got, c.want)
		}
	}
}
