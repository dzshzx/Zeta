package agybridge

import (
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/agystore"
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

// agy 的 ACP 在 read_file 读图片时只推一句文字，图落在会话的 logs/media 里：工具完成时桥按调用把图补进结果。
// 两个并行的 read_file 各拿到自己的那张（完成的先后和落盘的先后相反），接着用的旧会话里以前的图不会配给新的调用。
func TestToolImagesFilledFromDisk(t *testing.T) {
	h := startInProcBridge(t, testSwarmCoordSID)
	agyDir := agystore.Dir(h.b.home)
	transcript := agystore.TranscriptPath(agyDir, testSwarmCoordSID)
	media := filepath.Join(filepath.Dir(transcript), "media")
	if err := os.MkdirAll(media, 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(path string, data []byte) {
		t.Helper()
		if err := os.WriteFile(path, data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	old := []string{
		`{"step_index":0,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","content":"<USER_REQUEST>看图</USER_REQUEST>"}`,
		`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","tool_calls":[{"name":"read_file","args":{"Path":"\"/w/old.png\""}}]}`,
		mediaLine(media, 2, "step_2_media_0.png"),
	}
	write(filepath.Join(media, "step_2_media_0.png"), pngBytes("old"))
	write(transcript, []byte(strings.Join(old, "\n")+"\n"))
	// 会话接上时目录里已有的图算旧的
	h.b.runOnLoop(func() {
		h.b.agyDir = agyDir
		h.b.media.baseline(agystore.MediaFiles(agyDir, testSwarmCoordSID))
	})

	call := func(id, path, status string, extra map[string]any) {
		u := map[string]any{"sessionUpdate": "tool_call", "toolCallId": id, "name": "read_file", "kind": "read", "status": status, "rawInput": map[string]any{"Path": path}}
		for k, v := range extra {
			u[k] = v
		}
		h.sendACP(acpUpdateMsg(testSwarmCoordSID, u))
	}
	call("call-a", "/w/a.png", "in_progress", nil)
	call("call-b", "/w/b.png", "in_progress", nil)
	call("call-c", "/w/notes.txt", "in_progress", nil)

	// agy 落盘：两张图和各自的记录行；读文字文件的那一步没有图
	write(filepath.Join(media, "step_4_media_0.png"), pngBytes("A"))
	write(filepath.Join(media, "step_5_media_0.png"), pngBytes("B"))
	write(transcript, []byte(strings.Join(append(old,
		`{"step_index":3,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","tool_calls":[{"name":"read_file","args":{"Path":"\"/w/a.png\""}},{"name":"read_file","args":{"Path":"\"/w/b.png\""}},{"name":"read_file","args":{"Path":"\"/w/notes.txt\""}}]}`,
		mediaLine(media, 4, "step_4_media_0.png"),
		mediaLine(media, 5, "step_5_media_0.png"),
		`{"step_index":6,"source":"MODEL","type":"GENERIC","status":"DONE","content":"hello"}`,
	), "\n")+"\n"))

	done := func(id, path, text string) map[string]any {
		t.Helper()
		h.sendACP(acpUpdateMsg(testSwarmCoordSID, map[string]any{
			"sessionUpdate": "tool_call_update", "toolCallId": id, "name": "read_file", "kind": "read", "status": "completed",
			"rawInput": map[string]any{"Path": path}, "rawOutput": text,
			"content": []any{map[string]any{"type": "content", "content": map[string]any{"type": "text", "text": text}}},
		}))
		return h.waitOut("工具 "+id+" 的结果", isToolResultFor(id))
	}
	const binary = "Showing binary file of type image/png"
	for _, c := range []struct{ id, path, want string }{{"call-b", "/w/b.png", "B"}, {"call-a", "/w/a.png", "A"}} {
		text, refs := toolResultImages(t, done(c.id, c.path, binary), c.id)
		if text != binary || len(refs) != 1 {
			t.Fatalf("%s：文字 %q，图 %q；应带上自己的那张图的位置", c.id, text, refs)
		}
		// 位置和读历史时给的同一种写法，按位置取到的是这次调用落盘的那张
		_, data, err := agystore.ReadSessionImage(agyDir, testSwarmCoordSID, refs[0])
		if raw, _ := base64.StdEncoding.DecodeString(data); err != nil || string(raw) != string(pngBytes(c.want)) {
			t.Fatalf("%s：按位置 %q 取图 err=%v，取到 %q", c.id, refs[0], err, raw)
		}
	}
	if text, images := toolResultImages(t, done("call-c", "/w/notes.txt", "hello"), "call-c"); text != "hello" || len(images) != 0 {
		t.Fatalf("读文字文件的结果不该带图：文字 %q，图 %d 张", text, len(images))
	}
}

// 新落盘的文件配不上调用时，定时复查够 mediaLookupTries 次就不再等：之后不再为它去读记录。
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

// mediaRig 是一座开着图片复查的桥，连同它那个会话的 logs/media 目录和会话记录：测试决定图和记录行什么时候落盘、复查什么时候到点。
type mediaRig struct {
	t          *testing.T
	h          *inProcBridge
	media      string
	transcript string
	lines      []string
	rechecks   chan func()
}

const binaryImageText = "Showing binary file of type image/png"

func newMediaRig(t *testing.T) *mediaRig {
	t.Helper()
	h := startInProcBridge(t, testSwarmCoordSID)
	agyDir := agystore.Dir(h.b.home)
	transcript := agystore.TranscriptPath(agyDir, testSwarmCoordSID)
	r := &mediaRig{t: t, h: h, transcript: transcript, media: filepath.Join(filepath.Dir(transcript), "media"), rechecks: make(chan func(), 16)}
	if err := os.MkdirAll(r.media, 0o755); err != nil {
		t.Fatal(err)
	}
	// 只接图片复查的那个定时器，由测试决定什么时候到点；别的定时器不触发
	h.b.runOnLoop(func() {
		h.b.agyDir = agyDir
		h.b.media.baseline(nil)
		h.b.afterFunc = func(kind timerKind, _ time.Duration, fn func()) func() bool {
			if kind == timerMediaRecheck {
				r.rechecks <- fn
			}
			return func() bool { return true }
		}
	})
	return r
}

// recheck 让排着的那次复查到点；没排着时算失败。
func (r *mediaRig) recheck() {
	r.t.Helper()
	select {
	case fn := <-r.rechecks:
		fn()
	case <-time.After(5 * time.Second):
		r.t.Fatal("工具完成后结果里没有图，应当排上一次复查")
	}
}

// record 往会话记录末尾写几行。
func (r *mediaRig) record(lines ...string) {
	r.t.Helper()
	r.lines = append(r.lines, lines...)
	if err := os.WriteFile(r.transcript, []byte(strings.Join(r.lines, "\n")+"\n"), 0o644); err != nil {
		r.t.Fatal(err)
	}
}

// plannerLine 是发起一次 read_file 的那一步；truncated 时记录里的入参被截断，没法和调用比。
func plannerLine(step int, path string, truncated bool) string {
	if truncated {
		return fmt.Sprintf(`{"step_index":%d,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","truncated_fields":["tool_calls"],"tool_calls":[{"name":"read_file","args":{"Path":"\"%s"}}]}`, step, path[:len(path)/2])
	}
	return fmt.Sprintf(`{"step_index":%d,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","tool_calls":[{"name":"read_file","args":{"Path":"\"%s\""}}]}`, step, path)
}

// land 让 agy 把读 path 得到的图落盘：图文件 file，和发起调用（第 planner 步）、带图结果（下一步）两行记录。
func (r *mediaRig) land(planner int, path, file, tail string, truncated bool) {
	r.t.Helper()
	if err := os.WriteFile(filepath.Join(r.media, file), pngBytes(tail), 0o644); err != nil {
		r.t.Fatal(err)
	}
	r.record(plannerLine(planner, path, truncated), mediaLine(r.media, planner+1, file))
}

// read 发一次 read_file 的开始和完成，返回它第一份结果里带的图的位置。
func (r *mediaRig) read(id, path, output string) []string {
	r.t.Helper()
	for _, status := range []string{"in_progress", "completed"} {
		u := map[string]any{"sessionUpdate": "tool_call", "toolCallId": id, "name": "read_file", "kind": "read", "status": status, "rawInput": map[string]any{"Path": path}}
		if status == "completed" {
			u["sessionUpdate"], u["rawOutput"] = "tool_call_update", output
		}
		r.h.sendACP(acpUpdateMsg(testSwarmCoordSID, u))
	}
	_, refs := toolResultImages(r.t, r.h.waitOut("工具 "+id+" 的结果", isToolResultFor(id)), id)
	return refs
}

// resent 等调用 id 补发的结果：原来的文字加位置为 wantRef 的一张图。
func (r *mediaRig) resent(id, wantFile string) {
	r.t.Helper()
	text, refs := toolResultImages(r.t, r.h.waitOut("工具 "+id+" 补发的结果", isToolResultFor(id)), id)
	if want := agystore.MediaImagePrefix + wantFile; text != binaryImageText || !slices.Equal(refs, []string{want}) {
		r.t.Fatalf("%s 补发的结果：文字 %q，图 %q；应是原来的文字加 %q", id, text, refs, want)
	}
}

// prompt 发一条用户消息开始一轮，返回桥发给 agy 的 session/prompt。
func (r *mediaRig) prompt(uuid string) rpcMsg {
	r.t.Helper()
	r.h.sendStdin(map[string]any{"type": "user", "uuid": uuid, "message": map[string]any{"content": "看图"}})
	return r.h.waitACP("session/prompt", func(m rpcMsg) bool { return m.Method == "session/prompt" })
}

// endTurn 让 agy 结束 prompt 那一轮。
func (r *mediaRig) endTurn(prompt rpcMsg) {
	r.h.sendACP(map[string]any{"jsonrpc": "2.0", "id": prompt.ID, "result": map[string]any{"stopReason": "end_turn"}})
}

func (r *mediaRig) waitResult() {
	r.t.Helper()
	r.h.waitOut("这一轮的结果", func(ev map[string]any) bool { return ev["type"] == "result" })
}

// agy 发「工具完成」的通知和把图、记录行写到盘上没有固定的先后（1.5.21 实测前后只差几毫秒，两种顺序都有）。
// 通知先到时结果先不带图发出，图和记录行落盘后桥把带图的结果再发一遍；一轮结束前才落盘的，结束时补上。
// 补图只认这次新落盘的文件：再读同一个路径的调用，自己的图还没落盘时不会拿到上一次的那张。
func TestToolImageLandingAfterCompletionIsSentLater(t *testing.T) {
	r := newMediaRig(t)
	prompt := r.prompt("u-img")

	// 通知先到：这时盘上什么都没有，结果先不带图
	if refs := r.read("call-a", "/w/shot.png", binaryImageText); len(refs) != 0 {
		t.Fatalf("图还没落盘，结果不该带图：%q", refs)
	}
	r.land(1, "/w/shot.png", "step_2_media_0.png", "A", false)
	r.recheck()
	r.resent("call-a", "step_2_media_0.png")

	// 再读同一个路径：自己的图还没落盘，上一次的那张不是新落盘的，不能配给它
	if refs := r.read("call-b", "/w/shot.png", binaryImageText); len(refs) != 0 {
		t.Fatalf("第二次读的图还没落盘，不该拿到上一次的图：%q", refs)
	}
	// 一轮结束前才落盘：没有再等到复查，结束时补上，排在这一轮的 result 前面
	r.land(3, "/w/shot.png", "step_4_media_0.png", "B", false)
	r.endTurn(prompt)
	r.resent("call-b", "step_4_media_0.png")
	r.waitResult()
}

// 一轮结束以后才落盘的图不再补，也不留给下一轮：下一轮再读同一个路径的调用拿到的是它自己落盘的那张。
func TestToolImageLandingAfterTheTurnIsNotGivenToTheNextTurn(t *testing.T) {
	r := newMediaRig(t)
	first := r.prompt("u-1")
	if refs := r.read("call-a", "/w/shot.png", binaryImageText); len(refs) != 0 {
		t.Fatalf("图还没落盘，结果不该带图：%q", refs)
	}
	r.endTurn(first)
	r.waitResult()
	r.land(1, "/w/shot.png", "step_2_media_0.png", "A", false)

	second := r.prompt("u-2")
	if refs := r.read("call-b", "/w/shot.png", binaryImageText); len(refs) != 0 {
		t.Fatalf("上一轮结束后才落盘的图不该配给这一轮的调用：%q", refs)
	}
	r.land(3, "/w/shot.png", "step_4_media_0.png", "B", false)
	r.recheck()
	r.resent("call-b", "step_4_media_0.png")
	r.endTurn(second)
	r.waitResult()
}

// 记录里那次调用的入参被截断、没法比时，图配给最近完成的同名调用，不配给更早读别的文件的那次。
func TestToolImageWithTruncatedInputGoesToTheLatestCall(t *testing.T) {
	r := newMediaRig(t)
	prompt := r.prompt("u-img")
	if refs := r.read("call-text", "/w/notes.txt", "hello"); len(refs) != 0 {
		t.Fatalf("读文字文件的结果不该带图：%q", refs)
	}
	r.record(plannerLine(1, "/w/notes.txt", false), `{"step_index":2,"source":"MODEL","type":"GENERIC","status":"DONE","content":"hello"}`)
	if refs := r.read("call-img", "/w/shot.png", binaryImageText); len(refs) != 0 {
		t.Fatalf("图还没落盘，结果不该带图：%q", refs)
	}
	r.land(3, "/w/shot.png", "step_4_media_0.png", "A", true)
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
