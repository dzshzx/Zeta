package main

import (
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/helper/conv"
	"github.com/dzshzx/Zeta/helper/internal/sessions"
)

// peerLine 是会话记录里另一个会话发来的消息（会话互通）：Claude Code 记成 queued_command 附件，origin 里有发信会话和正文
// （2.1.x 实测的字段；较早的版本 origin 里没有 body，正文只在 prompt 的外壳里）。
func peerLine(name, body string, withBody bool) string {
	origin := `{"kind":"peer","from":"uds:/run/user/1000/cc-socks/1.sock","name":"` + name + `","fromMode":"prompting"`
	if withBody {
		origin += `,"body":"` + body + `"`
	}
	origin += "}"
	prompt := `<cross-session-message from=\"uds:/run/user/1000/cc-socks/1.sock\" from-name=\"` + name + `\" from-mode=\"prompting\">\n` + body + `\n</cross-session-message>`
	return `{"type":"attachment","attachment":{"type":"queued_command","commandMode":"prompt","isMeta":true,"origin":` + origin +
		`,"prompt":"` + prompt + `"},"uuid":"p-` + name + `"}`
}

// 另一个会话发来的消息：历史里是一条带 peer（发信会话）的用户消息，正文不带外壳；origin 没有 body 时从外壳里剥
func TestHistoryPeerMessages(t *testing.T) {
	e := testEnv(t)
	file := e.Root + "/-p/66666666-6666-4666-8666-666666666666.jsonl"
	writeLines(t, file, peerLine("home-repo-e8", "README 已改正", true), peerLine("old-1", "旧版本的正文", false), userLine("u1", "a"))
	res := mustHistory(t, e, conv.HistoryRequest{File: file})
	type msg struct{ peer, text string }
	var got []msg
	for _, ev := range res.Events {
		got = append(got, msg{ev.Peer, msgText(ev.Message)})
	}
	want := []msg{{"home-repo-e8", "README 已改正"}, {"old-1", "旧版本的正文"}, {"", "a"}}
	if len(got) != len(want) {
		t.Fatalf("got %q", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("第 %d 条 %q，要 %q", i, got[i], want[i])
		}
	}
}

// 子代理交回（origin.kind == "peer" 但带 handback 与 <agent-message> 外壳）不得识别为「来自对话」
func TestHistorySubagentHandbackNotPeer(t *testing.T) {
	e := testEnv(t)
	file := e.Root + "/-p/66666666-6666-4666-8666-666666666667.jsonl"
	handback := `{"type":"attachment","attachment":{"type":"queued_command","commandMode":"prompt","isMeta":true,"origin":{"kind":"peer","from":"agent-12","name":"worker-1","handback":true},"prompt":"<agent-message from=\"agent-12\">子代理交回内容</agent-message>"},"uuid":"hb-1"}`
	writeLines(t, file, handback, peerLine("home-repo-e8", "跨会话消息", true))
	res := mustHistory(t, e, conv.HistoryRequest{File: file})
	for _, ev := range res.Events {
		if ev.Peer == "worker-1" {
			t.Fatalf("子代理交回不应识别为跨会话 Peer 条目：%+v", ev)
		}
	}
	foundPeer := false
	for _, ev := range res.Events {
		if ev.Peer == "home-repo-e8" && msgText(ev.Message) == "跨会话消息" {
			foundPeer = true
		}
	}
	if !foundPeer {
		t.Fatalf("真实跨会话消息应正常识别为 Peer 条目")
	}
}

// 搜索按正文搜，正文前加「来自对话 名字：」（片段围着命中处截，开头可能截掉），没有外壳；导出写成「来自对话」一节
func TestPeerMessageSearchAndExport(t *testing.T) {
	e := testEnv(t)
	id := "77777777-7777-4777-8777-777777777777"
	file := e.Root + "/-p/" + id + ".jsonl"
	writeLines(t, file, userLine("u1", "开头"), peerLine("home-repo-e8", "场馆图 needle 已补进仓", true))
	matches, _, err := searched(t, e, "needle")
	if err != nil {
		t.Fatal(err)
	}
	var snippet string
	for _, m := range matches {
		if m["id"] == id {
			snippet = asString(m["snippet"])
		}
	}
	if !strings.Contains(snippet, "对话 home-repo-e8：") || !strings.Contains(snippet, "needle") || strings.Contains(snippet, "cross-session") {
		t.Errorf("片段 %q", snippet)
	}
	markdown, _, err := sessions.ExportSession(file, "")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(markdown, "## 来自对话 home-repo-e8\n\n场馆图 needle 已补进仓") || strings.Contains(markdown, "cross-session") {
		t.Errorf("导出：%s", markdown)
	}
}
