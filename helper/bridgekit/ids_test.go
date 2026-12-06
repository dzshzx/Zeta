package bridgekit

import (
	"strings"
	"sync"
	"testing"
)

// 两个实例（同一对话重启前后的两个桥接进程，或两个对话各自的桥接进程）用同一前缀也不能给出相同的编号。
func TestIDSourceDistinctAcrossInstances(t *testing.T) {
	var a, b IDSource
	seen := map[string]bool{}
	for range 3 {
		for _, id := range []string{a.Next("agy-elicit-"), b.Next("agy-elicit-")} {
			if seen[id] {
				t.Fatalf("duplicate id %q", id)
			}
			if !strings.HasPrefix(id, "agy-elicit-") {
				t.Fatalf("id %q lost its prefix", id)
			}
			seen[id] = true
		}
	}
}

// 同一实例的序号不因前缀不同而重新计数，并发取号也不重复。
func TestIDSourceConcurrentUnique(t *testing.T) {
	var s IDSource
	const n = 200
	ids := make(chan string, n)
	var wg sync.WaitGroup
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ids <- s.Next([]string{"p-", "q-"}[i%2])
		}()
	}
	wg.Wait()
	close(ids)
	seen := map[string]bool{}
	for id := range ids {
		tail := id[strings.IndexByte(id, '-')+1:]
		if seen[tail] {
			t.Fatalf("sequence reused: %q", id)
		}
		seen[tail] = true
	}
}

// 两个注册表（两个桥接进程）的第一个请求号不同：客户端按请求号记作答草稿与提醒状态。
func TestPromptRegistryIDsDistinctAcrossRegistries(t *testing.T) {
	var r1, r2 PromptRegistry[struct{}]
	if a, b := r1.NextID("agy-elicit-"), r2.NextID("agy-elicit-"); a == b {
		t.Fatalf("both registries issued %q", a)
	}
}
