package main

import (
	"path/filepath"
	"testing"

	"github.com/dzshzx/Zeta/helper/agystore"
	"github.com/dzshzx/Zeta/helper/conv"
	"github.com/dzshzx/Zeta/helper/internal/sessions"
)

func TestSubagentOutputReadsSwarmMemberAndDoesNotFallbackWhenMissing(t *testing.T) {
	agyDir, err := filepath.Abs(filepath.Join("agystore", "testdata", "swarm_sample"))
	if err != nil {
		t.Fatal(err)
	}
	e := &env{Root: t.TempDir(), Agy: agyDir}
	const (
		coordID   = "59484fb8-e546-44ff-bcc3-b24e1c5cbf57"
		alphaID   = "b7bf66b7-9073-48c4-9f85-40ebeb98eb3f"
		missingID = "12345678-1234-1234-1234-1234567890ab"
	)

	// 1. 通过成员会话号（ToolUse == AgentID == alphaID）直接读到真实样本中的 alpha transcript
	res, err := sessions.ReadSubagent(e, conv.SubagentRequest{ToolUse: alphaID, AgentID: alphaID, Sessions: []string{coordID}}, sessions.SubagentChunk)
	if err != nil {
		t.Fatalf("readSubagent(alpha): %v", err)
	}
	if res.Missing || res.Meta.AgentID != alphaID || res.Offset <= 0 || len(res.Events) == 0 {
		t.Fatalf("alpha 结果不对：%+v", res)
	}
	wantPath := agystore.TranscriptPath(agyDir, alphaID)
	if res.File != wantPath {
		t.Fatalf("res.File = %q, want %q", res.File, wantPath)
	}

	// 2. 不存在的成员会话号（ToolUse == AgentID == missingID）必须返回 Missing: true，不能回退到其他子代理
	missRes, err := sessions.ReadSubagent(e, conv.SubagentRequest{ToolUse: missingID, AgentID: missingID, Sessions: []string{coordID}}, sessions.SubagentChunk)
	if err != nil {
		t.Fatalf("readSubagent(missing): %v", err)
	}
	if !missRes.Missing {
		t.Fatalf("缺失的成员会话号应返回 Missing:true，实际：%+v", missRes)
	}
}
