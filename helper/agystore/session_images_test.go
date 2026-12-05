package agystore

import (
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/helper/sessionproto"
)

const imageTestSID = "0a1b2c3d-0000-4000-8000-000000000001"

func testPNG(tail string) []byte { return append([]byte("\x89PNG\r\n\x1a\n"), tail...) }

func mustWrite(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

// artifactKindsFixture 在临时目录里放几种产物（图片、Markdown、纯文字、二进制、超过上限的长文字、开头之后才有坏字节的日志），
// 返回 agy 目录、会话的 brain 目录、那张图的内容，和清单里按名字排好的各项。
func artifactKindsFixture(t *testing.T) (agyDir, brain string, png []byte, kinds map[string]ArtifactInfo) {
	t.Helper()
	agyDir = t.TempDir()
	brain = filepath.Join(agyDir, "brain", imageTestSID)
	png = append(testPNG(""), make([]byte, 4096)...)
	mustWrite(t, filepath.Join(brain, "mockup.png"), png)
	mustWrite(t, filepath.Join(brain, "plan.md"), []byte("# 计划\n正文"))
	mustWrite(t, filepath.Join(brain, "notes.txt"), []byte("plain"))
	mustWrite(t, filepath.Join(brain, "dump.bin"), []byte{0x00, 0xff, 0xfe, 0x01})
	// 文字正好在一个汉字中间超过上限：前面是 ASCII，上限处是三字节的汉字
	long := strings.Repeat("a", maxArtifactBytes-1) + strings.Repeat("字", 10)
	mustWrite(t, filepath.Join(brain, "long.txt"), []byte(long))
	// 开头是文字、认种类的那一段之后才有坏字节：清单和读正文都只看开头，都算文字
	mustWrite(t, filepath.Join(brain, "mixed.log"), append([]byte(strings.Repeat("a", artifactHeadBytes+10)), 0xff, 'b'))
	kinds = map[string]ArtifactInfo{}
	for _, a := range new(ArtifactReader).List(agyDir, imageTestSID) {
		kinds[a.Name] = a
	}
	return agyDir, brain, png, kinds
}

// 产物按内容分种类：图片不读成文字（一张 PNG 读成文字是几十万字的乱码，界面画它会卡死），只给出取图的位置；
// 清单里带文字产物开头的一小段。
func TestArtifactKinds(t *testing.T) {
	agyDir, brain, _, kinds := artifactKindsFixture(t)
	realBrain, err := filepath.EvalSymlinks(brain)
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{"mockup.png": sessionproto.ArtifactImage, "plan.md": sessionproto.ArtifactMarkdown, "notes.txt": sessionproto.ArtifactText, "dump.bin": sessionproto.ArtifactBinary, "long.txt": sessionproto.ArtifactText, "mixed.log": sessionproto.ArtifactText} {
		if kinds[name].Kind != want {
			t.Errorf("%s 的种类 = %q，应为 %q", name, kinds[name].Kind, want)
		}
		if wantPath := filepath.Join(realBrain, name); kinds[name].Path != wantPath {
			t.Errorf("%s 的路径 = %q，应为 %q", name, kinds[name].Path, wantPath)
		}
	}
	img := kinds["mockup.png"].Image
	if img == nil || img.Kind != "session" || img.File != TranscriptPath(agyDir, imageTestSID) || !strings.HasPrefix(img.Ref, ArtifactImagePrefix+"mockup.png/") {
		t.Fatalf("图片产物的位置 = %+v", img)
	}
	if kinds["plan.md"].Image != nil {
		t.Error("文字产物不该带图片位置")
	}
	// 清单里带文字产物开头的一小段：整行截断、不超过上限；图片和二进制不带
	if got := kinds["plan.md"].Preview; got != "# 计划\n正文" {
		t.Errorf("plan.md 的开头一段 = %q", got)
	}
	if got := kinds["long.txt"].Preview; len(got) == 0 || len(got) > artifactPreviewBytes || !utf8.ValidString(got) {
		t.Errorf("long.txt 的开头一段长 %d，合法 UTF-8 %v", len(got), utf8.ValidString(got))
	}
	if kinds["mockup.png"].Preview != "" || kinds["dump.bin"].Preview != "" {
		t.Error("图片和二进制不该带开头一段")
	}
	many := strings.Repeat("一行\n", 40)
	if got := artifactPreview([]byte("\n\n" + many)); strings.Count(got, "\n") != artifactPreviewLines-1 || strings.HasPrefix(got, "\n") {
		t.Errorf("多行只留前 %d 行：%q", artifactPreviewLines, got)
	}
}

// 产物的分组由核心按种类给：带位置的图片、能读成文字的、其余。没带位置的图片归其余（界面取不到图）。
// 清单经 sessionproto.ArtifactInfo 解出再编回来不丢字段：中枢和桌面版都经它拿清单。
func TestArtifactGroups(t *testing.T) {
	_, _, _, kinds := artifactKindsFixture(t)
	for name, want := range map[string]string{"mockup.png": sessionproto.ArtifactGroupImage, "plan.md": sessionproto.ArtifactGroupDocument, "notes.txt": sessionproto.ArtifactGroupDocument,
		"dump.bin": sessionproto.ArtifactGroupOther, "long.txt": sessionproto.ArtifactGroupDocument, "mixed.log": sessionproto.ArtifactGroupDocument} {
		if kinds[name].Group != want {
			t.Errorf("%s 的分组 = %q，应为 %q", name, kinds[name].Group, want)
		}
	}
	if got := artifactGroup(ArtifactInfo{Kind: sessionproto.ArtifactImage}); got != sessionproto.ArtifactGroupOther {
		t.Errorf("没带位置的图片分组 = %q，应为 %q", got, sessionproto.ArtifactGroupOther)
	}
	// 每个字段都有值的几份（长文字的开头一段太长，出错时不好看，不放进来）
	list := []ArtifactInfo{kinds["mockup.png"], kinds["plan.md"], kinds["dump.bin"]}
	list[1].Summary, list[1].UserFacing, list[1].UpdatedAt = "计划", true, "2026-11-28T07:00:00Z"
	core, err := json.Marshal(list)
	if err != nil {
		t.Fatal(err)
	}
	var decoded []coreapi.ArtifactInfo
	if err := json.Unmarshal(core, &decoded); err != nil {
		t.Fatal(err)
	}
	if again, _ := json.Marshal(decoded); string(again) != string(core) {
		t.Errorf("经 coreapi.ArtifactInfo 解出再编回来变了：\n核心给的 %s\n解出来的 %s", core, again)
	}
}

// 读一份产物的正文：图片和认不出的二进制不带正文；文字截在完整的字上；种类和清单里的一致，开头之后的坏字节换成 U+FFFD。
func TestReadArtifactByKind(t *testing.T) {
	agyDir, _, _, kinds := artifactKindsFixture(t)
	for _, name := range []string{"mockup.png", "dump.bin"} {
		got, err := ReadArtifact(agyDir, imageTestSID, name)
		if err != nil || got.Content != "" || got.Kind != kinds[name].Kind || got.Size == 0 || got.Path != kinds[name].Path {
			t.Errorf("%s 不该带正文：%+v err=%v", name, got, err)
		}
	}
	if got, err := ReadArtifact(agyDir, imageTestSID, "plan.md"); err != nil || got.Kind != sessionproto.ArtifactMarkdown || got.Content != "# 计划\n正文" || got.Truncated {
		t.Errorf("plan.md：%+v err=%v", got, err)
	}
	got, err := ReadArtifact(agyDir, imageTestSID, "long.txt")
	if err != nil || got.Kind != sessionproto.ArtifactText || !got.Truncated || !utf8.ValidString(got.Content) || len(got.Content) != maxArtifactBytes-1 {
		t.Errorf("long.txt：种类 %q，截断 %v，长度 %d，合法 UTF-8 %v，err=%v", got.Kind, got.Truncated, len(got.Content), utf8.ValidString(got.Content), err)
	}
	if got, err := ReadArtifact(agyDir, imageTestSID, "mixed.log"); err != nil || got.Kind != sessionproto.ArtifactText || !utf8.ValidString(got.Content) || !strings.HasSuffix(got.Content, "a\uFFFDb") {
		t.Errorf("mixed.log：种类 %q，正文长 %d，合法 UTF-8 %v，err=%v", got.Kind, len(got.Content), utf8.ValidString(got.Content), err)
	}
}

// 图片产物按清单给的位置取；位置里的版本可以不带；产物被重写后位置跟着变，界面按位置缓存的旧图才会换掉；
// 指到别处的位置被拒绝。
func TestArtifactImageByRef(t *testing.T) {
	agyDir, brain, png, kinds := artifactKindsFixture(t)
	img := kinds["mockup.png"].Image
	if img == nil {
		t.Fatal("图片产物没带位置")
	}
	mt, data, err := ReadSessionImage(agyDir, imageTestSID, img.Ref)
	if raw, _ := base64.StdEncoding.DecodeString(data); err != nil || mt != "image/png" || string(raw) != string(png) {
		t.Fatalf("按位置取图片产物：类型 %q，%d 字节，err=%v", mt, len(raw), err)
	}
	if _, _, err := ReadSessionImage(agyDir, imageTestSID, ArtifactImagePrefix+"mockup.png"); err != nil {
		t.Errorf("不带版本的位置取不到：%v", err)
	}
	mustWrite(t, filepath.Join(brain, "mockup.png"), testPNG("重画的"))
	for _, a := range new(ArtifactReader).List(agyDir, imageTestSID) {
		if a.Name == "mockup.png" && (a.Image == nil || a.Image.Ref == img.Ref) {
			t.Errorf("重写以后图片产物的位置没变：%+v", a.Image)
		}
	}
	for _, ref := range []string{ArtifactImagePrefix + "plan.md", ArtifactImagePrefix + "../" + imageTestSID + "/mockup.png", ArtifactImagePrefix + ".system_generated", MediaImagePrefix + "../mockup.png", MediaImagePrefix + "none.png"} {
		if _, _, err := ReadSessionImage(agyDir, imageTestSID, ref); err == nil {
			t.Errorf("位置 %q 应当被拒绝", ref)
		}
	}
}

// 会话记录里一步工具结果的 media 字段指向 logs/media 下的图：读历史时结果带上图的位置，按位置取得到；
// 实时一侧按新落盘的文件找到同一步，再认是哪次调用。
func TestToolResultMediaInTimeline(t *testing.T) {
	agyDir := t.TempDir()
	transcript := TranscriptPath(agyDir, imageTestSID)
	media := filepath.Join(filepath.Dir(transcript), "media")
	mustWrite(t, filepath.Join(media, "step_2_media_0.png"), testPNG("shot"))
	mustWrite(t, filepath.Join(media, "step_2_media_1.mp4"), []byte("video"))
	lines := []string{
		`{"step_index":0,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","content":"<USER_REQUEST>看图</USER_REQUEST>"}`,
		`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","tool_calls":[{"name":"read_file","args":{"Path":"\"/w/shot.png\""}},{"name":"read_file","args":{"Path":"\"/w/a.txt\""}}]}`,
		// uri 里是另一台主机上的家目录：只认文件名，会话目录搬过也取得到
		`{"step_index":2,"source":"MODEL","type":"GENERIC","status":"DONE","content":"Showing binary file of type image/png","media":[` +
			`{"mime_type":"image/png","uri":"file:///home/other/.gemini/antigravity-cli/brain/` + imageTestSID + `/.system_generated/logs/media/step_2_media_0.png"},` +
			`{"mime_type":"video/mp4","uri":"file:///home/other/.gemini/antigravity-cli/brain/` + imageTestSID + `/.system_generated/logs/media/step_2_media_1.mp4"},` +
			`{"mime_type":"image/png","uri":"file:///etc/passwd"}]}`,
		`{"step_index":3,"source":"MODEL","type":"GENERIC","status":"DONE","content":"hello"}`,
	}
	mustWrite(t, transcript, []byte(strings.Join(lines, "\n")+"\n"))

	tl, err := ReadTimeline(transcript)
	if err != nil {
		t.Fatal(err)
	}
	var results []any
	for _, ev := range tl.Events {
		if ev["type"] != "user" {
			continue
		}
		raw, _ := json.Marshal(ev)
		var parsed struct {
			Message struct {
				Content []struct {
					Type    string `json:"type"`
					Content any    `json:"content"`
				} `json:"content"`
			} `json:"message"`
		}
		_ = json.Unmarshal(raw, &parsed)
		for _, b := range parsed.Message.Content {
			if b.Type == "tool_result" {
				results = append(results, b.Content)
			}
		}
	}
	if len(results) != 2 {
		t.Fatalf("工具结果 %d 条，应为 2：%v", len(results), results)
	}
	blocks, _ := results[0].([]any)
	if len(blocks) != 2 {
		t.Fatalf("带图的结果应是一段文字加一张图：%v", results[0])
	}
	text, _ := blocks[0].(map[string]any)
	image, _ := blocks[1].(map[string]any)
	if text["text"] != "Showing binary file of type image/png" || image["type"] != "image" || image["ref"] != MediaImagePrefix+"step_2_media_0.png" {
		t.Fatalf("带图的结果 = %v", blocks)
	}
	if results[1] != "hello" {
		t.Fatalf("不带图的结果照旧是一段文字：%v", results[1])
	}
	mt, data, err := ReadSessionImage(agyDir, imageTestSID, image["ref"].(string))
	if raw, _ := base64.StdEncoding.DecodeString(data); err != nil || mt != "image/png" || string(raw) != string(testPNG("shot")) {
		t.Fatalf("按位置取工具结果里的图：类型 %q，err=%v", mt, err)
	}

	// 桥按新落盘的文件找它属于哪一步，再用工具名和入参认是哪次调用
	steps := FindMediaSteps(agyDir, imageTestSID, []string{"step_2_media_0.png", "not-in-record.png"})
	if len(steps) != 1 || len(steps[0].Images) != 1 || steps[0].Images[0].Name != "step_2_media_0.png" || steps[0].Images[0].Ref != image["ref"] {
		t.Fatalf("按文件找步骤 = %+v，应只有读图的那一步，位置和读历史时给的相同", steps)
	}
	step := steps[0]
	for _, c := range []struct {
		tool, call, input string
		want              CallMatch
	}{
		{"read_file", "call-x", `{"Path":"/w/shot.png"}`, NameAndInput},
		{"read_file", "call-x", ``, NameOnly}, // 没给入参，只比得了工具名
		{"read_file", "call-z", `{"Path":"/w/a.txt"}`, NoMatch},
		{"run_command", "call-y", `{"CommandLine":"ls"}`, NoMatch},
		// 记录里没写调用号时，这次调用的号是按会话、步骤、序号拼出来的
		{"run_command", "agy-" + imageTestSID + "-1-0", `{"CommandLine":"ls"}`, SameCallID},
	} {
		if got := step.Match(c.tool, c.call, json.RawMessage(c.input)); got != c.want {
			t.Errorf("Match(%s, %s, %s) = %d，应为 %d", c.tool, c.call, c.input, got, c.want)
		}
	}
	if got := FindMediaSteps(agyDir, imageTestSID, []string{"other.png"}); len(got) != 0 {
		t.Fatalf("没问到的文件不该给出步骤：%+v", got)
	}
	// 文件头认不出是图片的不给位置
	mustWrite(t, filepath.Join(media, "step_2_media_0.png"), []byte("not an image"))
	if got := FindMediaSteps(agyDir, imageTestSID, []string{"step_2_media_0.png"}); len(got) != 0 {
		t.Fatalf("不是图片的文件不该给出位置：%+v", got)
	}
}

// 记录里调用的入参被截断时，按完整的那份记录（transcript_full.jsonl）补全了再比；完整的那份里没有这一步、
// 或这一步的调用条数不够时没法比，只比工具名。
func TestMediaStepArgsFromFullRecord(t *testing.T) {
	const shot = `{"Path":"/w/shot.png"}`
	planner := func(truncated bool, calls string) string {
		fields := ""
		if truncated {
			fields = `"truncated_fields":["tool_calls"],`
		}
		return `{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE",` + fields + `"tool_calls":[` + calls + `]}`
	}
	const fullCall = `{"name":"read_file","args":{"Path":"\"/w/shot.png\""}}`
	for _, c := range []struct {
		name, full string
		want       CallMatch
		other      CallMatch // 读别的文件的同名调用
	}{
		{"完整的那份里有", planner(false, fullCall), NameAndInput, NoMatch},
		{"没有完整的那份", "", NameOnly, NameOnly},
		{"完整的那份里这一步没有调用", planner(false, ""), NameOnly, NameOnly},
	} {
		t.Run(c.name, func(t *testing.T) {
			agyDir := t.TempDir()
			transcript := TranscriptPath(agyDir, imageTestSID)
			media := filepath.Join(filepath.Dir(transcript), "media")
			mustWrite(t, filepath.Join(media, "step_2_media_0.png"), testPNG("shot"))
			mustWrite(t, transcript, []byte(planner(true, `{"name":"read_file","args":{"Path":"\"/w/sh"}}`)+"\n"+
				`{"step_index":2,"source":"MODEL","type":"GENERIC","status":"DONE","content":"Showing binary file of type image/png","media":[{"mime_type":"image/png","uri":"file://`+
				filepath.ToSlash(filepath.Join(media, "step_2_media_0.png"))+`"}]}`+"\n"))
			if c.full != "" {
				mustWrite(t, filepath.Join(filepath.Dir(transcript), "transcript_full.jsonl"), []byte(c.full+"\n"))
			}
			steps := FindMediaSteps(agyDir, imageTestSID, []string{"step_2_media_0.png"})
			if len(steps) != 1 {
				t.Fatalf("应找到带图的那一步：%+v", steps)
			}
			if got := steps[0].Match("read_file", "call-x", json.RawMessage(shot)); got != c.want {
				t.Errorf("读这个路径的调用 = %d，应为 %d", got, c.want)
			}
			if got := steps[0].Match("read_file", "call-y", json.RawMessage(`{"Path":"/w/other.png"}`)); got != c.other {
				t.Errorf("读别的路径的调用 = %d，应为 %d", got, c.other)
			}
		})
	}
}
