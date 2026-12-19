package hub

import (
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/hub/chat"
	"github.com/dzshzx/Zeta/hub/chat/items"
)

func makeTestSnapshot(session, text string) chat.Snapshot {
	return chat.Snapshot{
		State: chat.State{Session: session, Title: "会话 " + session},
		Items: []items.Item{
			{Kind: items.User, ID: "u1", Text: text},
			{Kind: items.Answer, ID: "a1", Text: "答：" + text},
		},
		Cursor: chat.SyncCursor{
			Epoch:  "epoch-" + session,
			Count:  2,
			Digest: "digest-" + session,
		},
	}
}

func TestConvSnapshotCacheLRUEvictionAndOversizedSkip(t *testing.T) {
	sA := makeTestSnapshot("sA", strings.Repeat("a", 400))
	sB := makeTestSnapshot("sB", strings.Repeat("b", 400))
	sC := makeTestSnapshot("sC", strings.Repeat("c", 400))
	sizeOne := estimateSnapshotBytes(sA)

	// 预算只够放 2 份
	cache := newConvSnapshotCache(sizeOne*2 + 64)
	if !cache.Put("h1", "sA", sA) || !cache.Put("h1", "sB", sB) {
		t.Fatal("容量足够时 Put 不应失败")
	}
	if cache.Len() != 2 || cache.UsedBytes() > cache.BudgetBytes() {
		t.Fatalf("缓存计数或占用异常：len=%d used=%d budget=%d", cache.Len(), cache.UsedBytes(), cache.BudgetBytes())
	}

	// Get("h1", "sA") 将 sA 提到 MRU 头部，此时 sB 为 LRU 尾部
	if got, ok := cache.Get("h1", "sA"); !ok || got.Cursor.Epoch != "epoch-sA" {
		t.Fatalf("命中失败：ok=%v got=%+v", ok, got)
	}

	// 插入 sC 超出预算，应淘汰 LRU 的 sB 并保留 sA、sC
	if !cache.Put("h1", "sC", sC) {
		t.Fatal("正常大小的 sC 写入失败")
	}
	if _, ok := cache.Get("h1", "sB"); ok {
		t.Fatal("LRU 尾部 sB 应已被淘汰")
	}
	if _, ok := cache.Get("h1", "sA"); !ok {
		t.Fatal("被访问过的 MRU 项 sA 不应被淘汰")
	}
	if _, ok := cache.Get("h1", "sC"); !ok {
		t.Fatal("新插入的 sC 应在缓存中")
	}

	// 单份超出整池预算时跳过，不得清空现有缓存
	oversized := makeTestSnapshot("sHuge", strings.Repeat("x", cache.BudgetBytes()+1024))
	if cache.Put("h1", "sHuge", oversized) {
		t.Fatal("超出总预算的快照不应被放入")
	}
	if cache.Len() != 2 {
		t.Fatalf("超大条目跳过不得驱逐已有缓存，实际 len=%d", cache.Len())
	}

	// 同一 session 更新如果变成超大，应移除旧版但不破坏其他条目
	oversizedA := makeTestSnapshot("sA", strings.Repeat("y", cache.BudgetBytes()+1024))
	if cache.Put("h1", "sA", oversizedA) {
		t.Fatal("变超大的旧键不应写入")
	}
	if _, ok := cache.Get("h1", "sA"); ok {
		t.Fatal("旧键更新为超大后应删除失效旧版本")
	}
	if _, ok := cache.Get("h1", "sC"); !ok {
		t.Fatal("无关项 sC 应保持存活")
	}

	// Delete 与 DeleteBackend 清理确定有效
	cache2 := newConvSnapshotCache(sizeOne * 10)
	cache2.Put("h1", "sC", sC)
	cache2.Put("h2", "sX", sA)
	cache2.Put("h2", "sY", sB)
	cache2.Delete("h2", "sX")
	if _, ok := cache2.Get("h2", "sX"); ok {
		t.Fatal("Delete 后不应继续命中")
	}
	cache2.DeleteBackend("h2")
	if _, ok := cache2.Get("h2", "sY"); ok {
		t.Fatal("DeleteBackend 后该主机条目应全部失效")
	}
	if _, ok := cache2.Get("h1", "sC"); !ok {
		t.Fatal("DeleteBackend 不应误删其它主机条目")
	}
}

func TestEstimateItemBytesIncludesFileActivityAndCompaction(t *testing.T) {
	baseNotice := items.Item{Kind: items.Notice, ID: "n1", Text: "上下文已压缩"}
	pre := int64(50000)
	compNotice := baseNotice
	compNotice.Compaction = &items.Compaction{Trigger: "auto", PreTokens: &pre, CoveredTurns: 3, HasSummary: true}
	if estimateItemBytes(compNotice) <= estimateItemBytes(baseNotice) {
		t.Fatalf("estimateItemBytes should include Compaction metadata")
	}

	baseWork := items.Item{Kind: items.Work, ID: "w1", Steps: []items.Step{{Kind: items.Tool, ID: "s1", Name: "Read"}}}
	faWork := items.Item{Kind: items.Work, ID: "w1", Steps: []items.Step{{
		Kind: items.Tool, ID: "s1", Name: "Read",
		FileActivity: &items.FileActivity{Kind: items.FileActivityRead, StartLine: 1, EndLine: 100, TotalLines: 200},
	}}}
	if estimateItemBytes(faWork) <= estimateItemBytes(baseWork) {
		t.Fatalf("estimateItemBytes should include FileActivity metadata")
	}
	faPreviewWork := faWork
	faPreviewWork.Steps = []items.Step{{
		Kind:         items.Tool,
		ID:           "s1",
		Name:         "Read",
		FileActivity: faWork.Steps[0].FileActivity,
		FileActivityPreview: &items.FileActivityView{
			Kind:      items.FileActivityRead,
			ReadLines: []items.FileActivityReadLine{{Num: 1, Text: strings.Repeat("x", 100)}},
		},
	}}
	if estimateItemBytes(faPreviewWork) <= estimateItemBytes(faWork) {
		t.Fatalf("estimateItemBytes should include FileActivityPreview bytes")
	}
}
