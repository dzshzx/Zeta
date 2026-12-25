package hub

import (
	"context"
	"encoding/json"
	"sync"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/hub/hubtest"
)

func TestBulkCallerAndThinkingTranslateCallers(t *testing.T) {
	f := newChatFixture(t)
	var mu sync.Mutex
	var translateCalls int
	var testCalls int
	var checkErr string
	verifyBulkAndDeadline := func(l *hubtest.ChatLink, c hubtest.Call) {
		isBulk := false
		for _, b := range f.devices.Bulks() {
			if b == l {
				isBulk = true
				break
			}
		}
		mu.Lock()
		defer mu.Unlock()
		if !isBulk && checkErr == "" {
			checkErr = "调用未走 serve[bulk]"
			return
		}
		dl, ok := c.Ctx.Deadline()
		if (!ok || time.Until(dl) <= 0 || time.Until(dl) > thinkingTranslateTimeout+time.Second) && checkErr == "" {
			checkErr = "调用未绑定 30s 超时上下文"
		}
	}
	f.devices.Handle("system.translate_thinking", func(l *hubtest.ChatLink, c hubtest.Call) (json.RawMessage, error) {
		verifyBulkAndDeadline(l, c)
		mu.Lock()
		translateCalls++
		mu.Unlock()
		return json.RawMessage(`{"status":"translated","translation":"译文:` + c.Str("text") + `"}`), nil
	})
	f.devices.Handle("system.test_thinking_translate", func(l *hubtest.ChatLink, c hubtest.Call) (json.RawMessage, error) {
		verifyBulkAndDeadline(l, c)
		mu.Lock()
		testCalls++
		mu.Unlock()
		return json.RawMessage(`{"ok":true}`), nil
	})

	// 未知/空设备直接返回不可用，且不创建 bulk 连接或 h.bulks 脏键
	for _, bad := range []string{"", "gone"} {
		if _, err := f.hub.BulkCaller(bad); err == nil {
			t.Fatalf("BulkCaller(%q) 应报错", bad)
		}
		if _, err := f.hub.ThinkingTranslateCaller(bad); err == nil {
			t.Fatalf("ThinkingTranslateCaller(%q) 应报错", bad)
		}
		if _, err := f.hub.ThinkingTranslateTestCaller(bad); err == nil {
			t.Fatalf("ThinkingTranslateTestCaller(%q) 应报错", bad)
		}
		if _, dirty := f.hub.bulks[bad]; dirty {
			t.Fatalf("不可用设备 %q 不得在 h.bulks 残留脏键", bad)
		}
	}
	if n := len(f.devices.Bulks()); n != 0 {
		t.Fatalf("不可用设备不得触发 OpenBulk，实际 %d", n)
	}

	// 正常可用设备：经 serve[bulk] 并发安全调用
	translate, err := f.hub.ThinkingTranslateCaller(f.id)
	if err != nil {
		t.Fatalf("ThinkingTranslateCaller(%q): %v", f.id, err)
	}
	probe, err := f.hub.ThinkingTranslateTestCaller(f.id)
	if err != nil {
		t.Fatalf("ThinkingTranslateTestCaller(%q): %v", f.id, err)
	}

	var wg sync.WaitGroup
	errs := make(chan error, 4)
	for range 2 {
		wg.Go(func() {
			res, callErr := translate(context.Background(), coreapi.ThinkingTranslateRequest{Text: "hello", Lang: "zh-Hans", Manual: true})
			if callErr != nil {
				errs <- callErr
				return
			}
			if res.Status != "translated" || res.Translation != "译文:hello" {
				errs <- context.Canceled
			}
		})
		wg.Go(func() {
			url := "https://api.example.com/v1"
			emptyKey := ""
			res, callErr := probe(context.Background(), coreapi.ThinkingTranslateTestRequest{BaseURL: &url, APIKey: &emptyKey})
			if callErr != nil {
				errs <- callErr
				return
			}
			if !res.OK {
				errs <- context.Canceled
			}
		})
	}
	wg.Wait()
	close(errs)
	for callErr := range errs {
		t.Fatalf("并发调用失败：%v", callErr)
	}
	if checkErr != "" {
		t.Fatal(checkErr)
	}
	if n := len(f.devices.Bulks()); n != 1 {
		t.Fatalf("应仅走 1 条 serve[bulk] 连接，实际 %d", n)
	}
	if translateCalls != 2 || testCalls != 2 {
		t.Fatalf("RPC 次数 translate=%d test=%d, want 2/2", translateCalls, testCalls)
	}

	// 取消调用方 context 时应透传给底层 RPC 并立即中止等待
	cancelledCtx, cancel := context.WithCancel(context.Background())
	cancel()
	f.devices.Handle("system.translate_thinking", func(_ *hubtest.ChatLink, c hubtest.Call) (json.RawMessage, error) {
		select {
		case <-c.Ctx.Done():
			return nil, c.Ctx.Err()
		case <-time.After(50 * time.Millisecond):
			return json.RawMessage(`{"status":"skipped"}`), nil
		}
	})
	if _, err := translate(cancelledCtx, coreapi.ThinkingTranslateRequest{Text: "canceled"}); err == nil {
		t.Fatal("已取消的 ctx 应返回错误")
	}

	// 设备离线后 BulkCaller / ThinkingTranslateCaller 拒绝建链且清理 h.bulks
	if err := f.hub.SetConnected(f.id, false); err != nil {
		t.Fatal(err)
	}
	if _, err := f.hub.BulkCaller(f.id); err == nil {
		t.Fatal("离线设备 BulkCaller 应返回不可用错误")
	}
	if _, dirty := f.hub.bulks[f.id]; dirty {
		t.Fatal("离线设备不得在 h.bulks 残留脏键")
	}
}
