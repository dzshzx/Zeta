package sessionproto

import "testing"

// 每个根节点各带自己子树的进度句与运行数，不再共用整树的 ActiveAction。
func TestAgentTreeStatePerRootActivity(t *testing.T) {
	snap := NewAgentTreeSnapshot("s", []AgentTreeNode{
		{ID: "a", ParentID: "s", Depth: 1, Label: "A", Status: AgentNodeRunning, Activity: "A 自己", StartedAt: 100},
		{ID: "a1", ParentID: "a", Depth: 2, Label: "A1", Status: AgentNodeRunning, Activity: "A1 在跑测试"},
		{ID: "b", ParentID: "s", Depth: 1, Label: "B", Status: AgentNodeRunning, Activity: "B 在读配置", StartedAt: 200},
		{ID: "c", ParentID: "s", Depth: 1, Label: "C", Status: AgentNodeCompleted, Activity: "C 旧动作", StartedAt: 50},
		{ID: "c1", ParentID: "c", Depth: 2, Label: "C1", Status: AgentNodeRunning, Killed: true, Activity: "被结束"},
	}, nil, nil, 0)
	st := snap.State()
	want := map[string]struct {
		activity string
		count    int
		started  int64
	}{
		"a": {"A1 在跑测试", 2, 100},
		"b": {"B 在读配置", 1, 200},
		"c": {"", 0, 50},
	}
	if len(st.Roots) != len(want) {
		t.Fatalf("roots = %d, want %d", len(st.Roots), len(want))
	}
	for _, r := range st.Roots {
		w := want[r.ID]
		if r.Activity != w.activity || r.ActiveCount != w.count || r.StartedAt != w.started {
			t.Errorf("root %s = (%q, %d, %d), want (%q, %d, %d)", r.ID, r.Activity, r.ActiveCount, r.StartedAt, w.activity, w.count, w.started)
		}
	}
}
