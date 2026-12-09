package chat

import (
	"context"
	"testing"

	"github.com/dzshzx/Zeta/hub/chat/items"
)

func TestTurnFinishClearsBusyAfterTurnEnding(t *testing.T) {
	_, client, conv, _ := opened(t)
	var stages []string
	var gotAnswer string
	var closedKey, closedSession string

	client.SetEvents(Events{
		OnTurnFinish: func(c *Conversation, turn Turn, answer string, clearBusy func()) {
			if !c.Busy() {
				t.Error("Busy() must still be true when OnTurnFinish begins (turnEnding)")
			}
			stages = append(stages, "ending:"+turn.Outcome)
			gotAnswer = answer
			clearBusy()
			if c.Busy() {
				t.Error("Busy() must be false after clearBusy() (turnFinished)")
			}
			stages = append(stages, "finished:"+turn.Outcome)
		},
		OnClose: func(_ *Conversation, key, session string) {
			closedKey, closedSession = key, session
		},
	})

	client.Handle(line(`{"type":"conv.state","conv":"w1","key":"c1","busy":true}`))
	client.Handle(line(`{"type":"conv.turn","conv":"w1","phase":"started"}`))
	client.Handle(line(`{"type":"conv.state","conv":"w1","busy":false}`))
	if !conv.Busy() {
		t.Fatal("Busy() should remain true between conv.state(busy:false) and conv.turn(finished)")
	}
	client.Handle(line(`{"type":"conv.items","conv":"w1","full":true,"items":[{"kind":"answer","id":"a1","text":"最终答案"}]}`))
	client.Handle(line(`{"type":"conv.turn","conv":"w1","phase":"finished","outcome":"done","text":"已完成"}`))

	if conv.Busy() {
		t.Fatal("Busy() should be false after turn finished")
	}
	if len(stages) != 2 || stages[0] != "ending:done" || stages[1] != "finished:done" {
		t.Fatalf("stages = %v", stages)
	}
	if gotAnswer != "最终答案" {
		t.Fatalf("gotAnswer = %q", gotAnswer)
	}

	if err := conv.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
	if closedKey != "c1" || closedSession != "s1" {
		t.Fatalf("OnClose got key=%q session=%q", closedKey, closedSession)
	}
}

func TestLastAnswerDoesNotCrossTurnBoundary(t *testing.T) {
	list := []items.Item{
		{Kind: items.User, Text: "上一轮问题"},
		{Kind: items.Answer, Text: "上一轮旧回答"},
		{Kind: items.User, Text: "本轮问题"},
		{Kind: items.Work},
	}
	if got := lastAnswerText(list); got != "" {
		t.Fatalf("leaked previous turn answer: %q", got)
	}
	list = append(list, items.Item{Kind: items.Answer, Text: "本轮回答"})
	if got := lastAnswerText(list); got != "本轮回答" {
		t.Fatalf("got %q, want 本轮回答", got)
	}
	// 纯图片最终回答（DisplayText 为空）不越过它回溯到本轮早先的过渡文字
	list = append(list, items.Item{
		Kind:         items.Answer,
		Text:         "![图](/tmp/out.png)",
		AnswerImages: &items.AnswerImages{Text: ""},
	})
	if got := lastAnswerText(list); got != "" {
		t.Fatalf("image-only final answer leaked earlier text: %q", got)
	}
}

func TestFallbackTurnPreviewStripsImageAltBeforeAsyncStat(t *testing.T) {
	_, client, conv, _ := opened(t)
	var gotPreview string
	client.SetEvents(Events{
		OnTurnFinish: func(_ *Conversation, turn Turn, _ string, clearBusy func()) {
			gotPreview = turn.Preview
			clearBusy()
		},
	})
	client.Handle(line(`{"type":"conv.state","conv":"w1","key":"c1","cwd":"/tmp","busy":true}`))
	client.Handle(line(`{"type":"conv.turn","conv":"w1","phase":"started"}`))
	// 模拟核心异步 stat 未落盘（无 answer_images）且纯图收尾（preview 为空）
	client.Handle(line(`{"type":"conv.items","conv":"w1","full":true,"items":[{"kind":"user","id":"u1","text":"看图"},{"kind":"answer","id":"a1","text":"![截图](/tmp/out.png)"}]}`))
	client.Handle(line(`{"type":"conv.turn","conv":"w1","phase":"finished","outcome":"done","text":"已完成"}`))
	if gotPreview != "" {
		t.Fatalf("image-only fallback preview should be empty, got %q", gotPreview)
	}
	_ = conv.Close(context.Background())
}
