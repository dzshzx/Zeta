package conv

import (
	"encoding/json"
	"testing"
)

func TestSwarmSeedPreservedAcrossPagination(t *testing.T) {
	seedRaw := json.RawMessage(`[
		{"type":"assistant","message":{"id":"m1","content":[{"type":"tool_use","id":"s1","name":"swarm","input":{"action":"title","title":"并发重构"}}]}},
		{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"s1","content":"ok"}]}}
	]`)
	steps := seedSteps(seedRaw)
	st := swarmOf(steps, nil)
	if st == nil || st.Title != "并发重构" {
		t.Fatalf("swarmOf(seed) = %+v, want title 并发重构", st)
	}
}
