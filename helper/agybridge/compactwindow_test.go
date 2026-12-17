package agybridge

import "testing"

// agy 的自动压缩窗口。Gemini 窗口的各行照 agy 1.6.0 官方客户端的实测换算（它不认的写法发出去时不带 maxTokenLimit，即用默认）；
// 超过模型窗口的也不认，不是封顶。模型窗口比默认小时不放大。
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
		{gemini, "0.5m", 500000},
		{gemini, "60.5K", 60500},
		{gemini, "1%", 10485},
		{gemini, "99.9999%", 1048574},
		{gemini, "100", 100},
		{gemini, "100%", gemini},
		{gemini, "1048576", gemini},
		{gemini, "1048577", 512000},
		{gemini, "2M", 512000},
		{gemini, "150%", 512000},
		{gemini, "+60K", 512000},
		{gemini, "1e5", 512000},
		{gemini, "0x10", 512000},
		{gemini, "1_000K", 512000},
		{gemini, "60.7", 512000},
		{gemini, ".5M", 512000},
		{gemini, "5.M", 512000},
		{gemini, "0.00001K", 512000},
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
