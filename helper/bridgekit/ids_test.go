package bridgekit

import (
	"strings"
	"sync"
	"testing"
)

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
