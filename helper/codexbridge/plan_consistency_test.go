package codexbridge

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/helper/bridgekit"
	"github.com/dzshzx/Zeta/helper/bridgeproto"
	"github.com/dzshzx/Zeta/helper/codexstore"
	"github.com/dzshzx/Zeta/helper/transcript"
)

func collectToolSteps(r *transcript.Reducer) []*transcript.Step {
	var out []*transcript.Step
	for _, it := range r.Items {
		for _, s := range it.Steps {
			if s.Kind == transcript.StepTool {
				out = append(out, s)
			}
		}
	}
	return out
}

func decodeStepInput(t *testing.T, raw json.RawMessage) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatalf("解析步骤参数失败 %q：%v", string(raw), err)
	}
	return m
}

func writePlanRollout(t *testing.T, historyMode string, lines ...string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "sessions", "2026", "12", "20")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	meta := `{"timestamp":"2026-12-20T05:00:00Z","type":"session_meta","payload":{"id":"thr-1","cwd":"/repo"}}`
	if historyMode != "" {
		meta = `{"timestamp":"2026-12-20T05:00:00Z","type":"session_meta","payload":{"id":"thr-1","cwd":"/repo","history_mode":"` + historyMode + `"}}`
	}
	all := append([]string{meta}, lines...)
	path := filepath.Join(dir, "rollout-2026-12-20T05-00-00-thr-1.jsonl")
	if err := os.WriteFile(path, []byte(strings.Join(all, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestTurnPlanUpdatedMatchesCodexstoreReload(t *testing.T) {
	h := newTestHarness(t, RunOptions{Options: bridgekit.Options{Cwd: "/repo"}})
	events := h.runTurn(func() {
		h.notifyRaw("turn/plan/updated", `{"threadId":"thr-1","turnId":"t-1","explanation":"  先排查现有实现，再补回归测试  ","plan":[{"step":"查","status":"completed"},{"step":"改","status":"inProgress"}]}`)
		h.notifyRaw("turn/plan/updated", `{"threadId":"thr-1","turnId":"t-1","plan":[{"step":"甲","status":"inProgress"},{"step":"乙","status":"in-progress"},{"step":"丙","status":"DONE"},{"step":"丁","status":"canceled"},{"step":"戊","status":""}]}`)
		h.notifyRaw("turn/plan/updated", `{"threadId":"thr-1","turnId":"t-1","plan":[]}`)
		h.notifyRaw("turn/plan/updated", `{"threadId":"thr-1","turnId":"t-1","plan":null}`)
		h.notifyRaw("turn/plan/updated", `{"threadId":"thr-1","turnId":"t-1"}`)
		h.notifyRaw("turn/completed", turnDone)
	})

	// 1. 实时流必须保留 PlanUpdateBody（携带 Entries + 已裁剪 Explanation）供浮动待办清单消费
	var planFrames []bridgeproto.PlanUpdateBody
	liveReducer := transcript.New("")
	for _, ev := range events {
		if pb, ok := ev.Body.(bridgeproto.PlanUpdateBody); ok {
			planFrames = append(planFrames, pb)
		}
		liveReducer.ApplyBusFrame(ev.Frame, ev.Body, ev.Frame.TimestampMs)
	}
	if len(planFrames) != 3 {
		t.Fatalf("PlanUpdateBody 帧数 = %d，want 3", len(planFrames))
	}
	if planFrames[0].Explanation != "先排查现有实现，再补回归测试" {
		t.Fatalf("第 1 帧 Explanation = %q，want trimmed explanation", planFrames[0].Explanation)
	}
	if planFrames[0].Entries[1].Status != bridgeproto.PlanInProgress || planFrames[0].Entries[0].Content != "查" {
		t.Fatalf("第 1 帧 Entries 不对：%+v", planFrames[0].Entries)
	}
	wantStatuses := []bridgeproto.PlanStatus{
		bridgeproto.PlanInProgress,
		bridgeproto.PlanInProgress,
		bridgeproto.PlanCompleted,
		bridgeproto.PlanCancelled,
		bridgeproto.PlanPending,
	}
	if len(planFrames[1].Entries) != len(wantStatuses) {
		t.Fatalf("第 2 帧 Entries 数 = %d，want %d", len(planFrames[1].Entries), len(wantStatuses))
	}
	for i, ws := range wantStatuses {
		if planFrames[1].Entries[i].Status != ws {
			t.Fatalf("第 2 帧 Entries[%d].Status = %q，want %q", i, planFrames[1].Entries[i].Status, ws)
		}
	}
	if planFrames[2].Entries == nil || len(planFrames[2].Entries) != 0 || planFrames[2].Explanation != "" {
		t.Fatalf("第 3 帧空计划应保留非 nil 空 Entries：%+v", planFrames[2])
	}

	liveSteps := collectToolSteps(liveReducer)
	if len(liveSteps) != 3 {
		t.Fatalf("实时流 update_plan 步骤数 = %d，want 3", len(liveSteps))
	}

	// 2. 与 paginated 及 legacy 两种 rollout 格式的磁盘重载结果逐项比对
	rolloutLines := []string{
		`{"timestamp":"2026-12-20T05:00:01Z","type":"response_item","payload":{"type":"function_call","call_id":"c1","name":"update_plan","arguments":"{\"explanation\":\"  先排查现有实现，再补回归测试  \",\"plan\":[{\"step\":\"查\",\"status\":\"completed\"},{\"step\":\"改\",\"status\":\"inProgress\"}]}"}}`,
		`{"timestamp":"2026-12-20T05:00:02Z","type":"response_item","payload":{"type":"function_call_output","call_id":"c1","output":"Plan updated"}}`,
		`{"timestamp":"2026-12-20T05:00:03Z","type":"response_item","payload":{"type":"function_call","call_id":"c2","name":"update_plan","arguments":"{\"plan\":[{\"step\":\"甲\",\"status\":\"inProgress\"},{\"step\":\"乙\",\"status\":\"in-progress\"},{\"step\":\"丙\",\"status\":\"DONE\"},{\"step\":\"丁\",\"status\":\"canceled\"},{\"step\":\"戊\",\"status\":\"\"}]}"}}`,
		`{"timestamp":"2026-12-20T05:00:04Z","type":"response_item","payload":{"type":"function_call_output","call_id":"c2","output":""}}`,
		`{"timestamp":"2026-12-20T05:00:05Z","type":"response_item","payload":{"type":"function_call","call_id":"c3","name":"update_plan","arguments":"{\"plan\":[]}"}}`,
		`{"timestamp":"2026-12-20T05:00:06Z","type":"response_item","payload":{"type":"function_call_output","call_id":"c3","output":""}}`,
	}

	for _, mode := range []string{"paginated", ""} {
		t.Run("history_mode="+mode, func(t *testing.T) {
			path := writePlanRollout(t, mode, rolloutLines...)
			tl, err := codexstore.ReadTimeline(path)
			if err != nil {
				t.Fatal(err)
			}
			reloadReducer := transcript.New("")
			for _, ev := range tl.Events {
				if ev.Message == nil {
					continue
				}
				switch ev.Type {
				case "assistant":
					reloadReducer.ApplyAssistant(*ev.Message, true)
				case "user":
					reloadReducer.ApplyUser(*ev.Message, false, transcript.UserOptions{Result: ev.ToolUseResult})
				}
			}
			reloadSteps := collectToolSteps(reloadReducer)
			if len(reloadSteps) != len(liveSteps) {
				t.Fatalf("重载步骤数 = %d，实时 = %d", len(reloadSteps), len(liveSteps))
			}
			for i := range liveSteps {
				ls, rs := liveSteps[i], reloadSteps[i]
				if ls.Name != rs.Name || ls.Status != rs.Status || ls.Result != rs.Result || !reflect.DeepEqual(ls.Look, rs.Look) {
					t.Errorf("步骤[%d] 不一致：\nlive:   name=%q status=%q result=%q look=%+v\nreload: name=%q status=%q result=%q look=%+v",
						i, ls.Name, ls.Status, ls.Result, ls.Look, rs.Name, rs.Status, rs.Result, rs.Look)
				}
				li, ri := decodeStepInput(t, ls.Input), decodeStepInput(t, rs.Input)
				if !reflect.DeepEqual(li, ri) {
					t.Errorf("步骤[%d] 参数不一致：\nlive:   %#v\nreload: %#v", i, li, ri)
				}
			}
			if liveSteps[0].Result != "先排查现有实现，再补回归测试" {
				t.Errorf("步骤[0] 未保留 explanation：%q", liveSteps[0].Result)
			}
			if liveSteps[1].Result != "plan updated" {
				t.Errorf("步骤[1] 默认结果不对：%q", liveSteps[1].Result)
			}
			if liveSteps[2].Result != "plan updated" {
				t.Errorf("步骤[2] 空计划默认结果不对：%q", liveSteps[2].Result)
			}
			if got := string(liveSteps[2].Input); got != `{"steps":[]}` {
				t.Errorf("步骤[2] 空计划参数不对：%s", got)
			}
		})
	}
}
