package attach

import "testing"

func TestFitWithin(t *testing.T) {
	for _, c := range []struct{ w, h, edge, ww, wh int }{
		{800, 600, 1568, 800, 600},
		{4000, 3000, 1568, 1568, 1176},
		{1, 5000, 1568, 1, 1568},
	} {
		if w, h := FitWithin(c.w, c.h, c.edge); w != c.ww || h != c.wh {
			t.Errorf("FitWithin(%d,%d) = %d,%d; want %d,%d", c.w, c.h, w, h, c.ww, c.wh)
		}
	}
}

func TestLabelsAndSizes(t *testing.T) {
	for n, want := range map[int64]string{999: "999 B", 1500: "1.5 KB", 12_345_678: "12.3 MB", 200_000_000: "200 MB", 999_600: "1 MB"} {
		if got := FormatBytes(n); got != want {
			t.Errorf("FormatBytes(%d) = %q, want %q", n, got, want)
		}
	}
	if Label("a.zip", 9_999_999) != "a.zip" || Label("a.zip", 25_000_000) != "a.zip · 25 MB" || Label("a.zip", -1) != "a.zip" {
		t.Error("Label")
	}
	for entry, want := range map[string]string{"/home/box/报告.pdf": "报告.pdf", "@/srv/logs/": "logs", "@/": "/", "/": "/", "@src": "src"} {
		if got := EntryName(entry); got != want {
			t.Errorf("EntryName(%q) = %q, want %q", entry, got, want)
		}
	}
	if !TooLarge(MaxBytes+1) || TooLarge(-1) {
		t.Error("TooLarge")
	}
	if got := TooLargeReason("录像.mp4", 300_000_000); got != "「录像.mp4」大小为 300 MB，超过 200 MB 上限，未上传" {
		t.Errorf("TooLargeReason = %q", got)
	}
	if !IsImage("A.JPG") || !IsImage("b.heif") || IsImage("a.svg") || IsImage("png") {
		t.Error("IsImage")
	}
}
