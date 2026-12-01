package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/dzshzx/Zeta/helper/harnessdef"
	"github.com/dzshzx/Zeta/helper/sessionproto"
)

// 按名字、会话记录、会话号、命令行认出是哪种工具：认不出别的就是默认工具 Claude Code。
func TestHarnessPicking(t *testing.T) {
	for _, d := range harnessdef.All {
		if got := harnessOf(d); got.Name() != d.Name() {
			t.Errorf("%s 没有自己的实现（拿到的是 %s 的）", d.Name(), got.Name())
		}
	}
	for in, want := range map[string]string{"": "claude", "claude": "claude", "agy": "agy", " AGY ": "agy", "other": "claude"} {
		if got := harnessFor(in).Name(); got != want {
			t.Errorf("harnessFor(%q) = %s，应为 %s", in, got, want)
		}
	}

	home := t.TempDir()
	e := newEnvAt(home, "zeta")
	agyID := "44444444-4444-4444-4444-444444444444"
	agyRecord := filepath.Join(e.agy, "brain", agyID, ".system_generated", "logs", "transcript.jsonl")
	claudeRecord := filepath.Join(e.root, "-w", "55555555-5555-5555-5555-555555555555.jsonl")
	if got := recordHarness(agyRecord).Name(); got != sessionproto.HarnessAgy {
		t.Errorf("agy 的记录认成了 %s", got)
	}
	if got := recordHarness(claudeRecord).Name(); got != sessionproto.HarnessClaude {
		t.Errorf("Claude Code 的记录认成了 %s", got)
	}

	if got := sessionHarness(e, agyID).Name(); got != sessionproto.HarnessClaude {
		t.Errorf("还没有 agy 数据的会话号认成了 %s", got)
	}
	convFile := filepath.Join(e.agy, "conversations", agyID+".pb")
	if err := os.MkdirAll(filepath.Dir(convFile), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(convFile, []byte("pb"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := sessionHarness(e, agyID).Name(); got != sessionproto.HarnessAgy {
		t.Errorf("有 agy 数据的会话号认成了 %s", got)
	}
	if got := deskHarness(e, agyID, claudeRecord).Name(); got != sessionproto.HarnessClaude {
		t.Errorf("有记录时应按记录认，认成了 %s", got)
	}
	if got := deskHarness(e, "", agyRecord).Name(); got != sessionproto.HarnessAgy {
		t.Errorf("只给 agy 的记录时认成了 %s", got)
	}
	// 打开对话：记录路径认不出是哪个工具（不规范）时再按会话号认；认得出时照记录
	if got := openHarness(e, agyID, "/somewhere/else/transcript.jsonl").Name(); got != sessionproto.HarnessAgy {
		t.Errorf("记录路径不规范的 agy 会话打开时认成了 %s", got)
	}
	if got := openHarness(e, "", "/somewhere/else/transcript.jsonl").Name(); got != sessionproto.HarnessClaude {
		t.Errorf("没有会话号、记录认不出时认成了 %s", got)
	}
	if got := openHarness(e, agyID, agyRecord).Name(); got != sessionproto.HarnessAgy {
		t.Errorf("agy 的记录打开时认成了 %s", got)
	}

	argv := func(args ...string) [][]byte {
		var out [][]byte
		for _, a := range args {
			out = append(out, []byte(a))
		}
		return out
	}
	for _, c := range []struct {
		argv []string
		want string
	}{
		{[]string{"/usr/bin/claude", "-p"}, sessionproto.HarnessClaude},
		{[]string{"zeta-helper", "agy-bridge"}, sessionproto.HarnessAgy},
		{[]string{"sleep", "10"}, ""},
	} {
		got := ""
		for _, h := range harnesses {
			if h.ownsProcess(argv(c.argv...)) {
				got = h.Name()
				break
			}
		}
		if got != c.want {
			t.Errorf("命令行 %v 认成了 %q，应为 %q", c.argv, got, c.want)
		}
	}
}

// 归档、置顶：agy 的会话记在 agy 自己的批注里，Claude Code 的记进 Zeta 的标记文件；同一次里两种都有时各记各的。
func TestMarkEachSplitsByHarness(t *testing.T) {
	home := t.TempDir()
	e := newEnvAt(home, "zeta")
	agyID := "66666666-6666-6666-6666-666666666666"
	claudeID := "77777777-7777-7777-7777-777777777777"
	convFile := filepath.Join(e.agy, "conversations", agyID+".pb")
	if err := os.MkdirAll(filepath.Dir(convFile), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(convFile, []byte("pb"), 0o644); err != nil {
		t.Fatal(err)
	}
	record := filepath.Join(e.root, "-w", claudeID+".jsonl")
	if err := os.MkdirAll(filepath.Dir(record), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(record, []byte(`{"type":"user","message":{"role":"user","content":"hi"}}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := pinSessions(e, []string{agyID, claudeID}, true); err != nil {
		t.Fatal(err)
	}
	if done, err := (agyHarness{}).mark(e, agyID, markPinned, true); err != nil || !done {
		t.Fatalf("agy 的会话应记在批注里：%v %v", done, err)
	}
	local := readMarkLines(e.pinned)
	if _, ok := local[claudeID]; !ok {
		t.Errorf("Claude Code 的会话没记进标记文件：%v", local)
	}
	if _, ok := local[agyID]; ok {
		t.Errorf("agy 的会话不该记进标记文件：%v", local)
	}
}
