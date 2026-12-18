package main

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/helper/agystore"
	"github.com/dzshzx/Zeta/helper/internal/sessions"
)

// 从通知或会话链接打开时，列表可能还未加载。只给会话号，按各工具的原生格式读回回答。
func TestAttachmentLinksFromSessionID(t *testing.T) {
	const sid = "01a24bc1-541c-7c71-8f02-a4b7b8b1edad"
	for _, tool := range []string{"claude", "agy", "codex", "codex-response"} {
		t.Run(tool, func(t *testing.T) {
			e := testEnv(t)
			cwd := filepath.Join(e.Home, "work")
			writeLines(t, filepath.Join(cwd, "out", "图.png"), "preview")
			const answer = "    ![示例](example.png)\n\n[包](out/app.zip) [源码](/repo/main.go:42:3) [说明](file:///repo/README.md#L5)\n\n![预览](out/%E5%9B%BE.png)"
			rollout := filepath.Join(e.Home, ".codex", "sessions", "2026", "12", "06", "rollout-2026-12-06T22-28-10-"+sid+".jsonl")
			switch tool {
			case "claude":
				writeLines(t, filepath.Join(e.Root, "-work", sid+".jsonl"),
					`{"type":"user","uuid":"u","cwd":`+quote(cwd)+`,"message":{"content":"打包"}}`,
					answerLine("a", answer))
			case "agy":
				writeLines(t, agystore.TranscriptPath(e.Agy, sid),
					`{"step_index":0,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","content":"<USER_REQUEST>打包</USER_REQUEST>"}`,
					`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","content":`+quote(answer)+`}`)
				agystore.WriteZetaMeta(e.Agy, sid, agystore.ZetaMeta{Cwd: cwd})
			case "codex-response":
				writeLines(t, rollout,
					`{"type":"session_meta","payload":{"id":"`+sid+`"}}`,
					`{"type":"turn_context","payload":{"cwd":`+quote(cwd)+`}}`,
					`{"type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"打包"}]}}`,
					`{"type":"response_item","payload":{"type":"message","role":"assistant","content":[{"type":"output_text","text":`+quote(answer)+`}]}}`)
			case "codex":
				writeLines(t, rollout,
					`{"ordinal":1,"type":"session_meta","payload":{"id":"`+sid+`","history_mode":"paginated","cwd":`+quote(cwd)+`}}`,
					`{"ordinal":2,"type":"event_msg","payload":{"type":"item_completed","item":{"type":"UserMessage","id":"u","content":[{"type":"text","text":"打包"}]}}}`,
					`{"ordinal":3,"type":"event_msg","payload":{"type":"item_completed","item":{"type":"AgentMessage","id":"a","content":[{"type":"Text","text":`+quote(answer)+`}]}}}`)
			}
			inProcessCore(t, e, sessions.WatchOptions{})
			c := startServe(t, e, testIdle)
			c.send(`{"id":1,"method":"conv.open","conv":"a","session":"` + sid + `","title":"打包"}`)
			view := &convView{}
			view.until(t, c, func(obj) bool {
				return view.state["loading_history"] == false && len(view.items) >= 2
			})
			if view.state["harness"] != strings.TrimSuffix(tool, "-response") || view.state["cwd"] != cwd {
				t.Errorf("工具和工作目录 = %v %v，期望 %s %s", view.state["harness"], view.state["cwd"], tool, cwd)
			}
			item := asObj(view.items[len(view.items)-1])
			if item["text"] != answer {
				t.Errorf("回答原文改变：%q", item["text"])
			}
			want := "    ![示例](example.png)\n\n[包](file://" + cwd + "/out/app.zip) [源码](file:///repo/main.go#L42) [说明](file:///repo/README.md#L5)"
			if item["rendered_text"] != want {
				t.Errorf("展示正文 = %v，期望 %s", item["rendered_text"], want)
			}
			groups := asList(asObj(item["answer_images"])["groups"])
			if len(groups) != 1 || len(asList(groups[0])) != 1 {
				t.Fatalf("预览图分组 = %v", groups)
			}
			img := asObj(asList(groups[0])[0])
			if img["path"] != filepath.Join(cwd, "out", "图.png") || asString(img["version"]) == "" {
				t.Errorf("预览图路径或版本错误：%v", img)
			}
		})
	}
}
