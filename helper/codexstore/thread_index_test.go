package codexstore

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func writeSpawningRollout(t *testing.T, codexDir, id, parent string, children ...string) string {
	t.Helper()
	meta := `{"ordinal":1,"timestamp":"2026-12-10T01:00:00Z","type":"session_meta","payload":{"id":"` + id + `"}}`
	if parent != "" {
		meta = `{"ordinal":1,"timestamp":"2026-12-10T01:00:00Z","type":"session_meta","payload":{"id":"` + id + `","thread_source":"subagent","parent_thread_id":"` + parent + `"}}`
	}
	lines := []string{meta}
	for i, child := range children {
		lines = append(lines, fmt.Sprintf(`{"ordinal":%d,"timestamp":"2026-12-10T01:00:01Z","type":"response_item","payload":{"type":"function_call","call_id":"c%d","name":"spawn_agent","arguments":"{}"}}`, 2*i+2, i),
			fmt.Sprintf(`{"ordinal":%d,"timestamp":"2026-12-10T01:00:02Z","type":"response_item","payload":{"type":"function_call_output","call_id":"c%d","output":"{\"agent_id\":\"%s\"}"}}`, 2*i+3, i, child))
	}
	return writeRollout(t, codexDir, "10", id, lines)
}

func TestForgetSessionFindsCachedDescendants(t *testing.T) {
	const (
		root  = "019d0000-0000-7000-8000-0000000000a1"
		child = "019d0000-0000-7000-8000-0000000000a2"
		grand = "019d0000-0000-7000-8000-0000000000a3"
		other = "019d0000-0000-7000-8000-0000000000b1"
		alien = "019d0000-0000-7000-8000-0000000000b2"
	)
	setup := func(t *testing.T) (dir, rootPath, childPath, grandPath, alienPath string) {
		dir = Dir(t.TempDir())
		rootPath = writeSpawningRollout(t, dir, root, "", child)
		childPath = writeSpawningRollout(t, dir, child, root, grand)
		grandPath = writeSpawningRollout(t, dir, grand, child)
		writeSpawningRollout(t, dir, other, "", alien)
		alienPath = writeSpawningRollout(t, dir, alien, other)
		return
	}

	t.Run("扫描过的只查内存", func(t *testing.T) {
		dir, rootPath, childPath, grandPath, alienPath := setup(t)
		r := NewAgentTreeReader()
		for _, id := range []string{root, other} {
			if r.ReadSummary(dir, id) == nil {
				t.Fatal("没读出执行树")
			}
		}
		// 快照被挤掉、上级的记录也从磁盘上没了，仍认得出孙线程。
		clear(r.snaps)
		for _, p := range []string{rootPath, childPath} {
			if err := os.Remove(p); err != nil {
				t.Fatal(err)
			}
		}
		rebuilds := r.rebuilds
		if got := r.ForgetSession(dir, root, []string{grandPath, alienPath}); !slices.Equal(got, []string{grandPath}) {
			t.Fatalf("认出 %v，期望只有孙线程", got)
		}
		if r.rebuilds != rebuilds {
			t.Fatal("父子关系已经记全，不该再读执行树")
		}
		if len(r.scanCache) != 2 || r.scanCache[alienPath] == nil || len(r.threads.parents) != 1 {
			t.Fatalf("只该清掉这棵子树：scan=%d parents=%v", len(r.scanCache), r.threads.parents)
		}
	})

	t.Run("没扫描过的读一次执行树", func(t *testing.T) {
		dir, _, childPath, grandPath, alienPath := setup(t)
		r := NewAgentTreeReader()
		if got := r.ForgetSession(dir, root, []string{alienPath, grandPath, childPath}); !slices.Equal(got, []string{grandPath, childPath}) {
			t.Fatalf("认出 %v，期望子线程与孙线程", got)
		}
		if r.rebuilds != 1 || len(r.scanCache) != 0 {
			t.Fatalf("rebuilds=%d scan=%d", r.rebuilds, len(r.scanCache))
		}
	})

	t.Run("索引丢了但快照还有效", func(t *testing.T) {
		dir, _, _, grandPath, _ := setup(t)
		r := NewAgentTreeReader()
		r.ReadSummary(dir, root)
		r.threads = threadIndex{}
		if got := r.ForgetSession(dir, root, []string{grandPath}); !slices.Equal(got, []string{grandPath}) {
			t.Fatalf("认出 %v，期望孙线程", got)
		}
	})

	t.Run("没有候选时不碰磁盘", func(t *testing.T) {
		dir, _, _, _, _ := setup(t)
		r := NewAgentTreeReader()
		if got := r.ForgetSession(dir, root, nil); got != nil || r.rebuilds != 0 {
			t.Fatalf("got=%v rebuilds=%d", got, r.rebuilds)
		}
	})
}

func TestThreadIndexRelation(t *testing.T) {
	id := func(n int) string { return fmt.Sprintf("019d0000-0000-7000-8000-%012d", n) }
	path := func(n int) string {
		return filepath.Join("/c", "sessions", "2026", "12", "10", "rollout-2026-12-10T10-00-00-"+id(n)+".jsonl")
	}
	var x threadIndex
	x.observe(path(2), &codexRolloutScan{parentID: id(1)})
	if within, known := x.relation(id(2), id(9)); within || known {
		t.Fatal("上级没扫描过，不能断言无关")
	}
	// 父会话与从它分叉出来的会话都带着派出记录，删哪个都算。
	for _, n := range []int{1, 3} {
		x.observe(path(n), &codexRolloutScan{root: true, spawns: []codexSpawnEdge{{childID: id(2)}}})
	}
	for _, root := range []int{1, 3} {
		if within, _ := x.relation(id(2), id(root)); !within {
			t.Fatalf("%d 的派出记录没记下", root)
		}
	}
	if within, known := x.relation(id(2), id(9)); within || !known {
		t.Fatal("查到根都没有，应断言无关")
	}
	for n := range threadIndexMaxEntries + 10 {
		x.observe(path(100+n), &codexRolloutScan{root: true})
	}
	if n := len(x.parents) + len(x.roots); n > threadIndexMaxEntries {
		t.Fatalf("索引涨到 %d 条", n)
	}
}
