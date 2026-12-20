package sessionstore

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/helper/internal/fsutil"
)

func TestRealModel(t *testing.T) {
	for _, tc := range []struct {
		model string
		want  bool
	}{
		{"", false},
		{"<synthetic>", false},
		{"gemini-4-neon", true},
		{"gpt-5.4", true},
		{"claude-opus-5", true},
	} {
		if got := RealModel(tc.model); got != tc.want {
			t.Errorf("RealModel(%q) = %v, want %v", tc.model, got, tc.want)
		}
	}
}

func TestToolDetail(t *testing.T) {
	if got := ToolDetail("run_command", fsutil.Obj{"CommandLine": "git status\nmore"}, nil); got != "git status …" {
		t.Fatalf("ToolDetail(run_command) = %q, want %q", got, "git status …")
	}
	if got := ToolDetail("exec_command", fsutil.Obj{"cmd": "go test ./...\nmore"}, nil); got != "go test ./... …" {
		t.Fatalf("ToolDetail(exec_command) = %q, want %q", got, "go test ./... …")
	}
	raw := json.RawMessage(`{"a":1,"b":"ok"}`)
	if got := ToolDetail("custom_tool", fsutil.Obj{"a": float64(1), "b": "ok"}, raw); got == "" || !strings.Contains(got, `"b": "ok"`) {
		t.Fatalf("ToolDetail(custom_tool) = %q", got)
	}
	if got := ToolDetail("custom_tool", "not-an-obj", nil); got != "" {
		t.Fatalf("ToolDetail(non-obj) = %q, want empty", got)
	}
}

func TestBashOutputExport(t *testing.T) {
	if got := BashOutputExport("plain text"); got != "" {
		t.Fatalf("BashOutputExport(plain) = %q, want empty", got)
	}
	in := "<bash-stdout>\x1b[32mok\x1b[0m\n</bash-stdout><bash-stderr>warn</bash-stderr><bash-exit-code>2</bash-exit-code>"
	want := "```\nok\nwarn\nexit code 2\n```"
	if got := BashOutputExport(in); got != want {
		t.Fatalf("BashOutputExport = %q, want %q", got, want)
	}
}

func TestReadJSONLSubagentChunkHandlesPartialAndOversizedLines(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "sub.jsonl")
	content := "{\"a\":1}\n{\"b\":2}\n{\"partial\":true"
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	r1, err := ReadJSONLSubagentChunk(path, 0, 0, 12)
	if err != nil {
		t.Fatal(err)
	}
	if string(r1.Data) != "{\"a\":1}\n" || !r1.Full {
		t.Fatalf("r1 = %+v (data=%q)", r1, r1.Data)
	}
	r2, err := ReadJSONLSubagentChunk(path, r1.NextOffset, r1.Line+1, 64)
	if err != nil {
		t.Fatal(err)
	}
	if string(r2.Data) != "{\"b\":2}\n" || r2.Full {
		t.Fatalf("r2 = %+v (data=%q)", r2, r2.Data)
	}

	// 单行超过 chunk 时整行跳过并推进 NextOffset / Line。
	bigPath := filepath.Join(dir, "big.jsonl")
	bigLine := strings.Repeat("x", 40) + "\n"
	if err := os.WriteFile(bigPath, []byte(bigLine+"{\"ok\":1}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	rBig, err := ReadJSONLSubagentChunk(bigPath, 0, 0, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(rBig.Data) != 0 || rBig.NextOffset != int64(len(bigLine)) || rBig.Line != 1 {
		t.Fatalf("rBig = %+v, want empty data, NextOffset=%d, Line=1", rBig, len(bigLine))
	}
	rNext, err := ReadJSONLSubagentChunk(bigPath, rBig.NextOffset, rBig.Line, 32)
	if err != nil {
		t.Fatal(err)
	}
	if string(rNext.Data) != "{\"ok\":1}\n" {
		t.Fatalf("rNext.Data = %q, want {\"ok\":1}\\n", rNext.Data)
	}
}

func TestNeutralConstantsAndTypes(t *testing.T) {
	if LiteBytes != 64*1024 {
		t.Fatalf("LiteBytes = %d, want %d", LiteBytes, 64*1024)
	}
	if ImagePreview == "" {
		t.Fatal("ImagePreview should not be empty")
	}
	_ = ExportBlock{Kind: "text", Text: "hi"}
	_ = ReplyMark{Size: 1, At: 2}
	_ = Summary{ID: "s1"}
	_ = UsageBucket{Model: "m1", Speed: "fast"}
	_ = ModelSwitch{At: 1, Name: "n"}
}
