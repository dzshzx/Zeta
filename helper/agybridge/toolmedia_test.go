package agybridge

import (
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"testing"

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
	mediaLine := func(step int, file string) string {
		return `{"step_index":` + string(rune('0'+step)) + `,"source":"MODEL","type":"GENERIC","status":"DONE",` +
			`"content":"Showing binary file of type image/png","media":[{"mime_type":"image/png","uri":"file://` + filepath.ToSlash(filepath.Join(media, file)) + `"}]}`
	}
	old := []string{
		`{"step_index":0,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","content":"<USER_REQUEST>看图</USER_REQUEST>"}`,
		`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","tool_calls":[{"name":"read_file","args":{"Path":"\"/w/old.png\""}}]}`,
		mediaLine(2, "step_2_media_0.png"),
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
		mediaLine(4, "step_4_media_0.png"),
		mediaLine(5, "step_5_media_0.png"),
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

// 新落盘的文件配不上调用时，为它查够 mediaLookupTries 次就不再等：之后的工具完成不再去读记录。
func TestToolMediaStopsWaitingForUnclaimedFiles(t *testing.T) {
	var m toolMedia
	m.baseline([]string{"old.png"})
	if m.arrived([]string{"old.png"}) {
		t.Fatal("开工前就在的文件不算新落盘")
	}
	if !m.arrived([]string{"old.png", "a.png", "b.png"}) {
		t.Fatal("新落盘的文件应当触发查找")
	}
	m.looked([]agystore.ToolImage{{Name: "a.png"}})
	for i := 1; i < mediaLookupTries; i++ {
		if !m.arrived([]string{"old.png", "a.png", "b.png"}) {
			t.Fatalf("b.png 才查了 %d 次，应当还在等", i)
		}
		m.looked(nil)
	}
	if m.arrived([]string{"old.png", "a.png", "b.png"}) {
		t.Fatal("查够次数后不该再为 b.png 查找")
	}
}
