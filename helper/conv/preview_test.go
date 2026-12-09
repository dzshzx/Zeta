package conv

import (
	"testing"

	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/helper/transcript"
)

func TestTurnPreviewOf(t *testing.T) {
	t.Run("picks last answer in current turn and prefers rendered text", func(t *testing.T) {
		items := []*transcript.Item{
			{Kind: transcript.KindUser, Text: "第一轮"},
			{Kind: transcript.KindAnswer, Text: "旧回答"},
			{Kind: transcript.KindUser, Text: "第二轮"},
			{Kind: transcript.KindAnswer, Text: "我先看看"},
			{Kind: transcript.KindAnswer, Text: "原始 `conversation://abc`", RenderedText: "### 已完成\n修改了 [notify.go](file:///x) 的通知正文"},
		}
		got := turnPreviewOf(items, outcomeDone)
		want := "已完成 修改了 notify.go 的通知正文"
		if got != want {
			t.Fatalf("got %q, want %q", got, want)
		}
	})

	t.Run("prefers answer images cleaned text over raw markdown image", func(t *testing.T) {
		items := []*transcript.Item{
			{Kind: transcript.KindUser, Text: "看图"},
			{
				Kind:         transcript.KindAnswer,
				Text:         "![图](file:///tmp/a.png)\n这是结论",
				AnswerImages: &sessionproto.MarkdownImages{Text: "这是结论"},
			},
		}
		if got := turnPreviewOf(items, outcomeDone); got != "这是结论" {
			t.Fatalf("got %q", got)
		}
	})

	t.Run("never leaks previous turn answer when current turn has none", func(t *testing.T) {
		items := []*transcript.Item{
			{Kind: transcript.KindUser, Text: "第一轮"},
			{Kind: transcript.KindAnswer, Text: "上一轮的回答"},
			{Kind: transcript.KindUser, Text: "第二轮"},
			{Kind: transcript.KindWork},
		}
		if got := turnPreviewOf(items, outcomeDone); got != "" {
			t.Fatalf("leaked previous turn answer: %q", got)
		}
	})

	t.Run("failed turn uses trailing error notice", func(t *testing.T) {
		items := []*transcript.Item{
			{Kind: transcript.KindUser, Text: "跑一下"},
			{Kind: transcript.KindAnswer, Text: "准备执行"},
			{Kind: transcript.KindNotice, Error: true, Text: "权限不足：无法写入目标目录"},
		}
		if got := turnPreviewOf(items, outcomeFailed); got != "权限不足：无法写入目标目录" {
			t.Fatalf("got %q", got)
		}
	})

	t.Run("stopped and interrupted return empty preview", func(t *testing.T) {
		items := []*transcript.Item{
			{Kind: transcript.KindUser, Text: "问"},
			{Kind: transcript.KindAnswer, Text: "半截回答"},
		}
		if got := turnPreviewOf(items, outcomeStopped); got != "" {
			t.Fatalf("stopped got %q", got)
		}
		if got := turnPreviewOf(items, outcomeInterrupted); got != "" {
			t.Fatalf("interrupted got %q", got)
		}
	})
}
