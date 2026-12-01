package agybridge

import "testing"

// agy 的自动压缩窗口：环境变量的三种写法、超过模型窗口时封顶、没给或写错时按默认、模型窗口比默认小时不放大。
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
		{200000, "", 200000},
		{200000, "400K", 200000},
		{200000, "50%", 100000},
		{0, "400K", 0},
	} {
		if got := compactWindow(c.size, c.override); got != c.want {
			t.Errorf("compactWindow(%d, %q) = %d，应为 %d", c.size, c.override, got, c.want)
		}
	}
}
