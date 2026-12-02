package agystore

import (
	"encoding/base64"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

const imagesSID = "e5555555-5555-5555-5555-555555555555"

func b64(s string) string { return base64.StdEncoding.EncodeToString([]byte(s)) }

// 用户随消息发的图存进 brain/<id>/.zeta_images/，索引追加进 .zeta_images.json（按轮记，不覆盖以前的）；
// 文件名是 t<轮>-<第几张><扩展名>，没给类型按 PNG；解不开、空的跳过。读历史时按轮挂到对应的用户消息上，
// 取图时类型以索引记的为准。
func TestUserImagesSavedPerTurnAndShownInHistory(t *testing.T) {
	agyDir := t.TempDir()
	path := writeTestTranscript(t, agyDir, imagesSID,
		`{"step_index":0,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","content":"<USER_REQUEST>\n看图\n</USER_REQUEST>"}`,
		`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","content":"好"}`,
		`{"step_index":2,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","content":"<USER_REQUEST>\n再看\n</USER_REQUEST>"}`,
	)
	SaveUserImages(agyDir, imagesSID, 0, []ImageInput{
		{Data: b64("png-0")},
		{MediaType: "image/jpeg", Data: "aGVsbG8gd29y*"}, // 前半段解得开，整段不是 base64
		{MediaType: "image/jpeg", Data: b64("jpeg-2")},
		{MediaType: "image/gif"},
	})
	SaveUserImages(agyDir, imagesSID, 1, []ImageInput{{MediaType: "image/webp", Data: b64("webp-0")}, {MediaType: "image/heic", Data: b64("heic-1")}})

	want := []SavedImage{
		{Turn: 0, File: "t0-0.png", MediaType: "image/png"},
		{Turn: 0, File: "t0-2.jpg", MediaType: "image/jpeg"},
		{Turn: 1, File: "t1-0.webp", MediaType: "image/webp"},
		{Turn: 1, File: "t1-1.png", MediaType: "image/heic"}, // 认不得的类型存成 .png，取时仍报索引记的类型
	}
	if got := ReadUserImages(agyDir, imagesSID); !reflect.DeepEqual(got, want) {
		t.Fatalf("索引：%+v\nwant %+v", got, want)
	}
	for _, c := range []struct{ ref, mediaType, data string }{
		{"agy:t0-0.png", "image/png", "png-0"},
		{"agy:t0-2.jpg", "image/jpeg", "jpeg-2"},
		{"agy:t1-0.webp", "image/webp", "webp-0"},
		{"agy:t1-1.png", "image/heic", "heic-1"},
	} {
		mt, data, err := ReadSavedImage(agyDir, imagesSID, c.ref)
		if err != nil || mt != c.mediaType || data != b64(c.data) {
			t.Errorf("%s：%s %q %v", c.ref, mt, data, err)
		}
	}

	tl, err := ReadTimeline(path)
	if err != nil {
		t.Fatal(err)
	}
	var users [][]any
	for _, ev := range tl.Events {
		if ev["type"] == "user" {
			users = append(users, ev["message"].(map[string]any)["content"].([]any))
		}
	}
	wantUsers := [][]any{
		{map[string]any{"type": "image", "ref": "agy:t0-0.png"}, map[string]any{"type": "image", "ref": "agy:t0-2.jpg"}, map[string]any{"type": "text", "text": "看图"}},
		{map[string]any{"type": "image", "ref": "agy:t1-0.webp"}, map[string]any{"type": "image", "ref": "agy:t1-1.png"}, map[string]any{"type": "text", "text": "再看"}},
	}
	if !reflect.DeepEqual(users, wantUsers) {
		t.Fatalf("历史里的用户消息：%v\nwant %v", users, wantUsers)
	}
}

// 落盘格式：.zeta_images.json 是 [{turn, file, mediaType}]。照这个格式写的旧索引读得出；没记类型的按扩展名认。
func TestUserImagesIndexFormat(t *testing.T) {
	agyDir := t.TempDir()
	brain := filepath.Join(agyDir, "brain", imagesSID)
	writeTestFile(t, filepath.Join(brain, ".zeta_images.json"),
		`[{"turn":3,"file":"t3-0.jpeg","mediaType":"image/jpeg"},{"turn":4,"file":"t4-0.gif"}]`)
	writeTestFile(t, filepath.Join(brain, ".zeta_images", "t4-0.gif"), "gif-0")
	want := []SavedImage{{Turn: 3, File: "t3-0.jpeg", MediaType: "image/jpeg"}, {Turn: 4, File: "t4-0.gif"}}
	if got := ReadUserImages(agyDir, imagesSID); !reflect.DeepEqual(got, want) {
		t.Fatalf("旧索引：%+v", got)
	}
	if mt, data, err := ReadSavedImage(agyDir, imagesSID, "agy:t4-0.gif"); err != nil || mt != "image/gif" || data != b64("gif-0") {
		t.Fatalf("没记类型的：%s %q %v", mt, data, err)
	}

	SaveUserImages(agyDir, imagesSID, 5, []ImageInput{{Data: b64("png")}})
	raw, err := os.ReadFile(filepath.Join(brain, ".zeta_images.json"))
	if err != nil {
		t.Fatal(err)
	}
	const wantRaw = `[{"turn":3,"file":"t3-0.jpeg","mediaType":"image/jpeg"},{"turn":4,"file":"t4-0.gif","mediaType":""},{"turn":5,"file":"t5-0.png","mediaType":"image/png"}]`
	if string(raw) != wantRaw {
		t.Fatalf("追加后的索引：%s", raw)
	}
}

// 存不了、取不了的：会话号不对、会话目录还没有时不存（不替 agy 建目录）；位置不带 agy: 前缀、带路径、文件不在都取不到。
func TestUserImagesRefusals(t *testing.T) {
	agyDir := t.TempDir()
	SaveUserImages(agyDir, imagesSID, 0, []ImageInput{{Data: b64("png")}})
	if _, err := os.Stat(filepath.Join(agyDir, "brain")); !os.IsNotExist(err) {
		t.Fatalf("会话目录还没有时不该建：%v", err)
	}
	SaveUserImages(agyDir, "../escape", 0, []ImageInput{{Data: b64("png")}})
	if ReadUserImages(agyDir, "../escape") != nil {
		t.Fatal("会话号不对时不该有索引")
	}

	brain := filepath.Join(agyDir, "brain", imagesSID)
	writeTestFile(t, filepath.Join(brain, "secret.png"), "secret")
	SaveUserImages(agyDir, imagesSID, 0, []ImageInput{{Data: b64("png")}})
	for _, ref := range []string{"t0-0.png", "agy:../secret.png", "agy:missing.png", "agy:", "agy:.."} {
		if _, _, err := ReadSavedImage(agyDir, imagesSID, ref); err == nil {
			t.Errorf("%q 不该取得到", ref)
		}
	}
	if _, _, err := ReadSavedImage(agyDir, "../escape", "agy:t0-0.png"); err == nil {
		t.Error("会话号不对时不该取得到")
	}
}
