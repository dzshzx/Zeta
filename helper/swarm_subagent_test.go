package main

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/helper/agystore"
)

func TestSubagentOutputReadsSwarmMemberAndDoesNotFallbackWhenMissing(t *testing.T) {
	agyDir, err := filepath.Abs(filepath.Join("agystore", "testdata", "swarm_sample"))
	if err != nil {
		t.Fatal(err)
	}
	e := &env{root: t.TempDir(), agy: agyDir}
	const (
		coordID   = "59484fb8-e546-44ff-bcc3-b24e1c5cbf57"
		alphaID   = "b7bf66b7-9073-48c4-9f85-40ebeb98eb3f"
		missingID = "12345678-1234-1234-1234-1234567890ab"
	)

	// 1. 通过成员会话号（toolUse == hint == alphaID）直接读到真实样本中的 alpha transcript
	out, err := subagentOutput(e, []string{"0", "0", alphaID, alphaID, coordID})
	if err != nil {
		t.Fatalf("subagentOutput(alpha): %v", err)
	}
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	if len(lines) < 2 {
		t.Fatalf("应返回概要行与至少一条事件：%s", string(out))
	}
	var head struct {
		Type    string `json:"type"`
		Missing bool   `json:"missing"`
		AgentID string `json:"agent_id"`
		File    string `json:"file"`
		Offset  int64  `json:"offset"`
	}
	if err := json.Unmarshal([]byte(lines[0]), &head); err != nil {
		t.Fatal(err)
	}
	if head.Type != "zeta_subagent" || head.Missing || head.AgentID != alphaID || head.Offset <= 0 {
		t.Fatalf("alpha 概要行不对：%+v", head)
	}
	wantPath := agystore.TranscriptPath(agyDir, alphaID)
	if head.File != wantPath {
		t.Fatalf("head.File = %q, want %q", head.File, wantPath)
	}

	// 2. 不存在的成员会话号（toolUse == hint == missingID）必须返回 missing: true，不能回退到其他子代理
	missOut, err := subagentOutput(e, []string{"0", "0", missingID, missingID, coordID})
	if err != nil {
		t.Fatalf("subagentOutput(missing): %v", err)
	}
	var missHead struct {
		Type    string `json:"type"`
		Missing bool   `json:"missing"`
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(string(missOut))), &missHead); err != nil {
		t.Fatal(err)
	}
	if missHead.Type != "zeta_subagent" || !missHead.Missing {
		t.Fatalf("缺失的成员会话号应返回 missing:true，实际：%s", string(missOut))
	}
}
