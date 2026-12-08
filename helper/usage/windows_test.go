package usage

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

// 上下文窗口按引擎分开记：Claude 的沿用裸模型名（旧缓存里就是这样记的，照样读得到），别的引擎加「引擎名:」前缀，
// 同名模型不串到另一个引擎。
func TestWindowsAreKeptPerHarness(t *testing.T) {
	path := filepath.Join(t.TempDir(), "context-windows.json")
	// 分引擎以前写下的缓存：只有裸模型名
	if err := os.WriteFile(path, []byte(`{"claude-opus-5-5":1000000}`), 0o600); err != nil {
		t.Fatal(err)
	}
	w, err := LoadWindows(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, harness := range []string{"", "claude"} {
		if v, ok := w.WindowFor(harness, "claude-opus-5-5"); !ok || v != 1_000_000 {
			t.Errorf("引擎 %q 读旧缓存：%d %v", harness, v, ok)
		}
	}
	if _, ok := w.WindowFor("agy", "claude-opus-5-5"); ok {
		t.Error("Claude 记下的窗口串到了 agy")
	}

	// agy 里同名的模型另记一份，不改 Claude 的；Claude 记新模型仍用裸模型名
	if err := w.LearnFor("agy", "claude-opus-5-5", 200_000); err != nil {
		t.Fatal(err)
	}
	if err := w.LearnFor("claude", "claude-sonnet-5-5", 400_000); err != nil {
		t.Fatal(err)
	}
	if v, _ := w.WindowFor("agy", "claude-opus-5-5"); v != 200_000 {
		t.Errorf("agy = %d", v)
	}
	if v, _ := w.WindowFor("", "claude-opus-5-5"); v != 1_000_000 {
		t.Errorf("Claude 的被改成了 %d", v)
	}
	if _, ok := w.WindowFor("agy", "claude-sonnet-5-5"); ok {
		t.Error("Claude 新记的窗口串到了 agy")
	}

	// 文件里的写法：Claude 是裸模型名，agy 带前缀
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var onDisk map[string]int64
	if err := json.Unmarshal(data, &onDisk); err != nil {
		t.Fatal(err)
	}
	want := map[string]int64{"claude-opus-5-5": 1_000_000, "claude-sonnet-5-5": 400_000, "agy:claude-opus-5-5": 200_000}
	if !reflect.DeepEqual(onDisk, want) {
		t.Errorf("文件里是 %v，应为 %v", onDisk, want)
	}

	// 带思考强度后缀的变体模型 ID 回落命中基础模型已学到的窗口
	if err := w.LearnFor("agy", "gemini-4-neon", 512_000); err != nil {
		t.Fatal(err)
	}
	if v, ok := w.WindowFor("agy", "gemini-4-neon-xhigh"); !ok || v != 512_000 {
		t.Errorf("变体模型未回落到基础模型窗口：(%d, %v), want (512000, true)", v, ok)
	}
}
