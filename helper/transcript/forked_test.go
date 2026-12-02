package transcript

import "testing"

// 载入历史期间实时补出的调用（接回进程时 task_started 先重放、历史后到）：新的归约器接过旧的索引后，结局到了照样回填，
// 不会因为找不到这一步而在这一轮结束时被标成已中断。
func TestKeepToolsOfLetsLateResultReachCarriedStep(t *testing.T) {
	old := New("a")
	old.ApplyAssistant(ForkedCommandCall("ae97", "code-review"), false)
	fresh := New("h")
	fresh.Items = append(fresh.Items, old.Items...)
	fresh.KeepToolsOf(old)

	m, opts := ForkedCommandResult("ae97", false)
	fresh.ApplyUser(m, false, opts)

	var step *Step
	for _, it := range fresh.Items {
		for _, s := range it.Steps {
			if s.ID == ForkedCommandID("ae97") {
				step = s
			}
		}
	}
	if step == nil || step.Status != ToolSuccess || fresh.SubagentID(ForkedCommandID("ae97")) != "ae97" {
		t.Fatalf("接过来的那一步：%+v", step)
	}
}
