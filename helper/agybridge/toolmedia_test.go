package agybridge

import (
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/helper/agystore"
	"github.com/dzshzx/Zeta/helper/bridgekit"
)

// pngBytes 是一段按文件头认得出是 PNG 的数据，tail 让各张图互不相同。
func pngBytes(tail string) []byte { return append([]byte("\x89PNG\r\n\x1a\n"), tail...) }

// toolResultImages 是 ev 里工具 callID 的结果带的各张图的位置，和结果的文字。图只该带位置，带着数据的算错。
func toolResultImages(t *testing.T, ev map[string]any, callID string) (text string, refs []string) {
	t.Helper()
	msg, _ := ev["message"].(map[string]any)
	blocks, _ := msg["content"].([]any)
	for _, raw := range blocks {
		blk, _ := raw.(map[string]any)
		if blk["type"] != "tool_result" || blk["tool_use_id"] != callID {
			continue
		}
		if s, ok := blk["content"].(string); ok {
			return s, nil
		}
		inner, _ := blk["content"].([]any)
		for _, r := range inner {
			b, _ := r.(map[string]any)
			switch b["type"] {
			case "text":
				text, _ = b["text"].(string)
			case "image":
				if b["source"] != nil {
					t.Fatalf("落盘的图不该整张随结果带着：%v", b)
				}
				ref, _ := b["ref"].(string)
				refs = append(refs, ref)
			}
		}
	}
	return text, refs
}

// mediaLine 是会话记录里带图的一步工具结果：第 step 步，media 字段指向目录 media 下的 file。
func mediaLine(media string, step int, file string) string {
	return fmt.Sprintf(`{"step_index":%d,"source":"MODEL","type":"GENERIC","status":"DONE","content":"Showing binary file of type image/png","media":[{"mime_type":"image/png","uri":"file://%s"}]}`,
		step, filepath.ToSlash(filepath.Join(media, file)))
}

func isToolResultFor(callID string) func(map[string]any) bool {
	return func(ev map[string]any) bool {
		if ev["type"] != "user" {
			return false
		}
		msg, _ := ev["message"].(map[string]any)
		blocks, _ := msg["content"].([]any)
		for _, raw := range blocks {
			if blk, _ := raw.(map[string]any); blk["type"] == "tool_result" && blk["tool_use_id"] == callID {
				return true
			}
		}
		return false
	}
}

// 新写入的文件配不上调用时，定时复查够 mediaLookupTries 次就不再等：之后不再为它去读记录。
func TestToolMediaStopsWaitingForUnclaimedFiles(t *testing.T) {
	var m toolMedia
	m.baseline([]string{"old.png"})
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

// 等着图的调用只记最近 mediaAwaitingMax 次，再多时不再等最早的。
func TestToolMediaAwaitsOnlyRecentCalls(t *testing.T) {
	var m toolMedia
	for i := range mediaAwaitingMax + 3 {
		m.await(fmt.Sprintf("call-%d", i), &trackedTool{name: "read_file"})
	}
	if len(m.awaiting) != mediaAwaitingMax || m.awaiting[0].callID != "call-3" {
		t.Fatalf("记着 %d 次，最早的是 %s；应是最近 %d 次、从 call-3 起", len(m.awaiting), m.awaiting[0].callID, mediaAwaitingMax)
	}
}

// mediaRig 是一座开着图片复查的桥，连同它那个会话的 logs/media 目录和会话记录：测试决定图和记录行什么时候写入文件、复查什么时候到点。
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

// baseline 让桥把目录里现有的图都算作旧的（会话接上时做的那一步）。
func (r *mediaRig) baseline() {
	r.h.b.RunOnLoop(func() { r.h.b.media.baseline(agystore.MediaFiles(r.agyDir, testSwarmCoordSID)) })
}

// recheck 让排着的那次复查到点；没排着时算失败。撤掉了的不算排着。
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

// record 往会话记录末尾写几行。
func (r *mediaRig) record(lines ...string) {
	r.t.Helper()
	r.lines = append(r.lines, lines...)
	r.write(r.transcript, r.lines)
}

// recordFull 往完整的那份记录（transcript_full.jsonl）末尾写几行。
func (r *mediaRig) recordFull(lines ...string) {
	r.t.Helper()
	r.full = append(r.full, lines...)
	r.write(filepath.Join(filepath.Dir(r.transcript), "transcript_full.jsonl"), r.full)
}

// image 把一张图写进 logs/media。
func (r *mediaRig) image(file, tail string) {
	r.t.Helper()
	if err := os.WriteFile(filepath.Join(r.media, file), pngBytes(tail), 0o644); err != nil {
		r.t.Fatal(err)
	}
}

// plannerLine 是发起 read_file 的那一步，每个 path 一次调用。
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

// textLine 是不带图的一步工具结果。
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

// start 发一次 read_file 开始的通知。
func (r *mediaRig) start(id, path string) {
	r.update(id, path, map[string]any{"sessionUpdate": "tool_call", "status": "in_progress"})
}

// complete 发这次调用完成的通知，返回它第一份结果的文字和带的图的位置。
func (r *mediaRig) complete(id, path, output string) (text string, refs []string) {
	r.t.Helper()
	r.update(id, path, map[string]any{"sessionUpdate": "tool_call_update", "status": "completed", "rawOutput": output,
		"content": []any{map[string]any{"type": "content", "content": map[string]any{"type": "text", "text": output}}}})
	return toolResultImages(r.t, r.h.waitOut("工具 "+id+" 的结果", isToolResultFor(id)), id)
}

// read 发一次 read_file 的开始和完成，返回它第一份结果里带的图的位置。
func (r *mediaRig) read(id, path, output string) []string {
	r.t.Helper()
	r.start(id, path)
	_, refs := r.complete(id, path, output)
	return refs
}

// resent 等调用 id 补发的结果：原来的文字，加 logs/media 下 wantFile 那张图的位置。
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
	r.h.sendStdin(map[string]any{"type": "user", "uuid": uuid, "message": map[string]any{"content": "看图"}})
	return r.h.waitACP("session/prompt", func(m bridgekit.RPCMessage) bool { return m.Method == "session/prompt" })
}

// endTurn 让 agy 结束 prompt 那一轮。
func (r *mediaRig) endTurn(prompt bridgekit.RPCMessage) {
	r.h.sendACP(map[string]any{"jsonrpc": "2.0", "id": prompt.ID, "result": map[string]any{"stopReason": "end_turn"}})
}

func (r *mediaRig) waitResult() {
	r.t.Helper()
	r.h.waitOut("这一轮的结果", func(ev map[string]any) bool { return ev["type"] == "result" })
}

// agy 的 ACP 在 read_file 读图片时只推一句文字，图存在会话的 logs/media 里：桥看新写入的文件属于记录里哪次调用，把图的位置补进
// 那次调用的结果。图和记录行在「工具完成」的通知之前已经写入磁盘时，第一份结果就带着图。两个并行的 read_file 各拿到自己的那张
// （完成的先后和写入磁盘的先后相反），接着用的旧会话里以前的图不会配给新的调用。
func TestToolImagesFilledFromDisk(t *testing.T) {
	r := newMediaRig(t)
	// 会话接上时目录里已有的图算旧的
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
		// 位置和读历史时给的同一种写法，按位置取到的是这次调用写入磁盘的那张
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

	// 通知先到：这时盘上什么都没有，结果先不带图
	if refs := r.read("call-a", "/w/shot.png", binaryImageText); len(refs) != 0 {
		t.Fatalf("图还没落盘，结果不该带图：%q", refs)
	}
	r.land(1, "/w/shot.png", "step_2_media_0.png", "A")
	r.recheck()
	r.resent("call-a", "step_2_media_0.png")

	// 再读同一个路径：自己的图还没写入磁盘，上一次的那张不是新写入的，不能配给它
	if refs := r.read("call-b", "/w/shot.png", binaryImageText); len(refs) != 0 {
		t.Fatalf("第二次读的图还没落盘，不该拿到上一次的图：%q", refs)
	}
	// 一轮结束前才写入磁盘：没有再等到复查，结束时补上，排在这一轮的 result 前面
	r.land(3, "/w/shot.png", "step_4_media_0.png", "B")
	r.endTurn(prompt)
	r.resent("call-b", "step_4_media_0.png")
	r.waitResult()
}

// 一轮结束以后才写入磁盘的图不再补，也不留给下一轮：下一轮再读同一个路径的调用拿到的是它自己写入的那张。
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

// 还没打基线就有工具完成时，看目录这一步不把刚记下的调用忘掉。
func TestToolMediaKeepsAwaitingCallsWithoutBaseline(t *testing.T) {
	var m toolMedia
	m.await("call-a", &trackedTool{name: "read_file"})
	if !m.arrived([]string{"a.png"}) || len(m.awaiting) != 1 {
		t.Fatalf("新落盘的文件应当等着配调用，记下的调用应当还在：等着 %d 次", len(m.awaiting))
	}
}
