package codexstore

import (
	"strconv"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/helper/internal/fsutil"
	"github.com/dzshzx/Zeta/helper/sessionproto"
)

// 新格式 Codex 记录（结构照真实 rollout）：spawn_agent 的输出只有 task_name、nickname，send_message 的 target 是任务名，
// 子会话 ID 只在紧随调用写下的 event_msg item_completed（item.type=SubAgentActivity，item.id=调用的 call_id）里；
// 出错结束的一轮写成带 error 对象的 task_complete；父会话还会写 SubAgentActivity completed 表示子代理收尾。
func writeNewFormatCodexTree(t *testing.T, codexDir string) (rootPath string) {
	t.Helper()
	act := func(ord int, ts, callID, child, kind string) string {
		return `{"ordinal":` + strconv.Itoa(ord) + `,"timestamp":"` + ts + `","type":"event_msg","payload":{"type":"item_completed","thread_id":"` + newRootID + `","turn_id":"t1","item":{"type":"SubAgentActivity","id":"` + callID + `","kind":"` + kind + `","agent_thread_id":"` + child + `","agent_path":"/root/x"},"started_at_ms":1,"completed_at_ms":2}}`
	}
	spawn := func(ord int, ts, callID, task string) []string {
		return []string{
			`{"ordinal":` + strconv.Itoa(ord) + `,"timestamp":"` + ts + `","type":"response_item","payload":{"type":"function_call","name":"spawn_agent","namespace":"collab","call_id":"` + callID + `","arguments":` + mustCodexJSON(t, mustCodexJSON(t, map[string]any{"task_name": task, "message": "去做 " + task})) + `}}`,
		}
	}
	output := func(ord int, ts, callID, out string) string {
		return `{"ordinal":` + strconv.Itoa(ord) + `,"timestamp":"` + ts + `","type":"response_item","payload":{"type":"function_call_output","call_id":"` + callID + `","output":` + mustCodexJSON(t, out) + `}}`
	}
	lines := []string{
		`{"ordinal":1,"timestamp":"2026-12-10T01:00:00Z","type":"session_meta","payload":{"id":"` + newRootID + `","cwd":"/repo"}}`,
		`{"ordinal":2,"timestamp":"2026-12-10T01:00:00Z","type":"event_msg","payload":{"type":"task_started","turn_id":"t1","started_at":1}}`,
	}
	lines = append(lines, spawn(3, "2026-12-10T01:00:01Z", "call_a", "worker_a")...)
	lines = append(lines,
		act(4, "2026-12-10T01:00:01Z", "call_a", newChildA, "started"),
		output(5, "2026-12-10T01:00:01Z", "call_a", `{"task_name":"worker_a","nickname":"Ada"}`),
	)
	lines = append(lines, spawn(6, "2026-12-10T01:00:02Z", "call_b", "worker_b")...)
	lines = append(lines,
		act(7, "2026-12-10T01:00:02Z", "call_b", newChildB, "started"),
		output(8, "2026-12-10T01:00:02Z", "call_b", `{"task_name":"worker_b"}`),
	)
	lines = append(lines, spawn(9, "2026-12-10T01:00:03Z", "call_c", "worker_c")...)
	lines = append(lines,
		act(10, "2026-12-10T01:00:03Z", "call_c", newChildC, "started"),
		output(11, "2026-12-10T01:00:03Z", "call_c", `{"task_name":"worker_c","nickname":"Cy"}`),
		`{"ordinal":12,"timestamp":"2026-12-10T01:00:20Z","type":"response_item","payload":{"type":"function_call","name":"send_message","namespace":"collab","call_id":"call_s","arguments":`+mustCodexJSON(t, mustCodexJSON(t, map[string]any{"target": "worker_a", "message": "再核对一遍边界"}))+`}}`,
		act(13, "2026-12-10T01:00:20Z", "call_s", newChildA, "interacted"),
		output(14, "2026-12-10T01:00:20Z", "call_s", ""),
		act(15, "2026-12-10T01:00:30Z", "call_wait", newChildC, "completed"),
	)
	rootPath = writeRollout(t, codexDir, "10", newRootID, lines)

	meta := func(child, task string) string {
		return `{"ordinal":1,"timestamp":"2026-12-10T01:00:01Z","type":"session_meta","payload":{"id":"` + child + `","cwd":"/repo","source":{"subagent":{"thread_spawn":{"parent_thread_id":"` + newRootID + `","depth":1,"agent_path":"/root/` + task + `"}}}}}`
	}
	// A：还在干活（收到 send_message 之后继续执行命令）
	writeRollout(t, codexDir, "10", newChildA, []string{
		meta(newChildA, "worker_a"),
		`{"ordinal":2,"timestamp":"2026-12-10T01:00:02Z","type":"event_msg","payload":{"type":"task_started","turn_id":"a1"}}`,
		`{"ordinal":3,"timestamp":"2026-12-10T01:00:21Z","type":"response_item","payload":{"type":"custom_tool_call","call_id":"exec1","name":"exec","input":"go test ./..."}}`,
	})
	// B：这一轮以带 error 对象的 task_complete 结束（模型容量不足）
	writeRollout(t, codexDir, "10", newChildB, []string{
		meta(newChildB, "worker_b"),
		`{"ordinal":2,"timestamp":"2026-12-10T01:00:03Z","type":"event_msg","payload":{"type":"task_started","turn_id":"b1"}}`,
		`{"ordinal":3,"timestamp":"2026-12-10T01:00:05Z","type":"event_msg","payload":{"type":"task_complete","turn_id":"b1","last_agent_message":null,"error":{"message":"Selected model is at capacity. Please try a different model.","codex_error_info":"server_overloaded"},"started_at":1,"completed_at":2,"duration_ms":1}}`,
	})
	// C：自己的记录停在半路，靠父会话的 SubAgentActivity completed 收尾
	writeRollout(t, codexDir, "10", newChildC, []string{
		meta(newChildC, "worker_c"),
		`{"ordinal":2,"timestamp":"2026-12-10T01:00:04Z","type":"event_msg","payload":{"type":"task_started","turn_id":"c1"}}`,
		`{"ordinal":3,"timestamp":"2026-12-10T01:00:06Z","type":"response_item","payload":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"查完了"}]}}`,
	})
	return rootPath
}

const (
	newRootID = "019d0000-0000-7000-8000-000000000001"
	newChildA = "019d0000-0000-7000-8000-00000000000a"
	newChildB = "019d0000-0000-7000-8000-00000000000b"
	newChildC = "019d0000-0000-7000-8000-00000000000c"
)

func TestAgentTreeNewFormatDiscoversChildrenAndStatuses(t *testing.T) {
	codexDir := Dir(t.TempDir())
	writeNewFormatCodexTree(t, codexDir)

	r := NewAgentTreeReader()
	snap := r.Read(codexDir, newRootID)
	if snap == nil || len(snap.Nodes) != 3 {
		t.Fatalf("新格式应读出 3 个子代理节点，得到 %+v", snap)
	}
	byID := map[string]sessionproto.AgentTreeNode{}
	for _, n := range snap.Nodes {
		byID[n.ID] = n
	}
	if n := byID[newChildA]; n.Status != sessionproto.AgentNodeRunning {
		t.Fatalf("A 仍在执行命令，应为 running：%+v", n)
	}
	b := byID[newChildB]
	if b.Status != sessionproto.AgentNodeFailed || b.Failure == nil || b.Failure.Kind != "quota" ||
		!strings.Contains(b.Failure.Text, "Selected model is at capacity") {
		t.Fatalf("B 以带 error 的 task_complete 结束，应为容量类失败：%+v failure=%+v", b, b.Failure)
	}
	if n := byID[newChildC]; n.Status != sessionproto.AgentNodeCompleted {
		t.Fatalf("C 的父会话写了 SubAgentActivity completed，应为 completed：%+v", n)
	}
	if snap.ActiveCount != 1 || snap.AlertCount != 1 {
		t.Fatalf("ActiveCount=%d AlertCount=%d，应为 1、1", snap.ActiveCount, snap.AlertCount)
	}

	// send_message 的 target 是任务名，消息要指向 A 的会话 ID
	var send *sessionproto.AgentTreeMessage
	for i := range snap.Messages {
		if snap.Messages[i].ID == "send-call_s" {
			send = &snap.Messages[i]
		}
	}
	if send == nil || send.ToID != newChildA {
		t.Fatalf("send_message 应指向 A：%+v", send)
	}
	got, err := r.ReadMessageContent(codexDir, []string{newRootID}, newRootID, "send-call_s")
	if err != nil || got.ToID != newChildA || got.Content != "再核对一遍边界" {
		t.Fatalf("ReadMessageContent(send) = %+v, %v", got, err)
	}

	if f, ok := r.FindSubagent(codexDir, "call_b", "", []string{newRootID}); !ok || f.Meta.AgentID != newChildB || !f.Meta.Failed {
		t.Fatalf("FindSubagent(call_b) = (%+v, %v)，应找到出错结束的 B", f, ok)
	}
	pB := r.resolveRolloutPath(codexDir, newChildB)
	if m := r.readRolloutScan(codexDir, pB, fsutil.StatFile(pB)).subagentMeta(newChildB); !m.Failed || m.Finished {
		t.Fatalf("B 的子会话元数据应为失败：%+v", m)
	}
}

func TestTimelineAndUsageLinkNewFormatChildren(t *testing.T) {
	codexDir := Dir(t.TempDir())
	rootPath := writeNewFormatCodexTree(t, codexDir)

	tl, err := ReadTimeline(rootPath)
	if err != nil {
		t.Fatal(err)
	}
	linked := map[string]string{}
	for _, c := range tl.subagentCalls {
		linked[c.callID] = c.childID
	}
	for call, child := range map[string]string{"call_a": newChildA, "call_b": newChildB, "call_c": newChildC} {
		if linked[call] != child {
			t.Fatalf("对话记录里 %s 应关联到子代理 %s，得到 %q", call, child, linked[call])
		}
	}

	_, children := summarizeRolloutUsage(codexDir, rootPath, "", nil)
	if strings.Join(children, ",") != strings.Join([]string{newChildA, newChildB, newChildC}, ",") {
		t.Fatalf("用量汇总应计入 3 个子代理，得到 %v", children)
	}
}
