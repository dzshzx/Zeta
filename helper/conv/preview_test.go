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
		got := turnPreviewOf(items, outcomeDone, "", "")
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
		if got := turnPreviewOf(items, outcomeDone, "", ""); got != "这是结论" {
			t.Fatalf("got %q", got)
		}
	})

	t.Run("normalizes raw markdown image and conversation autolink before async stat finishes", func(t *testing.T) {
		items := []*transcript.Item{
			{Kind: transcript.KindUser, Text: "查一下"},
			{
				Kind: transcript.KindAnswer,
				Text: "![截图](/tmp/out.png)\n详情见 <conversation://12345678-abcd-ef01-2345-6789abcdef01>",
			},
		}
		if got := turnPreviewOf(items, outcomeDone, "/tmp", "/home/u"); got != "详情见 12345678" {
			t.Fatalf("got %q, want %q", got, "详情见 12345678")
		}
	})

	t.Run("strips raw markdown image even when rendered text arrived before async answer images", func(t *testing.T) {
		items := []*transcript.Item{
			{Kind: transcript.KindUser, Text: "查一下"},
			{
				Kind:         transcript.KindAnswer,
				Text:         "![截图](/tmp/out.png)\n详情见 <conversation://12345678-abcd-ef01-2345-6789abcdef01>",
				RenderedText: "![截图](/tmp/out.png)\n详情见 [12345678](conversation://12345678-abcd-ef01-2345-6789abcdef01)",
			},
		}
		if got := turnPreviewOf(items, outcomeDone, "/tmp", "/home/u"); got != "详情见 12345678" {
			t.Fatalf("got %q, want %q", got, "详情见 12345678")
		}
	})

	t.Run("image-only final answer does not fall back to earlier transition text", func(t *testing.T) {
		items := []*transcript.Item{
			{Kind: transcript.KindUser, Text: "截个图"},
			{Kind: transcript.KindAnswer, Text: "我先执行截图"},
			{Kind: transcript.KindWork},
			{
				Kind:         transcript.KindAnswer,
				Text:         "![结果](/tmp/out.png)",
				AnswerImages: &sessionproto.MarkdownImages{Text: ""},
			},
		}
		if got := turnPreviewOf(items, outcomeDone, "/tmp", "/home/u"); got != "" {
			t.Fatalf("should not leak earlier answer, got %q", got)
		}
	})

	t.Run("never leaks previous turn answer when current turn has none", func(t *testing.T) {
		items := []*transcript.Item{
			{Kind: transcript.KindUser, Text: "第一轮"},
			{Kind: transcript.KindAnswer, Text: "上一轮的回答"},
			{Kind: transcript.KindUser, Text: "第二轮"},
			{Kind: transcript.KindWork},
		}
		if got := turnPreviewOf(items, outcomeDone, "", ""); got != "" {
			t.Fatalf("leaked previous turn answer: %q", got)
		}
	})

	t.Run("failed turn uses trailing error notice", func(t *testing.T) {
		items := []*transcript.Item{
			{Kind: transcript.KindUser, Text: "跑一下"},
			{Kind: transcript.KindAnswer, Text: "准备执行"},
			{Kind: transcript.KindNotice, Error: true, Text: "权限不足：无法写入目标目录"},
		}
		if got := turnPreviewOf(items, outcomeFailed, "", ""); got != "权限不足：无法写入目标目录" {
			t.Fatalf("got %q", got)
		}
	})

	t.Run("stopped and interrupted return empty preview", func(t *testing.T) {
		items := []*transcript.Item{
			{Kind: transcript.KindUser, Text: "问"},
			{Kind: transcript.KindAnswer, Text: "半截回答"},
		}
		if got := turnPreviewOf(items, outcomeStopped, "", ""); got != "" {
			t.Fatalf("stopped got %q", got)
		}
		if got := turnPreviewOf(items, outcomeInterrupted, "", ""); got != "" {
			t.Fatalf("interrupted got %q", got)
		}
	})
}
