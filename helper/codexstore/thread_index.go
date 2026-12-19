package codexstore

import (
	"strings"
	"sync"
)

const threadIndexMaxEntries = 4096

// threadIndex 是内存里的线程父子索引（键都是小写会话号）：子线程 → 派出它的线程，来自 rollout 开头写明的父线程与父线程里的派出记录。
// 分叉出来的会话会带着原会话的派出记录，所以一个子线程可以有多个上级。roots 是开头写明不是子代理的线程，向上查到这里就到头。
// 只增量收录扫描过的 rollout，查不到不代表没有关系：relation 会说明上级是不是都记全了。
type threadIndex struct {
	mu      sync.Mutex
	parents map[string]map[string]bool
	roots   map[string]bool
}

func (x *threadIndex) observe(path string, sc *codexRolloutScan) {
	id := rolloutID(path)
	if id == "" || sc == nil {
		return
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	if x.parents == nil || len(x.parents)+len(x.roots) >= threadIndexMaxEntries {
		x.parents, x.roots = map[string]map[string]bool{}, map[string]bool{}
	}
	if sc.root {
		x.roots[id] = true
	}
	x.linkLocked(id, sc.parentID)
	for _, sp := range sc.spawns {
		x.linkLocked(sp.childID, id)
	}
}

func (x *threadIndex) linkLocked(child, parent string) {
	child, parent = strings.ToLower(child), strings.ToLower(parent)
	if !IsSessionID(child) || !IsSessionID(parent) || child == parent {
		return
	}
	if x.parents[child] == nil {
		x.parents[child] = map[string]bool{}
	}
	x.parents[child][parent] = true
}

// relation 报告 id 是不是 root 的后代。不是后代、途中又有线程不知道上级时 known 为假。
func (x *threadIndex) relation(id, root string) (within, known bool) {
	x.mu.Lock()
	defer x.mu.Unlock()
	return x.relationLocked(id, root)
}

func (x *threadIndex) relationLocked(id, root string) (within, known bool) {
	known = true
	seen := map[string]bool{id: true}
	for queue := []string{id}; len(queue) > 0; queue = queue[1:] {
		cur := queue[0]
		if len(x.parents[cur]) == 0 && !x.roots[cur] {
			known = false
		}
		for p := range x.parents[cur] {
			if p == root {
				return true, true
			}
			if !seen[p] {
				seen[p] = true
				queue = append(queue, p)
			}
		}
	}
	return false, known
}

func (x *threadIndex) descendants(root string) []string {
	root = strings.ToLower(root)
	if root == "" {
		return nil
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	if len(x.parents) == 0 {
		return nil
	}
	children := make(map[string][]string, len(x.parents))
	for child, parents := range x.parents {
		for p := range parents {
			children[p] = append(children[p], child)
		}
	}
	if len(children[root]) == 0 {
		return nil
	}
	seen := map[string]bool{root: true}
	var ids []string
	for queue := []string{root}; len(queue) > 0; queue = queue[1:] {
		for _, child := range children[queue[0]] {
			if !seen[child] {
				seen[child] = true
				ids = append(ids, child)
				queue = append(queue, child)
			}
		}
	}
	return ids
}

func (x *threadIndex) forget(ids map[string]bool) {
	x.mu.Lock()
	defer x.mu.Unlock()
	for id := range ids {
		delete(x.parents, id)
		delete(x.roots, id)
	}
}
