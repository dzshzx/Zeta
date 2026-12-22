package agybridge

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/helper/agystore"
	"github.com/dzshzx/Zeta/helper/bridgekit"
	"github.com/dzshzx/Zeta/helper/bridgeproto"
	"github.com/dzshzx/Zeta/helper/internal/fsutil"
)

func pngBytes(tail string) []byte { return append([]byte("\x89PNG\r\n\x1a\n"), tail...) }

func toolResultImages(t *testing.T, ev map[string]any, callID string) (text string, refs []string) {
	t.Helper()
	if busEvKind(ev) != bridgeproto.KindToolResult {
		return "", nil
	}
	p := busEvPayload(ev)
	if p["tool_call_id"] != callID {
		return "", nil
	}
	text, _ = p["text"].(string)
	blocks, _ := p["content"].([]any)
	for _, r := range blocks {
		b, _ := r.(map[string]any)
		if b["type"] == "image" {
			if data, _ := b["data"].(string); data != "" {
				t.Fatalf("落盘的图不该整张随结果带着：%v", b)
			}
			ref, _ := b["ref"].(string)
			refs = append(refs, ref)
		}
	}
	return text, refs
}

func mediaLine(media string, step int, file string) string {
	return fmt.Sprintf(`{"step_index":%d,"source":"MODEL","type":"GENERIC","status":"DONE","content":"Showing binary file of type image/png","media":[{"mime_type":"image/png","uri":"file://%s"}]}`,
		step, filepath.ToSlash(filepath.Join(media, file)))
}

func isToolResultFor(callID string) func(map[string]any) bool {
	return func(ev map[string]any) bool {
		return busEvKind(ev) == bridgeproto.KindToolResult && busEvPayload(ev)["tool_call_id"] == callID
	}
}

func TestToolMediaStopsWaitingForUnclaimedFiles(t *testing.T) {
	var m toolMedia
	m.baseline([]string{"old.png"}, 0, fsutil.FileStat{}, false)
	if m.arrived([]string{"old.png"}) {
		t.Fatal("开工前就在的文件不算新落盘")
	}
	files := []string{"old.png", "a.png", "b.png"}
	if !m.arrived(files) {
		t.Fatal("新落盘的文件应当触发查找")
	}
	for i := 1; i < mediaLookupTries; i++ {
		m.rechecked()
		if !m.arrived(files) {
			t.Fatalf("才复查了 %d 次，应当还在等", i)
		}
	}
	m.rechecked()
	if m.arrived(files) {
		t.Fatal("复查够次数后不该再为这两个文件查找")
	}
}

func TestToolMediaAwaitsOnlyRecentCalls(t *testing.T) {
	var m toolMedia
	for i := range mediaAwaitingMax + 3 {
		m.await(fmt.Sprintf("call-%d", i), &trackedTool{name: "read_file"}, false)
	}
	if len(m.awaiting) != mediaAwaitingMax || m.awaiting[0].callID != "call-3" {
		t.Fatalf("记着 %d 次，最早的是 %s；应是最近 %d 次、从 call-3 起", len(m.awaiting), m.awaiting[0].callID, mediaAwaitingMax)
	}
}

type mediaRig struct {
	t          *testing.T
	h          *inProcBridge
	agyDir     string
	media      string
	transcript string
	lines      []string
	full       []string
	timers     *fakeTimerController
}

const binaryImageText = "Showing binary file of type image/png"

func newMediaRig(t *testing.T) *mediaRig {
	t.Helper()
	h := startInProcBridge(t, testSwarmCoordSID)
	agyDir := agystore.Dir(h.b.home)
	transcript := agystore.TranscriptPath(agyDir, testSwarmCoordSID)
	r := &mediaRig{t: t, h: h, agyDir: agyDir, transcript: transcript, media: filepath.Join(filepath.Dir(transcript), "media"),
		timers: newFakeTimerController(timerMediaRecheck)}
	if err := os.MkdirAll(r.media, 0o755); err != nil {
		t.Fatal(err)
	}
	h.b.RunOnLoop(func() {
		h.b.agyDir = agyDir
		h.b.afterFunc = r.timers.afterFunc
	})
	r.baseline()
	return r
}

func (r *mediaRig) baseline() {
	r.h.b.RunOnLoop(func() {
		r.h.b.media.baseline(
			agystore.MediaFiles(r.agyDir, testSwarmCoordSID),
			agystore.MaxTranscriptStepIndex(r.agyDir, testSwarmCoordSID)+1,
			fsutil.StatFile(r.transcript),
			true,
		)
	})
}

func (r *mediaRig) recheck() {
	r.t.Helper()
	for !r.timers.waitArmed(r.t).fire() {
	}
}

func (r *mediaRig) write(path string, lines []string) {
	r.t.Helper()
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		r.t.Fatal(err)
	}
}

func (r *mediaRig) record(lines ...string) {
	r.t.Helper()
	r.lines = append(r.lines, lines...)
	r.write(r.transcript, r.lines)
}

func (r *mediaRig) recordFull(lines ...string) {
	r.t.Helper()
	r.full = append(r.full, lines...)
	r.write(filepath.Join(filepath.Dir(r.transcript), "transcript_full.jsonl"), r.full)
}

func (r *mediaRig) image(file, tail string) {
	r.t.Helper()
	if err := os.WriteFile(filepath.Join(r.media, file), pngBytes(tail), 0o644); err != nil {
		r.t.Fatal(err)
	}
}

func plannerLine(step int, paths ...string) string {
	calls := make([]string, len(paths))
	for i, p := range paths {
		calls[i] = fmt.Sprintf(`{"name":"read_file","args":{"Path":"\"%s\""}}`, p)
	}
	return fmt.Sprintf(`{"step_index":%d,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","tool_calls":[%s]}`, step, strings.Join(calls, ","))
}

// truncatedPlannerLine 同 plannerLine，但记录里的入参被截断了，没法和调用比。
func truncatedPlannerLine(step int, path string) string {
	return fmt.Sprintf(`{"step_index":%d,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","truncated_fields":["tool_calls"],"tool_calls":[{"name":"read_file","args":{"Path":"\"%s"}}]}`, step, path[:len(path)/2])
}

func textLine(step int, text string) string {
	return fmt.Sprintf(`{"step_index":%d,"source":"MODEL","type":"GENERIC","status":"DONE","content":"%s"}`, step, text)
}

// land 让 agy 把读 path 得到的图写入磁盘：图文件 file，和发起调用（第 planner 步）、带图结果（下一步）两行记录。
func (r *mediaRig) land(planner int, path, file, tail string) {
	r.t.Helper()
	r.image(file, tail)
	r.record(plannerLine(planner, path), mediaLine(r.media, planner+1, file))
}

func (r *mediaRig) update(id, path string, fields map[string]any) {
	u := map[string]any{"toolCallId": id, "name": "read_file", "kind": "read", "rawInput": map[string]any{"Path": path}}
	for k, v := range fields {
		u[k] = v
	}
	r.h.sendACP(acpUpdateMsg(testSwarmCoordSID, u))
}

func (r *mediaRig) start(id, path string) {
	r.update(id, path, map[string]any{"sessionUpdate": "tool_call", "status": "in_progress"})
}

func (r *mediaRig) complete(id, path, output string) (text string, refs []string) {
	r.t.Helper()
	r.update(id, path, map[string]any{"sessionUpdate": "tool_call_update", "status": "completed", "rawOutput": output,
		"content": []any{map[string]any{"type": "content", "content": map[string]any{"type": "text", "text": output}}}})
	return toolResultImages(r.t, r.h.waitOut("工具 "+id+" 的结果", isToolResultFor(id)), id)
}

func (r *mediaRig) read(id, path, output string) []string {
	r.t.Helper()
	r.start(id, path)
	_, refs := r.complete(id, path, output)
	return refs
}

func (r *mediaRig) resent(id, wantFile string) {
	r.t.Helper()
	text, refs := toolResultImages(r.t, r.h.waitOut("工具 "+id+" 补发的结果", isToolResultFor(id)), id)
	if want := agystore.MediaImagePrefix + wantFile; text != binaryImageText || !slices.Equal(refs, []string{want}) {
		r.t.Fatalf("%s 补发的结果：文字 %q，图 %q；应是原来的文字加 %q", id, text, refs, want)
	}
}

// prompt 发一条用户消息开始一轮，返回桥发给 agy 的 session/prompt。
func (r *mediaRig) prompt(uuid string) bridgekit.RPCMessage {
	r.t.Helper()
	r.h.sendStdin(busUserText(uuid, "看图"))
	return r.h.waitACP("session/prompt", func(m bridgekit.RPCMessage) bool { return m.Method == "session/prompt" })
}

// endTurn 让 agy 结束 prompt 那一轮。
func (r *mediaRig) endTurn(prompt bridgekit.RPCMessage) {
	r.h.sendACP(map[string]any{"jsonrpc": "2.0", "id": prompt.ID, "result": map[string]any{"stopReason": "end_turn"}})
}

func (r *mediaRig) waitResult() {
	r.t.Helper()
	r.h.waitOut("这一轮的结果", func(ev map[string]any) bool { return busEvKind(ev) == bridgeproto.KindTurnResult })
}

// agy 的 ACP 在 read_file 读图片时只推一句文字，图存在会话的 logs/media 里：桥看新写入的文件属于记录里哪次调用，把图的位置补进
// 那次调用的结果。图和记录行在「工具完成」的通知之前已经写入磁盘时，第一份结果就带着图。两个并行的 read_file 各拿到自己的那张
// （完成的先后和写入磁盘的先后相反），接着用的旧会话里以前的图不会配给新的调用。
func TestToolImagesFilledFromDisk(t *testing.T) {
	r := newMediaRig(t)
	r.land(1, "/w/old.png", "step_2_media_0.png", "old")
	r.baseline()

	r.start("call-a", "/w/a.png")
	r.start("call-b", "/w/b.png")
	r.start("call-c", "/w/notes.txt")
	// agy 写入磁盘：两张图和各自的记录行；读文字文件的那一步没有图
	r.image("step_4_media_0.png", "A")
	r.image("step_5_media_0.png", "B")
	r.record(plannerLine(3, "/w/a.png", "/w/b.png", "/w/notes.txt"),
		mediaLine(r.media, 4, "step_4_media_0.png"), mediaLine(r.media, 5, "step_5_media_0.png"), textLine(6, "hello"))

	for _, c := range []struct{ id, path, want string }{{"call-b", "/w/b.png", "B"}, {"call-a", "/w/a.png", "A"}} {
		text, refs := r.complete(c.id, c.path, binaryImageText)
		if text != binaryImageText || len(refs) != 1 {
			t.Fatalf("%s：文字 %q，图 %q；应带上自己的那张图的位置", c.id, text, refs)
		}
		_, data, err := agystore.ReadSessionImage(r.agyDir, testSwarmCoordSID, refs[0])
		if raw, _ := base64.StdEncoding.DecodeString(data); err != nil || string(raw) != string(pngBytes(c.want)) {
			t.Fatalf("%s：按位置 %q 取图 err=%v，取到 %q", c.id, refs[0], err, raw)
		}
	}
	if text, refs := r.complete("call-c", "/w/notes.txt", "hello"); text != "hello" || len(refs) != 0 {
		t.Fatalf("读文字文件的结果不该带图：文字 %q，图 %d 张", text, len(refs))
	}
}

// agy 发「工具完成」的通知和把图、记录行写到盘上没有固定的先后（1.5.21 实测前后只差几毫秒，两种顺序都有）。
// 通知先到时结果先不带图发出，图和记录行写入磁盘后桥把带图的结果再发一遍；一轮结束前才写入的，结束时补上。
// 补图只认这次新写入的文件：再读同一个路径的调用，自己的图还没写入磁盘时不会拿到上一次的那张。
func TestToolImageLandingAfterCompletionIsSentLater(t *testing.T) {
	r := newMediaRig(t)
	prompt := r.prompt("u-img")

	if refs := r.read("call-a", "/w/shot.png", binaryImageText); len(refs) != 0 {
		t.Fatalf("图还没落盘，结果不该带图：%q", refs)
	}
	r.land(1, "/w/shot.png", "step_2_media_0.png", "A")
	r.recheck()
	r.resent("call-a", "step_2_media_0.png")

	if refs := r.read("call-b", "/w/shot.png", binaryImageText); len(refs) != 0 {
		t.Fatalf("第二次读的图还没落盘，不该拿到上一次的图：%q", refs)
	}
	r.land(3, "/w/shot.png", "step_4_media_0.png", "B")
	r.endTurn(prompt)
	r.resent("call-b", "step_4_media_0.png")
	r.waitResult()
}

func TestToolImageLandingAfterTheTurnIsNotGivenToTheNextTurn(t *testing.T) {
	r := newMediaRig(t)
	first := r.prompt("u-1")
	if refs := r.read("call-a", "/w/shot.png", binaryImageText); len(refs) != 0 {
		t.Fatalf("图还没落盘，结果不该带图：%q", refs)
	}
	r.endTurn(first)
	r.waitResult()
	r.land(1, "/w/shot.png", "step_2_media_0.png", "A")

	second := r.prompt("u-2")
	if refs := r.read("call-b", "/w/shot.png", binaryImageText); len(refs) != 0 {
		t.Fatalf("上一轮结束后才落盘的图不该配给这一轮的调用：%q", refs)
	}
	r.land(3, "/w/shot.png", "step_4_media_0.png", "B")
	r.recheck()
	r.resent("call-b", "step_4_media_0.png")
	r.endTurn(second)
	r.waitResult()
}

// 记录里那次调用的入参被截断时，照完整的那份记录补全了再比：图配给读这个路径的那次调用，不看谁最近完成。
func TestToolImageWithTruncatedInputIsMatchedByTheFullRecord(t *testing.T) {
	r := newMediaRig(t)
	prompt := r.prompt("u-img")
	if refs := r.read("call-img", "/w/shot.png", binaryImageText); len(refs) != 0 {
		t.Fatalf("图还没落盘，结果不该带图：%q", refs)
	}
	if refs := r.read("call-other", "/w/other.png", binaryImageText); len(refs) != 0 {
		t.Fatalf("图还没落盘，结果不该带图：%q", refs)
	}
	r.image("step_2_media_0.png", "A")
	r.recordFull(plannerLine(1, "/w/shot.png"))
	r.record(truncatedPlannerLine(1, "/w/shot.png"), mediaLine(r.media, 2, "step_2_media_0.png"))
	r.recheck()
	r.resent("call-img", "step_2_media_0.png")
	r.endTurn(prompt)
	r.waitResult()
}

// 入参被截断、完整的那份记录里也读不到时没法比：图配给最近完成的同名调用，不配给更早读别的文件的那次。
func TestToolImageWithUncomparableInputGoesToTheLatestCall(t *testing.T) {
	r := newMediaRig(t)
	prompt := r.prompt("u-img")
	if refs := r.read("call-text", "/w/notes.txt", "hello"); len(refs) != 0 {
		t.Fatalf("读文字文件的结果不该带图：%q", refs)
	}
	r.record(plannerLine(1, "/w/notes.txt"), textLine(2, "hello"))
	if refs := r.read("call-img", "/w/shot.png", binaryImageText); len(refs) != 0 {
		t.Fatalf("图还没落盘，结果不该带图：%q", refs)
	}
	r.image("step_4_media_0.png", "A")
	r.record(truncatedPlannerLine(3, "/w/shot.png"), mediaLine(r.media, 4, "step_4_media_0.png"))
	r.recheck()
	r.resent("call-img", "step_4_media_0.png")
	r.endTurn(prompt)
	r.waitResult()
}

func TestToolMediaKeepsAwaitingCallsWithoutBaseline(t *testing.T) {
	var m toolMedia
	m.await("call-a", &trackedTool{name: "read_file"}, false)
	if !m.arrived([]string{"a.png"}) || len(m.awaiting) != 1 {
		t.Fatalf("新落盘的文件应当等着配调用，记下的调用应当还在：等着 %d 次", len(m.awaiting))
	}
}

func TestToolMediaExpiresExpectedImageAndPrunesClaimedSteps(t *testing.T) {
	var m toolMedia
	m.await("call-doc", &trackedTool{name: "read_file"}, true)
	for i := 1; i < mediaLookupTries; i++ {
		m.rechecked()
		if !m.hasExpectedImage(false) {
			t.Fatalf("才复查 %d 次，expectsImage 不应提前过期", i)
		}
	}
	m.rechecked()
	if m.hasExpectedImage(false) {
		t.Fatal("复查达到上限后定期扫描应停止 expectsImage 轮询")
	}
	if !m.hasExpectedImage(true) {
		t.Fatal("轮末强制收尾仍应能为已过期的 expectsImage 调用兜底扫描")
	}
	m.awaiting[0].tries = 0
	m.awaiting[0].offloadUnready = true
	if m.hasExpectedImage(false) {
		t.Fatal("未就绪 offload 调用在非 force 扫描时不应触发步骤扫描")
	}
	if !m.hasExpectedImage(true) {
		t.Fatal("轮末 force=true 应放开未就绪 offload 调用的步骤扫描兜底")
	}

	m.claimed = map[int]bool{2: true, 5: true, 8: true}
	m.advanceMinStep(5)
	if m.claimed[2] || !m.claimed[5] || !m.claimed[8] {
		t.Fatalf("advanceMinStep(5) 应清理 <5 的旧步骤键：%v", m.claimed)
	}
}

// 验证轮内未认领步骤不泄漏给下一轮、expectsImage 过期后仍由 settleToolMedia 兜底、
// 复用哈希图片文件晚写完时不会锁死 scanStat、以及 NameOnly 并列时优先配给 expectsImage 调用。
func TestToolImageTempMediaEdgeCases(t *testing.T) {
	r := newMediaRig(t)
	tempDir := filepath.Join(r.agyDir, "brain", testSwarmCoordSID, ".tempmediaStorage")
	if err := os.MkdirAll(tempDir, 0o755); err != nil {
		t.Fatal(err)
	}
	const (
		file   = "media_edge1234.jpg"
		want   = agystore.TempMediaImagePrefix + file
		outTxt = "Showing binary file of type image/jpeg (MediaResolution=high)"
	)
	tempPath := filepath.Join(tempDir, file)
	tempLine := func(step int) string {
		return fmt.Sprintf(`{"step_index":%d,"source":"MODEL","type":"GENERIC","status":"DONE","content":%q,"media":[{"mime_type":"image/jpeg","uri":%q}]}`,
			step, outTxt, filepath.ToSlash(tempPath))
	}
	if err := os.WriteFile(tempPath, pngBytes("edge"), 0o644); err != nil {
		t.Fatal(err)
	}
	r.baseline()

	// 1) 轮内未认领的带图步骤（被 claimToolMedia 扫到但未匹配任何调用），不应在下一轮被误认领
	t1 := r.prompt("u-edge-1")
	r.record(plannerLine(1, "/w/unclaimed.jpg"), tempLine(2))
	if refs := r.read("call-other", "/w/other.jpg", outTxt); len(refs) != 0 {
		t.Fatalf("不同路径不应误认领 step 2：%q", refs)
	}
	r.endTurn(t1)
	r.waitResult()

	t2 := r.prompt("u-edge-2")
	if refs := r.read("call-turn2", "/w/unclaimed.jpg", outTxt); len(refs) != 0 {
		t.Fatalf("第 1 轮轮内未认领的步骤 2 不应泄漏给第 2 轮：%q", refs)
	}
	// 2) 3 次复查过期后，记录行在 endTurn 前才落盘，settleToolMedia 仍应兜底补发
	for range mediaLookupTries {
		r.recheck()
	}
	r.record(plannerLine(3, "/w/unclaimed.jpg"), tempLine(4))
	r.endTurn(t2)
	text, refs := toolResultImages(t, r.h.waitOut("call-turn2 轮末兜底补发", isToolResultFor("call-turn2")), "call-turn2")
	if text != outTxt || !slices.Equal(refs, []string{want}) {
		t.Fatalf("轮末兜底补发失败：text=%q refs=%q", text, refs)
	}
	r.waitResult()

	// 3) 复用哈希文件在记录落盘时暂为空/未写完，不锁死 scanStat，写完后下一次复查仍能配图
	t3 := r.prompt("u-edge-3")
	if err := os.WriteFile(tempPath, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	r.record(plannerLine(5, "/w/flushing.jpg"), tempLine(6))
	if refs := r.read("call-flush", "/w/flushing.jpg", outTxt); len(refs) != 0 {
		t.Fatalf("空文件不应被当作图片：%q", refs)
	}
	if err := os.WriteFile(tempPath, pngBytes("flushed"), 0o644); err != nil {
		t.Fatal(err)
	}
	r.recheck()
	text, refs = toolResultImages(t, r.h.waitOut("call-flush 补发", isToolResultFor("call-flush")), "call-flush")
	if text != outTxt || !slices.Equal(refs, []string{want}) {
		t.Fatalf("文件写完后复查补发失败：text=%q refs=%q", text, refs)
	}

	// 4) NameOnly 并列时，优先配给 expectsImage == true 的调用，而不是更晚完成的文本 read_file
	if refs := r.read("call-img-trunc", "/w/trunc_target.jpg", outTxt); len(refs) != 0 {
		t.Fatalf("记录未落盘不应带图：%q", refs)
	}
	if refs := r.read("call-txt-later", "/w/notes.txt", "hello"); len(refs) != 0 {
		t.Fatalf("文本调用不应带图：%q", refs)
	}
	r.record(truncatedPlannerLine(7, "/w/trunc_target.jpg"), tempLine(8))
	r.recheck()
	text, refs = toolResultImages(t, r.h.waitOut("call-img-trunc 优先配图", isToolResultFor("call-img-trunc")), "call-img-trunc")
	if text != outTxt || !slices.Equal(refs, []string{want}) {
		t.Fatalf("NameOnly 并列时应优先配给 expectsImage 调用：text=%q refs=%q", text, refs)
	}
	r.endTurn(t3)
	r.waitResult()

	// 5) 上一轮以错误收尾时也应清空 awaiting，确保下一轮 beginTurnToolMedia 正常推进 minStep
	t4 := r.prompt("u-edge-err")
	if refs := r.read("call-before-err", "/w/err_turn.jpg", outTxt); len(refs) != 0 {
		t.Fatalf("记录未落盘不应带图：%q", refs)
	}
	r.h.sendACP(map[string]any{"jsonrpc": "2.0", "id": t4.ID, "error": map[string]any{"code": -32000, "message": "boom"}})
	r.waitResult()
	r.record(plannerLine(9, "/w/err_turn.jpg"), tempLine(10))

	t5 := r.prompt("u-edge-after-err")
	if refs := r.read("call-after-err", "/w/err_turn.jpg", outTxt); len(refs) != 0 {
		t.Fatalf("错误轮之后落盘的旧步骤 10 不应配给新一轮：%q", refs)
	}
	r.endTurn(t5)
	r.waitResult()
}

// ACP 工具输出含 [Resource offloaded to .../.system_generated/steps/<N>/media_0.png] 时：
// 1) 落盘已就绪时首份结果直接带图并移除占位行（即便是纯占位行也不回退 rawOutput）；
// 2) 文件晚几毫秒才写完时先保原文发出，复查命中后清理占位行并补发带图结果。
func TestToolImageOffloadedStepMediaLiveAndDelayed(t *testing.T) {
	r := newMediaRig(t)
	step10Dir := filepath.Join(r.agyDir, "brain", testSwarmCoordSID, ".system_generated", "steps", "10")
	step12Dir := filepath.Join(r.agyDir, "brain", testSwarmCoordSID, ".system_generated", "steps", "12")
	if err := os.MkdirAll(step10Dir, 0o755); err != nil {
		t.Fatal(err)
	}
	shot10 := filepath.Join(step10Dir, "media_0.png")
	shot12 := filepath.Join(step12Dir, "media_0.png")
	if err := os.WriteFile(shot10, pngBytes("mcp-10"), 0o644); err != nil {
		t.Fatal(err)
	}

	prompt := r.prompt("u-offload")
	// 1) 纯占位行且文件已在盘上：首份结果无残余文本且直接带 agy-stepmedia:10/media_0.png
	onlyOffload := "[Resource offloaded to file://" + filepath.ToSlash(shot10) + "]"
	r.start("call-mcp-1", "/w/ignored")
	text, refs := r.complete("call-mcp-1", "/w/ignored", onlyOffload)
	if text != "" || !slices.Equal(refs, []string{agystore.StepMediaImagePrefix + "10/media_0.png"}) {
		t.Fatalf("即刻命中的纯 offload 结果：text=%q refs=%q", text, refs)
	}

	// 2) 文件尚未落盘：首份结果保留原文，写盘后复查清理占位行并补发
	delayedOut := "截图说明\n[Resource offloaded to file://" + filepath.ToSlash(shot12) + "]"
	r.start("call-mcp-2", "/w/ignored")
	text, refs = r.complete("call-mcp-2", "/w/ignored", delayedOut)
	if text != delayedOut || len(refs) != 0 {
		t.Fatalf("未落盘时应保留原文：text=%q refs=%q", text, refs)
	}
	if err := os.MkdirAll(step12Dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(shot12, pngBytes("mcp-12"), 0o644); err != nil {
		t.Fatal(err)
	}
	r.recheck()
	text, refs = toolResultImages(t, r.h.waitOut("call-mcp-2 offload 补发", isToolResultFor("call-mcp-2")), "call-mcp-2")
	if text != "截图说明" || !slices.Equal(refs, []string{agystore.StepMediaImagePrefix + "12/media_0.png"}) {
		t.Fatalf("延迟 offload 补发结果：text=%q refs=%q", text, refs)
	}
	r.endTurn(prompt)
	r.waitResult()
}

// agy 1.6.1+ 把 read_file 读到的图存到 brain/<sid>/.tempmediaStorage/（裸路径、按内容哈希命名），
// 且返回文字带 "(MediaResolution=high)"。同一张图在同一会话内多次读取或并行读取时复用同名文件，仍应各自配上图片；
// 上一轮结束后才落盘的 .tempmediaStorage 步骤也不能配给下一轮。
func TestToolImageTempMediaStorageAndHashReuse(t *testing.T) {
	r := newMediaRig(t)
	tempDir := filepath.Join(r.agyDir, "brain", testSwarmCoordSID, ".tempmediaStorage")
	if err := os.MkdirAll(tempDir, 0o755); err != nil {
		t.Fatal(err)
	}
	const (
		file   = "media_905b9053.jpg"
		want   = agystore.TempMediaImagePrefix + file
		outTxt = "Showing binary file of type image/jpeg (MediaResolution=high)"
	)
	tempLine := func(step int) string {
		return fmt.Sprintf(`{"step_index":%d,"source":"MODEL","type":"GENERIC","status":"DONE","content":%q,"media":[{"mime_type":"image/jpeg","uri":%q}]}`,
			step, outTxt, filepath.ToSlash(filepath.Join(tempDir, file)))
	}
	if err := os.WriteFile(filepath.Join(tempDir, file), pngBytes("hash-img"), 0o644); err != nil {
		t.Fatal(err)
	}

	// 第 1 轮：两次并行 read_file 读到内容相同的图（复用同一个 .tempmediaStorage 文件名）
	first := r.prompt("u-temp-1")
	r.start("call-a", "/w/a.jpg")
	r.start("call-b", "/w/b.jpg")
	r.record(plannerLine(1, "/w/a.jpg", "/w/b.jpg"), tempLine(2), tempLine(3))
	if _, refs := r.complete("call-b", "/w/b.jpg", outTxt); !slices.Equal(refs, []string{want}) {
		t.Fatalf("call-b 应带上 .tempmediaStorage 图：%q", refs)
	}
	if _, refs := r.complete("call-a", "/w/a.jpg", outTxt); !slices.Equal(refs, []string{want}) {
		t.Fatalf("call-a 复用同名文件也应带上 .tempmediaStorage 图：%q", refs)
	}
	// 同轮内再读一次相同图片，结果晚落盘后经复查补发
	if refs := r.read("call-c", "/w/a.jpg", outTxt); len(refs) != 0 {
		t.Fatalf("call-c 的记录还没落盘，不该复用已认领的步骤：%q", refs)
	}
	r.record(plannerLine(4, "/w/a.jpg"), tempLine(5))
	r.recheck()
	text, refs := toolResultImages(t, r.h.waitOut("call-c 补发的结果", isToolResultFor("call-c")), "call-c")
	if text != outTxt || !slices.Equal(refs, []string{want}) {
		t.Fatalf("call-c 补发结果：文字 %q，图 %q；应为 %q + %q", text, refs, outTxt, want)
	}
	r.endTurn(first)
	r.waitResult()

	// 上一轮结束后才补写出的步骤不能被下一轮认领
	r.record(plannerLine(6, "/w/a.jpg"), tempLine(7))
	second := r.prompt("u-temp-2")
	if refs := r.read("call-d", "/w/a.jpg", outTxt); len(refs) != 0 {
		t.Fatalf("上一轮结束后才落盘的步骤不该配给这一轮：%q", refs)
	}
	r.record(plannerLine(8, "/w/a.jpg"), tempLine(9))
	r.recheck()
	text, refs = toolResultImages(t, r.h.waitOut("call-d 补发的结果", isToolResultFor("call-d")), "call-d")
	if text != outTxt || !slices.Equal(refs, []string{want}) {
		t.Fatalf("call-d 补发结果：文字 %q，图 %q；应为 %q + %q", text, refs, outTxt, want)
	}
	r.endTurn(second)
	r.waitResult()

	_, data, err := agystore.ReadSessionImage(r.agyDir, testSwarmCoordSID, want)
	if raw, _ := base64.StdEncoding.DecodeString(data); err != nil || string(raw) != string(pngBytes("hash-img")) {
		t.Fatalf("按位置 %q 读取 .tempmediaStorage 图失败：err=%v raw=%q", want, err, raw)
	}
}

func TestToolImageMultiOffloadPartialReadyKeepsAwaiting(t *testing.T) {
	r := newMediaRig(t)
	step20Dir := filepath.Join(r.agyDir, "brain", testSwarmCoordSID, ".system_generated", "steps", "20")
	if err := os.MkdirAll(step20Dir, 0o755); err != nil {
		t.Fatal(err)
	}
	shot1 := filepath.Join(step20Dir, "media_0.png")
	shot2 := filepath.Join(step20Dir, "media_1.png")
	// 完成时只有第 1 张已落盘，第 2 张尚未写完
	if err := os.WriteFile(shot1, pngBytes("part-1"), 0o644); err != nil {
		t.Fatal(err)
	}

	prompt := r.prompt("u-multi-offload")
	out := "双图说明\n[Resource offloaded to file://" + filepath.ToSlash(shot1) + "]\n[Resource offloaded to file://" + filepath.ToSlash(shot2) + "]"
	r.start("call-multi-offload", "/w/ignored")
	text, refs := r.complete("call-multi-offload", "/w/ignored", out)
	wantRef1 := agystore.StepMediaImagePrefix + "20/media_0.png"
	wantRef2 := agystore.StepMediaImagePrefix + "20/media_1.png"
	if !slices.Equal(refs, []string{wantRef1}) || !strings.Contains(text, "media_1.png") {
		t.Fatalf("部分就绪首帧应带首图并保留未就绪占位行：text=%q refs=%q", text, refs)
	}

	// 校验 call 仍在 awaiting 中且已安排复查
	var stillAwaiting bool
	r.h.b.RunOnLoop(func() {
		stillAwaiting = r.h.b.media.isAwaiting("call-multi-offload")
	})
	if !stillAwaiting {
		t.Fatal("多图 offload 尚有未就绪图片时不应提前移出 awaiting")
	}

	// 第 2 张落盘并触发复查，应补发完整双图（无重复）且清干净占位行
	if err := os.WriteFile(shot2, pngBytes("part-2"), 0o644); err != nil {
		t.Fatal(err)
	}
	r.recheck()
	text, refs = toolResultImages(t, r.h.waitOut("双图补发", isToolResultFor("call-multi-offload")), "call-multi-offload")
	if text != "双图说明" || !slices.Equal(refs, []string{wantRef1, wantRef2}) {
		t.Fatalf("第二张落盘复查后结果异常：text=%q refs=%q", text, refs)
	}
	r.h.b.RunOnLoop(func() {
		stillAwaiting = r.h.b.media.isAwaiting("call-multi-offload")
	})
	if stillAwaiting {
		t.Fatal("全部 offload 图片就绪后应移出 awaiting")
	}

	r.endTurn(prompt)
	r.waitResult()
}

func TestToolImageUnreadyOffloadEvictsOnExpireAndForceSettleFallsBack(t *testing.T) {
	// 1. 持续未就绪的 offload 项达到 mediaLookupTries 后应从 awaiting 淘汰，不永久滞留
	t.Run("evicts_expired_offload_after_max_tries", func(t *testing.T) {
		var m toolMedia
		m.await("call-broken-offload", &trackedTool{
			name:  "mcp__phone__screenshot",
			texts: []string{"[Resource offloaded to file:///tmp/missing/media_0.png]"},
		}, true)
		for range mediaLookupTries - 1 {
			m.rechecked()
			if !m.isAwaiting("call-broken-offload") {
				t.Fatal("未达到上限前不应提前淘汰 offload 等待项")
			}
		}
		m.rechecked()
		if m.isAwaiting("call-broken-offload") {
			t.Fatal("达到 mediaLookupTries 后未就绪 offload 项应从 awaiting 淘汰")
		}
	})

	// 2. 轮末 settleToolMedia(force=true) 不应被 unreadyOffload 屏蔽，仍能经 FindMediaStepsAfter 兜底回填
	t.Run("force_settle_unblocks_transcript_fallback", func(t *testing.T) {
		r := newMediaRig(t)
		step25Dir := filepath.Join(r.agyDir, "brain", testSwarmCoordSID, ".system_generated", "steps", "25")
		missingShot := filepath.Join(step25Dir, "never_written.png")
		fallbackFile := "fallback.png"
		if err := os.WriteFile(filepath.Join(r.media, fallbackFile), pngBytes("fb"), 0o644); err != nil {
			t.Fatal(err)
		}
		prompt := r.prompt("u-force-settle")
		out := "图\n[Resource offloaded to file://" + filepath.ToSlash(missingShot) + "]"
		r.start("call-force", "/w/ignored")
		_, refs := r.complete("call-force", "/w/ignored", out)
		if len(refs) != 0 {
			t.Fatalf("未落盘时首帧不应有图：%v", refs)
		}
		// 写入 transcript.jsonl，使轮末 force=true 能通过 FindMediaStepsAfter 兜底回填 media 字段里的图
		r.record(
			`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","tool_calls":[{"id":"call-force","name":"read_file","args":{"Path":"/w/ignored"}}],"created_at":"2026-12-22T00:00:00Z"}`,
			fmt.Sprintf(`{"step_index":2,"source":"MODEL","type":"GENERIC","status":"DONE","tool_call_id":"call-force","content":%q,"media":[{"mime_type":"image/png","uri":"file://%s"}]}`,
				out, filepath.ToSlash(filepath.Join(r.media, fallbackFile))),
		)
		r.endTurn(prompt)
		_, refs = toolResultImages(t, r.h.waitOut("轮末 force 兜底补图", isToolResultFor("call-force")), "call-force")
		if !slices.Equal(refs, []string{agystore.MediaImagePrefix + fallbackFile}) {
			t.Fatalf("轮末 force=true 应放开 FindMediaStepsAfter 兜底回填，got=%v", refs)
		}
		r.waitResult()
	})

	// 3. D05: rawOutput 携带未就绪 offload 占位行而 tr.texts 为空时，fillToolImagesFromDisk 应回填 tr.texts 保持 offloadUnready
	t.Run("raw_output_only_unready_offload_preserves_texts_and_flag", func(t *testing.T) {
		r := newMediaRig(t)
		step30Dir := filepath.Join(r.agyDir, "brain", testSwarmCoordSID, ".system_generated", "steps", "30")
		missingShot := filepath.Join(step30Dir, "pending.png")
		out := "[Resource offloaded to file://" + filepath.ToSlash(missingShot) + "]"
		var stillUnready bool
		var gotTexts []string
		r.h.b.RunOnLoop(func() {
			// 先放一个其他 awaiting 调用，使 len(awaiting) > 1 触发 claimToolMediaExcept
			r.h.b.media.await("call-other", &trackedTool{name: "read_file"}, false)
			tr := &trackedTool{name: "mcp__phone__screenshot"}
			rawOut, _ := json.Marshal(out)
			r.h.b.fillToolImagesFromDisk("call-raw-offload", tr, rawOut)
			gotTexts = slices.Clone(tr.texts)
			for _, a := range r.h.b.media.awaiting {
				if a.callID == "call-raw-offload" {
					stillUnready = a.offloadUnready
				}
			}
		})
		if len(gotTexts) != 1 || gotTexts[0] != out {
			t.Fatalf("rawOutput-only 未就绪 offload 应写入 tr.texts：%q", gotTexts)
		}
		if !stillUnready {
			t.Fatal("rawOutput-only 未就绪 offload 的 offloadUnready 不应被 claimToolMedia 清空")
		}
	})

	// 4. D06(a,b): claimToolMediaExcept 跳过预扫时，认领 transcript 步骤仍复用 applyOffloadedImagesToTool 追加 refs 并置 textsCleaned=true
	t.Run("claim_step_applies_offloaded_images_and_marks_texts_cleaned", func(t *testing.T) {
		r := newMediaRig(t)
		step31Dir := filepath.Join(r.agyDir, "brain", testSwarmCoordSID, ".system_generated", "steps", "31")
		if err := os.MkdirAll(step31Dir, 0o755); err != nil {
			t.Fatal(err)
		}
		shot31 := filepath.Join(step31Dir, "shot_31.png")
		if err := os.WriteFile(shot31, pngBytes("shot-31"), 0o644); err != nil {
			t.Fatal(err)
		}
		fallbackFile := "fb31.png"
		if err := os.WriteFile(filepath.Join(r.media, fallbackFile), pngBytes("fb-31"), 0o644); err != nil {
			t.Fatal(err)
		}
		out := "[Resource offloaded to file://" + filepath.ToSlash(shot31) + "]"
		r.record(
			`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","tool_calls":[{"id":"call-step-offload","name":"read_file","args":{"Path":"/w/s31"}}],"created_at":"2026-12-22T00:00:00Z"}`,
			fmt.Sprintf(`{"step_index":2,"source":"MODEL","type":"GENERIC","status":"DONE","tool_call_id":"call-step-offload","content":%q,"media":[{"mime_type":"image/png","uri":"file://%s"}]}`,
				out, filepath.ToSlash(filepath.Join(r.media, fallbackFile))),
		)
		var tr *trackedTool
		r.h.b.RunOnLoop(func() {
			tr = &trackedTool{name: "read_file", texts: []string{out}}
			r.h.b.media.await("call-step-offload", tr, true)
			// 跳过前置 offload 预扫，直达 transcript 步骤认领分支验证 applyOffloadedImagesToTool
			r.h.b.claimToolMediaExcept(true, "call-step-offload")
		})
		if !tr.textsCleaned || len(tr.texts) != 0 {
			t.Fatalf("应清理纯占位行并设置 textsCleaned=true：cleaned=%v texts=%q", tr.textsCleaned, tr.texts)
		}
		wantStepRef := agystore.StepMediaImagePrefix + "31/shot_31.png"
		wantMediaRef := agystore.MediaImagePrefix + fallbackFile
		if !hasToolImage(tr.images, wantStepRef, "", "") || !hasToolImage(tr.images, wantMediaRef, "", "") {
			t.Fatalf("应同时包含 offload 截图 %q 与 media 截图 %q，实际=%+v", wantStepRef, wantMediaRef, tr.images)
		}
	})
}
