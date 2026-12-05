package main

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/helper/agystore"
	"github.com/dzshzx/Zeta/helper/core"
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

// 会话记录上的事按记录所属的工具做（openRecord 打开的记录对象）：同一个入口，agy 的记录走 agy 的存储，Claude Code 的读 jsonl。
func TestRecordMethodsFollowTheRecord(t *testing.T) {
	e := testEnv(t)
	agyRecord := seedAgySession(t, e)
	claudeRecord := filepath.Join(e.root, "-demo", claudeID+".jsonl")
	writeLines(t, claudeRecord,
		`{"type":"user","cwd":"/workspace/demo","message":{"content":"Claude 问题"}}`,
		`{"type":"custom-title","customTitle":"Claude 标题"}`,
	)

	for _, c := range []struct {
		path string
		want bool
	}{
		{agyRecord, true},
		{claudeRecord, true},
		// 样子是 agy 的记录，但不在这台主机的 agy 目录里
		{agystore.TranscriptPath(filepath.Join(t.TempDir(), "antigravity-cli"), agyParentID), false},
		{filepath.Join(t.TempDir(), claudeID+".jsonl"), false},
	} {
		if got := e.insideRoot(c.path); got != c.want {
			t.Errorf("insideRoot(%s) = %v，应为 %v", c.path, got, c.want)
		}
	}

	if got := sessionIDOfPath(agyRecord); got != agyParentID {
		t.Errorf("agy 记录的会话号是 %q", got)
	}
	if got := sessionIDOfPath(claudeRecord); got != claudeID {
		t.Errorf("Claude Code 记录的会话号是 %q", got)
	}

	if got := sessionTitle(agyRecord); got != "登录修复" {
		t.Errorf("agy 记录的标题是 %q", got)
	}
	if got := sessionTitle(claudeRecord); got != "Claude 标题" {
		t.Errorf("Claude Code 记录的标题是 %q", got)
	}

	// 元数据标记：Claude Code 的记录没有记录之外的东西；agy 改了批注（改名）标记就变
	if got := recordMetaStamp(claudeRecord, map[string]map[string]string{}); got != "" {
		t.Errorf("Claude Code 记录的元数据标记应为空：%q", got)
	}
	before := recordMetaStamp(agyRecord, map[string]map[string]string{})
	if _, err := renameSession(agyRecord, "新标题"); err != nil {
		t.Fatal(err)
	}
	if after := recordMetaStamp(agyRecord, map[string]map[string]string{}); after == "" || after == before {
		t.Errorf("agy 改名后元数据标记应变：%q → %q", before, after)
	}

	// 子代理用量：agy 按子会话的 token 数算
	ev := newSubagentUsages(e, agyRecord).event("call-sub-1")
	if ev == nil || !strings.Contains(fmt.Sprint(ev.Models), "gemini-4-flash") {
		t.Errorf("agy 子代理用量不对：%+v", ev)
	}
	if ev := newSubagentUsages(e, claudeRecord).event("call-sub-1"); ev != nil {
		t.Errorf("Claude Code 记录没有子代理，不该有用量：%v", ev)
	}

	// 取图：agy 的位置从 agy 的存储里取
	png := "\x89PNG\r\n\x1a\n" + strings.Repeat("\x00", 16)
	agystore.SaveUserImages(e.agy, agyParentID, 0, []agystore.ImageInput{{MediaType: "image/png",
		Data: base64.StdEncoding.EncodeToString([]byte(png))}})
	saved := agystore.ReadUserImages(e.agy, agyParentID)
	if len(saved) != 1 {
		t.Fatalf("存图没存上：%v", saved)
	}
	img, err := sessionImage(agyRecord, "agy:"+saved[0].File)
	if err != nil || img.MediaType != "image/png" || img.Data != base64.StdEncoding.EncodeToString([]byte(png)) {
		t.Errorf("agy 取图不对：%v %v", img.MediaType, err)
	}
	if _, err := sessionImage(claudeRecord, "agy:"+saved[0].File); err == nil {
		t.Error("Claude Code 的记录不该认 agy 的图片位置")
	}
}

// 别处的进程什么状态下能交给 Zeta：两种工具都是闲着、在等确认时交；看不出忙闲时 Claude Code（旧版）交，agy（读不到运行态）不交。
func TestHandsOverByHarness(t *testing.T) {
	for _, c := range []struct {
		status      string
		claude, agy bool
	}{
		{sessionproto.StatusIdle, true, true},
		{sessionproto.StatusWaiting, true, true},
		{sessionproto.StatusUnknown, true, false},
		{sessionproto.StatusBusy, false, false},
		{sessionproto.StatusShell, false, false},
		{sessionproto.StatusStuck, false, false},
		{"", false, false},
	} {
		if got := harnessFor(sessionproto.HarnessClaude).handsOver(c.status); got != c.claude {
			t.Errorf("Claude Code %q：%v，应为 %v", c.status, got, c.claude)
		}
		if got := harnessFor(sessionproto.HarnessAgy).handsOver(c.status); got != c.agy {
			t.Errorf("agy %q：%v，应为 %v", c.status, got, c.agy)
		}
	}
	// 登记里没写工具的是 Claude Code
	if !harnessFor("").handsOver(sessionproto.StatusUnknown) {
		t.Error("没写工具的登记应按 Claude Code 判断")
	}
}

// 删会话：agy 的会话只剩它自己存储里的数据、没有会话记录文件时，照 agy 的做法删掉；Claude Code 没有这种数据。
func TestDeleteSessionWithoutRecord(t *testing.T) {
	e := testEnv(t)
	fakeTmux(t, true, func([]string) (string, error) { return "", nil })
	convFile := filepath.Join(e.agy, "conversations", agyParentID+".pb")
	writeFile(t, convFile, "pb")
	c := startSessions(t, e)
	deleted := asObj(c.ok("sessions.delete", `"session":"`+agyParentID+`"`))
	if d := asList(deleted["deleted"]); len(d) != 1 || asObj(d[0])["file"] != agystore.TranscriptPath(e.agy, agyParentID) {
		t.Fatalf("删除：%v", deleted)
	}
	if lexists(convFile) {
		t.Error("agy 的会话数据还在")
	}
	if _, ok, err := harnessFor(sessionproto.HarnessClaude).deleteUnrecorded(e, claudeID); ok || err != nil {
		t.Errorf("Claude Code 不该有只在自己存储里的会话数据：%v %v", ok, err)
	}
}

// system.harnesses 经核心的处理器答每种工具的描述，默认工具在最前；描述里的能力和核心给对话的部件对得上。
func TestSystemHarnesses(t *testing.T) {
	e := testEnv(t)
	got, err := oneShotHandler{e}.Request(nil, core.Request{Method: "system.harnesses", Raw: []byte(`{}`)})
	if err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	var r sessionproto.HarnessesReply
	if err := json.Unmarshal(b, &r); err != nil {
		t.Fatal(err)
	}
	if len(r.Harnesses) != len(harnessdef.All) || r.Harnesses[0].Name != harnessdef.Default.Name() {
		t.Fatalf("下发的工具：%s", b)
	}
	for _, info := range r.Harnesses {
		h := harnessFor(info.Name)
		if !reflect.DeepEqual(info, h.Info()) {
			t.Errorf("%s 下发的和描述不一样", info.Name)
		}
		parts := h.conversation(e, func() {})
		if (parts.QueryQuota != nil) != info.Caps.InProcessQuota {
			t.Errorf("%s 的进程内查额度：描述 %v，部件 %v", info.Name, info.Caps.InProcessQuota, parts.QueryQuota != nil)
		}
	}
}
