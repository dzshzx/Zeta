package agystore

import (
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	tx "github.com/dzshzx/Zeta/helper/transcript"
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
	mustWrite(t, filepath.Join(brain, "mixed.log"), append([]byte(strings.Repeat("a", artifactHeadBytes+10)), 0xff, 'b'))
	kinds = map[string]ArtifactInfo{}
	for _, a := range new(ArtifactReader).List(agyDir, imageTestSID) {
		kinds[a.Name] = a
	}
	return agyDir, brain, png, kinds
}

// 目录布局取自 agy 1.6.0（agy acp 与 agy server 相同）：用户发的图在 .user_uploaded/ 下，scratch 是空的工作目录，
// 没随会话发出的上传图在 brain/tempmediaStorage/。它们都不是产物，也不能按产物取。
func TestUserUploadsAreNotArtifacts(t *testing.T) {
	agyDir := t.TempDir()
	brain := filepath.Join(agyDir, "brain", imageTestSID)
	upload := "uploaded_media_1797529610871.png"
	mustWrite(t, filepath.Join(brain, ".user_uploaded", upload), testPNG("red"))
	mustWrite(t, filepath.Join(agyDir, "brain", "tempmediaStorage", "media_1797530990306_37e76f73.png"), testPNG("green"))
	if err := os.MkdirAll(filepath.Join(brain, "scratch"), 0o755); err != nil {
		t.Fatal(err)
	}
	mustWrite(t, filepath.Join(brain, "plan.md"), []byte("# 计划"))
	got := new(ArtifactReader).List(agyDir, imageTestSID)
	if len(got) != 1 || got[0].Name != "plan.md" {
		t.Fatalf("产物 = %+v，应只有 plan.md", got)
	}
	for _, name := range []string{".user_uploaded", upload, ".user_uploaded/" + upload} {
		if _, err := ReadArtifact(agyDir, imageTestSID, name); err == nil {
			t.Errorf("%s 不应能按产物读", name)
		}
	}
}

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
	for _, ref := range []string{ArtifactImagePrefix + "plan.md", ArtifactImagePrefix + "../" + imageTestSID + "/mockup.png", ArtifactImagePrefix + ".system_generated", MediaImagePrefix + "../mockup.png", MediaImagePrefix + "none.png", TempMediaImagePrefix + "../mockup.png", TempMediaImagePrefix + "none.png"} {
		if _, _, err := ReadSessionImage(agyDir, imageTestSID, ref); err == nil {
			t.Errorf("位置 %q 应当被拒绝", ref)
		}
	}
	// 不存在的媒体图错误不得泄漏宿主绝对路径（内部 inspectMediaImageRef 仍需 errors.Is(os.ErrNotExist)）
	for _, ref := range []string{
		MediaImagePrefix + "missing.png",
		TempMediaImagePrefix + "missing.png",
		StepMediaImagePrefix + "1/missing.png",
		UserUploadedImagePrefix + "missing.png",
	} {
		_, _, err := ReadSessionImage(agyDir, imageTestSID, ref)
		if err == nil || err.Error() != "agy image not found" || strings.Contains(err.Error(), agyDir) {
			t.Errorf("ReadSessionImage(%q) err = %v，期望纯 \"agy image not found\"", ref, err)
		}
	}
	if _, unready := inspectMediaImageRef(agyDir, imageTestSID, StepMediaImagePrefix+"1/missing.png"); !unready {
		t.Error("inspectMediaImageRef 对不存在的文件仍应返回 unready=true")
	}
	if _, _, err := ReadSessionImage("", imageTestSID, TempMediaImagePrefix+"media_905b9053.jpg"); err == nil {
		t.Error("agyDir 为空时应当拒绝读取媒体图")
	}

	// agy 1.6.1+ 把工具读到的图存在 brain/<sid>/.tempmediaStorage/，且 media[].uri 是无 file:// 前缀的本地绝对路径。
	// 同时兼容同一会话里混有旧版 logs/media 与新版 .tempmediaStorage，并拒绝 .user_uploaded、外链、协议相对路径、畸形 URI 与未带点的 tempmediaStorage。
}

func TestTempMediaStorageInTimelineAndLookup(t *testing.T) {
	agyDir := t.TempDir()
	transcript := TranscriptPath(agyDir, imageTestSID)
	oldMedia := filepath.Join(filepath.Dir(transcript), "media")
	tempMedia := filepath.Join(agyDir, "brain", imageTestSID, ".tempmediaStorage")
	mustWrite(t, filepath.Join(oldMedia, "step_2_media_0.png"), testPNG("old"))
	mustWrite(t, filepath.Join(tempMedia, "media_905b9053.jpg"), testPNG("new"))
	mustWrite(t, filepath.Join(tempMedia, "media_win.png"), testPNG("win"))
	lines := []string{
		`{"step_index":0,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","content":"<USER_REQUEST>看图</USER_REQUEST>"}`,
		`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","tool_calls":[{"name":"read_file","args":{"Path":"\"/w/old.png\""}},{"name":"read_file","args":{"Path":"\"/w/new.jpg\""}},{"name":"read_file","args":{"Path":"\"/w/win.png\""}}]}`,
		`{"step_index":2,"source":"MODEL","type":"GENERIC","status":"DONE","content":"Showing binary file of type image/png","media":[{"mime_type":"image/png","uri":"FILE:///home/other/.gemini/antigravity-cli/brain/` + imageTestSID + `/.system_generated/logs/media/step_2_media_0.png"}]}`,
		`{"step_index":3,"source":"MODEL","type":"GENERIC","status":"DONE","content":"Showing binary file of type image/jpeg (MediaResolution=high)","media":[` +
			`{"mime_type":"image/jpeg","uri":"/home/other/.gemini/antigravity-cli/brain/` + imageTestSID + `/.tempmediaStorage/media_905b9053.jpg"},` +
			`{"mime_type":"image/jpeg","uri":"/home/other/.gemini/antigravity-cli/brain/` + imageTestSID + `/.user_uploaded/uploaded_media_1.jpg"},` +
			`{"mime_type":"image/png","uri":"/home/other/.gemini/antigravity-cli/brain/tempmediaStorage/ignored.png"},` +
			`{"mime_type":"image/png","uri":"https://example.com/.tempmediaStorage/remote.png"},` +
			`{"mime_type":"image/png","uri":"//example.com/.tempmediaStorage/proto_rel.png"},` +
			`{"mime_type":"image/png","uri":"file://remote-host/.tempmediaStorage/remote_file.png"},` +
			`{"mime_type":"image/png","uri":"file:///home/other/.tempmediaStorage/bad%ZZ.png"}]}`,
		`{"step_index":4,"source":"MODEL","type":"GENERIC","status":"DONE","content":"Showing binary file of type image/png (MediaResolution=high)","media":[` +
			`{"mime_type":"image/png","uri":"C:\\Users\\u\\.gemini\\antigravity-cli\\brain\\` + imageTestSID + `\\.tempmediaStorage\\media_win.png"},` +
			`{"mime_type":"image/png","uri":"file:///C:%5CUsers%5Cu%5C.tempmediaStorage%5Cmedia_win.png"}]}`,
	}
	mustWrite(t, transcript, []byte(strings.Join(lines, "\n")+"\n"))

	tl, err := ReadTimeline(transcript)
	if err != nil {
		t.Fatal(err)
	}
	var refs []string
	for _, ev := range tl.Events {
		if ev.Type != "user" || ev.Message == nil {
			continue
		}
		for _, b := range ev.Message.Content.Blocks {
			if b.Type != "tool_result" {
				continue
			}
			for _, inner := range b.Content.Blocks {
				if inner.Type == "image" {
					refs = append(refs, inner.Ref)
				}
			}
		}
	}
	wantRefs := []string{
		MediaImagePrefix + "step_2_media_0.png",
		TempMediaImagePrefix + "media_905b9053.jpg",
		TempMediaImagePrefix + "media_win.png",
		TempMediaImagePrefix + "media_win.png",
	}
	if !slices.Equal(refs, wantRefs) {
		t.Fatalf("时间线图片位置 = %v，应为 %v", refs, wantRefs)
	}
	for i, wantTail := range []string{"old", "new", "win"} {
		mt, data, err := ReadSessionImage(agyDir, imageTestSID, refs[i])
		if raw, _ := base64.StdEncoding.DecodeString(data); err != nil || mt != "image/png" || string(raw) != string(testPNG(wantTail)) {
			t.Fatalf("按位置 %q 取图：类型 %q，内容 %q，err=%v", refs[i], mt, raw, err)
		}
	}

	files := MediaFiles(agyDir, imageTestSID)
	for _, want := range wantRefs[:3] {
		if !slices.Contains(files, want) {
			t.Fatalf("MediaFiles = %v，缺少 %q", files, want)
		}
	}
	steps, complete := FindMediaStepsAfter(agyDir, imageTestSID, nil, 3, map[int]bool{4: true}, true)
	if !complete || len(steps) != 1 || steps[0].StepIndex != 3 || len(steps[0].Images) != 1 || steps[0].Images[0].Ref != TempMediaImagePrefix+"media_905b9053.jpg" {
		t.Fatalf("FindMediaStepsAfter(minStep=3, claimed={4}, includeAll=true) = %+v, complete=%v", steps, complete)
	}
}

// MCP offload 截图（.system_generated/steps/<步号>/media_0.png）与终端原生用户上传图（.user_uploaded/）：
//   - offload 占位行在文件可读时转成 agy-stepmedia:<步号>/<文件> 并清理占位文本；文件缺失或非图时保留原文。
//   - 当 st.Media 已给出图片且正文含同一步 offload 占位行时，清理占位行且不重复挂图。
//   - USER_INPUT 的 .user_uploaded/ 在历史主时间线与子代理页均回显；若同轮已有 .zeta_images/ 则不重复两份，
//     且 .user_uploaded/ 绝不被 MediaFiles 扫入工具媒体。
func TestOffloadedStepMediaAndUserUploadedHistory(t *testing.T) {
	agyDir := t.TempDir()
	transcript := TranscriptPath(agyDir, imageTestSID)
	brain := filepath.Join(agyDir, "brain", imageTestSID)
	step25Dir := filepath.Join(brain, ".system_generated", "steps", "25")
	step27Dir := filepath.Join(brain, ".system_generated", "steps", "27")
	logsMediaDir := filepath.Join(filepath.Dir(transcript), "media")
	uploadDir := filepath.Join(brain, ".user_uploaded")
	mustWrite(t, filepath.Join(step25Dir, "media_0.png"), testPNG("mcp-shot"))
	mustWrite(t, filepath.Join(step27Dir, "media_0.png"), testPNG("dup-shot"))
	mustWrite(t, filepath.Join(logsMediaDir, "step_27_media_0.png"), testPNG("dup-shot"))
	mustWrite(t, filepath.Join(uploadDir, "uploaded_media_1.jpg"), testPNG("native-upload"))
	mustWrite(t, filepath.Join(uploadDir, "uploaded_media_2.jpg"), testPNG("zeta-upload"))
	// 第 1 轮同时置入旧版 .zeta_images/，验证去重不显示两份；第 2 轮仅置入 .zeta_images/，验证只读回放。
	mustWrite(t, filepath.Join(brain, ".zeta_images", "t1-0.png"), testPNG("zeta-upload"))
	mustWrite(t, filepath.Join(brain, ".zeta_images", "t2-0.png"), testPNG("legacy-zeta"))
	mustWrite(t, filepath.Join(brain, ".zeta_images.json"), []byte(`[{"turn":1,"file":"t1-0.png","mediaType":"image/png"},{"turn":2,"file":"t2-0.png","mediaType":"image/png"}]`))

	lines := []string{
		`{"step_index":0,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","content":"<USER_REQUEST>终端发的图</USER_REQUEST>","media":[{"mime_type":"image/jpeg","uri":"/home/other/.gemini/antigravity-cli/brain/` + imageTestSID + `/.user_uploaded/uploaded_media_1.jpg"}]}`,
		`{"step_index":1,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","content":"<USER_REQUEST>Zeta 发的图</USER_REQUEST>","media":[{"mime_type":"image/jpeg","uri":"/home/other/.gemini/antigravity-cli/brain/` + imageTestSID + `/.user_uploaded/uploaded_media_2.jpg"}]}`,
		`{"step_index":2,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","content":"<USER_REQUEST>旧版无 media</USER_REQUEST>"}`,
		`{"step_index":24,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","tool_calls":[` +
			`{"name":"call_mcp_tool","args":{"ServerName":"\"zeta-phone-use\"","ToolName":"\"screen\""}},` +
			`{"name":"call_mcp_tool","args":{"ServerName":"\"zeta-phone-use\"","ToolName":"\"tap\""}},` +
			`{"name":"call_mcp_tool","args":{"ServerName":"\"zeta-phone-use\"","ToolName":"\"missing\""}}]}`,
		`{"step_index":25,"source":"MODEL","type":"GENERIC","status":"DONE","content":"屏幕节点\n[Resource offloaded to file:///home/other/.gemini/antigravity-cli/brain/` + imageTestSID + `/.system_generated/steps/25/media_0.png]"}`,
		`{"step_index":27,"source":"MODEL","type":"GENERIC","status":"DONE","content":"已点击\n[Resource offloaded to file:///home/other/.gemini/antigravity-cli/brain/` + imageTestSID + `/.system_generated/steps/27/media_0.png]","media":[{"mime_type":"image/png","uri":"file:///home/other/.gemini/antigravity-cli/brain/` + imageTestSID + `/.system_generated/logs/media/step_27_media_0.png"}]}`,
		`{"step_index":29,"source":"MODEL","type":"GENERIC","status":"DONE","content":"缺失图\n[Resource offloaded to file:///home/other/.gemini/antigravity-cli/brain/` + imageTestSID + `/.system_generated/steps/29/media_0.png]"}`,
	}
	mustWrite(t, transcript, []byte(strings.Join(lines, "\n")+"\n"))

	tl, err := ReadTimeline(transcript)
	if err != nil {
		t.Fatal(err)
	}
	var userImgs [][]string
	var toolResults []tx.Content
	for _, ev := range tl.Events {
		if ev.Type != "user" || ev.Message == nil {
			continue
		}
		if ev.UUID != "" {
			var refs []string
			for _, b := range ev.Message.Content.Blocks {
				if b.Type == "image" {
					refs = append(refs, b.Ref)
				}
			}
			userImgs = append(userImgs, refs)
			continue
		}
		for _, b := range ev.Message.Content.Blocks {
			if b.Type == "tool_result" {
				toolResults = append(toolResults, b.Content)
			}
		}
	}
	if len(userImgs) != 3 ||
		!slices.Equal(userImgs[0], []string{UserUploadedImagePrefix + "uploaded_media_1.jpg"}) ||
		!slices.Equal(userImgs[1], []string{UserUploadedImagePrefix + "uploaded_media_2.jpg"}) ||
		!slices.Equal(userImgs[2], []string{"agy:t2-0.png"}) {
		t.Fatalf("用户图回显/去重不符合预期：%v", userImgs)
	}
	if len(toolResults) != 3 {
		t.Fatalf("工具结果数 = %d, want 3", len(toolResults))
	}
	// step 25: offload 截图成功提取且占位行已清理
	if len(toolResults[0].Blocks) != 2 || toolResults[0].Blocks[0].Text != "屏幕节点" ||
		toolResults[0].Blocks[1].Type != "image" || toolResults[0].Blocks[1].Ref != StepMediaImagePrefix+"25/media_0.png" {
		t.Fatalf("step 25 offload 结果 = %+v", toolResults[0].Blocks)
	}
	// step 27: st.Media 与 offload 同时存在，只保留 1 张图且清理占位行
	if len(toolResults[1].Blocks) != 2 || toolResults[1].Blocks[0].Text != "已点击" ||
		toolResults[1].Blocks[1].Ref != MediaImagePrefix+"step_27_media_0.png" {
		t.Fatalf("step 27 去重结果 = %+v", toolResults[1].Blocks)
	}
	// step 29: 文件不存在，保留原占位文本且不挂图
	if !strings.Contains(toolResults[2].Text, "[Resource offloaded to ") || len(toolResults[2].Blocks) != 0 {
		t.Fatalf("step 29 缺失文件应保留原文：%+v", toolResults[2])
	}

	// ReadSessionImage 读取 stepmedia 与 upload，并拒绝路径穿越
	for _, c := range []struct{ ref, tail string }{
		{StepMediaImagePrefix + "25/media_0.png", "mcp-shot"},
		{UserUploadedImagePrefix + "uploaded_media_1.jpg", "native-upload"},
	} {
		mt, data, err := ReadSessionImage(agyDir, imageTestSID, c.ref)
		if raw, _ := base64.StdEncoding.DecodeString(data); err != nil || mt != "image/png" || string(raw) != string(testPNG(c.tail)) {
			t.Fatalf("ReadSessionImage(%q) = (%q, %q, %v)", c.ref, mt, raw, err)
		}
	}
	for _, bad := range []string{
		StepMediaImagePrefix + "../25/media_0.png",
		StepMediaImagePrefix + "25/../media_0.png",
		StepMediaImagePrefix + "abc/media_0.png",
		UserUploadedImagePrefix + "../uploaded_media_1.jpg",
	} {
		if _, _, err := ReadSessionImage(agyDir, imageTestSID, bad); err == nil {
			t.Errorf("非法 ref %q 应被拒绝", bad)
		}
	}
	for _, f := range MediaFiles(agyDir, imageTestSID) {
		if strings.HasPrefix(f, UserUploadedImagePrefix) {
			t.Fatalf("MediaFiles 不应扫入 .user_uploaded：%q", f)
		}
	}
}

// 会话记录里一步工具结果的 media 字段指向 logs/media 下的图：读历史时结果带上图的位置，按位置取得到；
// 实时一侧按新写入的文件找到同一步，再认是哪次调用。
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
	var results []tx.Content
	for _, ev := range tl.Events {
		if ev.Type != "user" || ev.Message == nil {
			continue
		}
		for _, b := range ev.Message.Content.Blocks {
			if b.Type == "tool_result" {
				results = append(results, b.Content)
			}
		}
	}
	if len(results) != 2 {
		t.Fatalf("工具结果 %d 条，应为 2：%+v", len(results), results)
	}
	blocks := results[0].Blocks
	if len(blocks) != 2 {
		t.Fatalf("带图的结果应是一段文字加一张图：%+v", results[0])
	}
	if blocks[0].Text != "Showing binary file of type image/png" || blocks[1].Type != "image" || blocks[1].Ref != MediaImagePrefix+"step_2_media_0.png" {
		t.Fatalf("带图的结果 = %+v", blocks)
	}
	if results[1].Text != "hello" {
		t.Fatalf("不带图的结果照旧是一段文字：%+v", results[1])
	}
	mt, data, err := ReadSessionImage(agyDir, imageTestSID, blocks[1].Ref)
	if raw, _ := base64.StdEncoding.DecodeString(data); err != nil || mt != "image/png" || string(raw) != string(testPNG("shot")) {
		t.Fatalf("按位置取工具结果里的图：类型 %q，err=%v", mt, err)
	}

	steps, complete := FindMediaStepsAfter(agyDir, imageTestSID, []string{MediaImagePrefix + "step_2_media_0.png", MediaImagePrefix + "not-in-record.png"}, 0, nil, false)
	if !complete || len(steps) != 1 || steps[0].StepIndex != 2 || len(steps[0].Images) != 1 || steps[0].Images[0].Ref != blocks[1].Ref {
		t.Fatalf("按文件找步骤 = %+v (complete=%v)，应只有读图的那一步，位置和读历史时给的相同", steps, complete)
	}
	step := steps[0]
	for _, c := range []struct {
		tool, call, input string
		want              CallMatch
	}{
		{"read_file", "call-x", `{"Path":"/w/shot.png"}`, NameAndInput},
		{"read_file", "call-x", ``, NameOnly},
		{"read_file", "call-z", `{"Path":"/w/a.txt"}`, NoMatch},
		{"run_command", "call-y", `{"CommandLine":"ls"}`, NoMatch},
		{"run_command", "agy-" + imageTestSID + "-1-0", `{"CommandLine":"ls"}`, SameCallID},
	} {
		if got := step.Match(c.tool, c.call, json.RawMessage(c.input)); got != c.want {
			t.Errorf("Match(%s, %s, %s) = %d，应为 %d", c.tool, c.call, c.input, got, c.want)
		}
	}
	if got, ok := FindMediaStepsAfter(agyDir, imageTestSID, []string{MediaImagePrefix + "other.png"}, 0, nil, false); !ok || len(got) != 0 {
		t.Fatalf("没问到的文件不该给出步骤：%+v complete=%v", got, ok)
	}
	mustWrite(t, filepath.Join(media, "step_2_media_0.png"), []byte("not an image"))
	if got, ok := FindMediaStepsAfter(agyDir, imageTestSID, []string{MediaImagePrefix + "step_2_media_0.png"}, 0, nil, false); ok || len(got) != 0 {
		t.Fatalf("不是图片的文件不该给出位置且应标为未就绪：%+v complete=%v", got, ok)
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
		other      CallMatch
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
			steps, _ := FindMediaStepsAfter(agyDir, imageTestSID, []string{MediaImagePrefix + "step_2_media_0.png"}, 0, nil, false)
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

func TestExtractOffloadedStepImagesUnreadyVsTerminal(t *testing.T) {
	agyDir := t.TempDir()
	stepDir := filepath.Join(agyDir, "brain", imageTestSID, ".system_generated", "steps", "5")
	lineFor := func(name string) string {
		return "[Resource offloaded to " + filepath.ToSlash(filepath.Join(stepDir, name)) + "]"
	}

	// 1. 缺失文件与 0 字节空文件均视为未就绪（hasUnready=true）。
	missingOut := lineFor("pending.png")
	clean, refs, unready := ExtractOffloadedStepImages(agyDir, imageTestSID, missingOut)
	if !unready || len(refs) != 0 || clean != missingOut {
		t.Fatalf("缺失文件应判 unready=true 且保留原文：clean=%q refs=%v unready=%v", clean, refs, unready)
	}
	mustWrite(t, filepath.Join(stepDir, "empty.png"), nil)
	emptyOut := lineFor("empty.png")
	clean, refs, unready = ExtractOffloadedStepImages(agyDir, imageTestSID, emptyOut)
	if !unready || len(refs) != 0 || clean != emptyOut {
		t.Fatalf("0 字节文件应判 unready=true 且保留原文：clean=%q refs=%v unready=%v", clean, refs, unready)
	}

	// 2. 已落盘的非图片（.txt/.json）视为终态（hasUnready=false），保留占位行但不触发重复扫描。
	mustWrite(t, filepath.Join(stepDir, "output.txt"), []byte("plain text tool output\n"))
	txtOut := lineFor("output.txt")
	clean, refs, unready = ExtractOffloadedStepImages(agyDir, imageTestSID, txtOut)
	if unready || len(refs) != 0 || clean != txtOut {
		t.Fatalf("非空非图片文件应判 unready=false 并保留原文：clean=%q refs=%v unready=%v", clean, refs, unready)
	}

	// 3. 混合有效图片 + 非图片：剥离图片占位并返回 ref，保留 .txt 占位且 unready=false。
	mustWrite(t, filepath.Join(stepDir, "shot.png"), testPNG("shot"))
	mixedOut := "summary\n" + lineFor("shot.png") + "\n" + lineFor("output.txt")
	clean, refs, unready = ExtractOffloadedStepImages(agyDir, imageTestSID, mixedOut)
	if unready || !slices.Equal(refs, []string{StepMediaImagePrefix + "5/shot.png"}) || clean != "summary\n"+lineFor("output.txt") {
		t.Fatalf("混合图片+文本解析异常：clean=%q refs=%v unready=%v", clean, refs, unready)
	}

	// 4. 超过 maxSessionImageBytes 的稀疏超大文件视为终态（unready=false）。
	bigPath := filepath.Join(stepDir, "huge.png")
	mustWrite(t, bigPath, testPNG("big"))
	if err := os.Truncate(bigPath, maxSessionImageBytes+1); err != nil {
		t.Fatal(err)
	}
	bigOut := lineFor("huge.png")
	clean, refs, unready = ExtractOffloadedStepImages(agyDir, imageTestSID, bigOut)
	if unready || len(refs) != 0 || clean != bigOut {
		t.Fatalf("超限文件应判 unready=false 并保留原文：clean=%q refs=%v unready=%v", clean, refs, unready)
	}

	// 5. 符号链接视为非常规终态（unready=false）。
	symPath := filepath.Join(stepDir, "link.png")
	if err := os.Symlink(filepath.Join(stepDir, "shot.png"), symPath); err != nil {
		t.Fatal(err)
	}
	symOut := lineFor("link.png")
	clean, refs, unready = ExtractOffloadedStepImages(agyDir, imageTestSID, symOut)
	if unready || len(refs) != 0 || clean != symOut {
		t.Fatalf("符号链接应判 unready=false 并保留原文：clean=%q refs=%v unready=%v", clean, refs, unready)
	}

	// 6. FindMediaStepsAfter(includeAll=true) 遇到非图片 offload 时 complete 应为 true（不触发无限重扫），遇到缺失文件时 complete=false。
	transcript := TranscriptPath(agyDir, imageTestSID)
	writeStep := func(content string) {
		t.Helper()
		rawContent, _ := json.Marshal(content)
		mustWrite(t, transcript, []byte(
			`{"step_index":4,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","tool_calls":[{"name":"mcp_tool","args":{}}]}`+"\n"+
				`{"step_index":5,"source":"MODEL","type":"GENERIC","status":"DONE","content":`+string(rawContent)+`}`+"\n",
		))
	}
	writeStep(txtOut)
	if steps, complete := FindMediaStepsAfter(agyDir, imageTestSID, nil, 0, nil, true); !complete || len(steps) != 0 {
		t.Fatalf("非图片 offload 步骤应返回 complete=true 且无图：steps=%+v complete=%v", steps, complete)
	}
	writeStep(missingOut)
	if steps, complete := FindMediaStepsAfter(agyDir, imageTestSID, nil, 0, nil, true); complete || len(steps) != 0 {
		t.Fatalf("缺失 offload 文件应返回 complete=false：steps=%+v complete=%v", steps, complete)
	}
}
