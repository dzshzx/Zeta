package settings

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/dzshzx/Zeta/client/drafts"
)

func TestDraftsSaveWritesAndPrunesImages(t *testing.T) {
	dir := t.TempDir()
	d, err := OpenDrafts(dir)
	if err != nil {
		t.Fatal(err)
	}
	stale := filepath.Join(dir, "drafts", "old")
	if err := os.MkdirAll(filepath.Dir(stale), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(stale, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	list := []drafts.Draft{{Key: "s1", Text: "字", Images: []drafts.Image{{ID: "img-1", Type: "image/jpeg", Bytes: 3}, {ID: "../bad", Bytes: 1}}}}
	asked := 0
	image := func(id string) []byte {
		asked++
		return map[string][]byte{"img-1": []byte("abc")}[id]
	}
	if err := d.Save(list, image); err != nil {
		t.Fatal(err)
	}
	if data, err := d.Image("img-1"); err != nil || string(data) != "abc" {
		t.Fatalf("图片：%q %v", data, err)
	}
	if _, err := os.Stat(stale); !os.IsNotExist(err) {
		t.Error("不再用的图片文件没删")
	}
	if _, err := d.Image("../bad"); err == nil {
		t.Error("不像文件名的编号也读了")
	}
	// 已经写过的图不再要内容
	if err := d.Save(list, image); err != nil || asked != 1 {
		t.Fatalf("再存一次：要了 %d 次图片内容，%v", asked, err)
	}
	again, _ := OpenDrafts(dir)
	if got := again.Load(); len(got) != 1 || got[0].Text != "字" {
		t.Fatalf("读回 %+v", got)
	}
}

func TestDraftsSaveOmittingExistingImageDataPrunesRemovedAndPreservesRekey(t *testing.T) {
	dir := t.TempDir()
	d, err := OpenDrafts(dir)
	if err != nil {
		t.Fatal(err)
	}
	// 1. 首次存图：写入 img-a
	first := []drafts.Draft{{
		Key:    "new",
		Text:   "初版",
		Images: []drafts.Image{{ID: "img-a", Type: "image/jpeg", Bytes: 5}},
		At:     100,
	}}
	if err := d.Save(first, func(id string) []byte {
		if id == "img-a" {
			return []byte("alpha")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	// 2. 二次修改文字并新增 img-b，对已有 img-a 不再提供字节（image 返回 nil）：img-a 原文件保留，img-b 新写入
	second := []drafts.Draft{{
		Key:  "new",
		Text: "改了文字",
		Images: []drafts.Image{
			{ID: "img-a", Type: "image/jpeg", Bytes: 5},
			{ID: "img-b", Type: "image/png", Bytes: 4},
		},
		At: 200,
	}}
	if err := d.Save(second, func(id string) []byte {
		if id == "img-b" {
			return []byte("beta")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if got, err := d.Image("img-a"); err != nil || string(got) != "alpha" {
		t.Fatalf("省略 data 后既有 img-a 应保留：%q %v", got, err)
	}
	if got, err := d.Image("img-b"); err != nil || string(got) != "beta" {
		t.Fatalf("新增 img-b 应写入：%q %v", got, err)
	}

	// 3. 改号（rekey）到会话 s1，仍不传字节：两张图都保留
	rekeyed := []drafts.Draft{{
		Key:    "s1",
		Text:   "改了文字",
		Images: second[0].Images,
		At:     200,
	}}
	if err := d.Save(rekeyed, func(string) []byte { return nil }); err != nil {
		t.Fatal(err)
	}
	if got, err := d.Image("img-a"); err != nil || string(got) != "alpha" {
		t.Fatalf("rekey 后 img-a 应保留：%q %v", got, err)
	}
	if got, err := d.Image("img-b"); err != nil || string(got) != "beta" {
		t.Fatalf("rekey 后 img-b 应保留：%q %v", got, err)
	}

	// 4. 删掉 img-a，仅留 img-b（且不传 data）：img-a 磁盘文件被清理，img-b 保留
	pruned := []drafts.Draft{{
		Key:    "s1",
		Text:   "删掉第一张",
		Images: []drafts.Image{{ID: "img-b", Type: "image/png", Bytes: 4}},
		At:     300,
	}}
	if err := d.Save(pruned, func(string) []byte { return nil }); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "drafts", "img-a")); !os.IsNotExist(err) {
		t.Fatalf("删掉 img-a 后磁盘文件应已清理：%v", err)
	}
	if got, err := d.Image("img-b"); err != nil || string(got) != "beta" {
		t.Fatalf("留下的 img-b 应完好：%q %v", got, err)
	}
}

// 图片写到一半进程被收掉，留下的是 <id>.tmp：下一次存盘把图片写完整，不再用的临时文件删掉。
func TestDraftsSaveRecoversFromLeftoverTempImages(t *testing.T) {
	dir := t.TempDir()
	d, err := OpenDrafts(dir)
	if err != nil {
		t.Fatal(err)
	}
	images := filepath.Join(dir, "drafts")
	if err := os.MkdirAll(images, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"img-1.tmp", "gone.tmp"} {
		if err := os.WriteFile(filepath.Join(images, name), []byte("a"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	list := []drafts.Draft{{Key: "s1", Images: []drafts.Image{{ID: "img-1", Type: "image/jpeg", Bytes: 3}}}}
	if err := d.Save(list, func(string) []byte { return []byte("abc") }); err != nil {
		t.Fatal(err)
	}
	if data, err := d.Image("img-1"); err != nil || string(data) != "abc" {
		t.Fatalf("图片：%q %v", data, err)
	}
	entries, _ := os.ReadDir(images)
	if len(entries) != 1 {
		t.Errorf("图片目录里该只剩 img-1：%v", entries)
	}
}

// 草稿文件打开时没读出来：存草稿报错，草稿文件和已有的图片都不动。
func TestDraftsSaveLeavesUnreadableFileAlone(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, draftsFile), 0o700); err != nil {
		t.Fatal(err)
	}
	image := filepath.Join(dir, draftsDir, "img-1")
	if err := os.MkdirAll(filepath.Dir(image), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(image, []byte("abc"), 0o600); err != nil {
		t.Fatal(err)
	}
	d, err := OpenDrafts(dir)
	if err == nil {
		t.Fatal("草稿文件读不出来却没报错")
	}
	if err := d.Save(nil, func(string) []byte { return nil }); err == nil {
		t.Fatal("草稿文件没读出来，存草稿却没报错")
	}
	if data, err := os.ReadFile(image); err != nil || string(data) != "abc" {
		t.Fatalf("已有的图片被动了：%q %v", data, err)
	}
}
