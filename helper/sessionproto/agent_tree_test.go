package sessionproto

import (
	"encoding/json"
	"testing"
)

func TestAgentTreeStatePerRootActivity(t *testing.T) {
	snap := NewAgentTreeSnapshot("s", []AgentTreeNode{
		{ID: "a", ParentID: "s", Depth: 1, Label: "A", Model: "root-model", Status: AgentNodeRunning, Activity: "A 自己", StartedAt: 100},
		{ID: "a1", ParentID: "a", Depth: 2, Label: "A1", Model: "child-model", Status: AgentNodeRunning, Activity: "A1 在跑测试"},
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
		if r.ID == "a" && r.Model != "root-model" {
			t.Errorf("根节点模型 = %q", r.Model)
		}
		if r.Activity != w.activity || r.ActiveCount != w.count || r.StartedAt != w.started {
			t.Errorf("root %s = (%q, %d, %d), want (%q, %d, %d)", r.ID, r.Activity, r.ActiveCount, r.StartedAt, w.activity, w.count, w.started)
		}
	}
}

func TestRootEndTimeOnlyWhileTerminal(t *testing.T) {
	for _, status := range []string{AgentNodeRunning, AgentNodeWaiting, AgentNodeCompleted, AgentNodeFailed, AgentNodeKilled, AgentNodeStopped} {
		snap := NewAgentTreeSnapshot("s", []AgentTreeNode{
			{ID: "a", ParentID: "s", Depth: 1, Status: status, StartedAt: 100, UpdatedAt: 350},
		}, nil, nil, 0)
		want := int64(350)
		if status == AgentNodeRunning || status == AgentNodeWaiting {
			want = 0
		}
		if got := snap.State().Roots[0].EndedAt; got != want {
			t.Errorf("%s: endedAt = %d, want %d", status, got, want)
		}
	}
}

func TestAgentTreeWorktreeStateAndJSON(t *testing.T) {
	var nilWT *AgentTreeWorktree
	if nilWT.Clone() != nil {
		t.Fatal("nil worktree Clone 应返回 nil")
	}
	wt := &AgentTreeWorktree{
		Path:         "/tmp/wt/a",
		Branch:       "task/a",
		BaseCommit:   "abc1234",
		Dirty:        true,
		ChangedFiles: 3,
		AheadCommits: 1,
		Status:       WorktreeStatusPreserved,
	}
	cp := wt.Clone()
	cp.Branch = "mutated"
	if wt.Branch != "task/a" {
		t.Fatalf("Clone 应独立复制 worktree: %+v", wt)
	}

	node := AgentTreeNode{
		ID:         "del-1",
		ParentID:   "s",
		Depth:      1,
		Delegated:  true,
		AccessMode: DelegatedAccessWrite,
		Worktree:   wt,
		Status:     AgentNodeCompleted,
	}
	raw, err := json.Marshal(node)
	if err != nil {
		t.Fatal(err)
	}
	var decoded AgentTreeNode
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded.AccessMode != DelegatedAccessWrite || decoded.Worktree == nil || *decoded.Worktree != *wt {
		t.Fatalf("AgentTreeNode worktree JSON 往返不符: %+v", decoded)
	}

	snap := NewAgentTreeSnapshot("s", []AgentTreeNode{
		{ID: "ro", ParentID: "s", Depth: 1, AccessMode: DelegatedAccessReadOnly, Status: AgentNodeCompleted},
		{ID: "rw", ParentID: "s", Depth: 1, AccessMode: DelegatedAccessWrite, Status: AgentNodeWaiting},
		{ID: "rw-child-dirty", ParentID: "rw", Depth: 2, Worktree: wt, Status: AgentNodeCompleted},
		{ID: "rw-child-clean", ParentID: "rw", Depth: 2, Worktree: &AgentTreeWorktree{Path: "/tmp/wt/b", Dirty: true, ChangedFiles: 2, Status: WorktreeStatusCleaned}, Status: AgentNodeCompleted},
	}, nil, nil, 0)
	st := CloneAgentTreeState(snap.State())
	if len(st.Roots) != 2 {
		t.Fatalf("roots = %d, want 2", len(st.Roots))
	}
	for _, r := range st.Roots {
		switch r.ID {
		case "ro":
			if r.HasWritableWorktree || r.DirtyWorktrees != 0 {
				t.Errorf("只读根不应标记 writable/dirty: %+v", r)
			}
		case "rw":
			if !r.HasWritableWorktree || r.DirtyWorktrees != 1 {
				t.Errorf("可写根汇总异常（应忽略 cleaned 子节点）: %+v", r)
			}
		}
	}
}
