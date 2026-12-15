package hub

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/hub/hubtest"
)

func TestHubFileClientStatReadAndDownload(t *testing.T) {
	f := newChatFixture(t)
	payload := []byte("%PDF-1.7\nsample pdf bytes")
	f.devices.DownloadFiles = map[string][]byte{
		"/home/box/report.pdf": payload,
		"/home/box/empty.html": {},
	}
	f.devices.Handle("files.stat", func(_ *hubtest.ChatLink, c hubtest.Call) (json.RawMessage, error) {
		return json.Marshal(coreapi.FileStat{
			Path: c.Str("path"),
			Name: "report.pdf",
			Size: int64(len(payload)),
			Kind: coreapi.ArtifactPDF,
			Mime: "application/pdf",
		})
	})

	f.devices.Handle("files.ls", func(_ *hubtest.ChatLink, c hubtest.Call) (json.RawMessage, error) {
		if c.Params["dirs_only"] == true {
			return nil, errors.New("文件树不应只请求目录")
		}
		return json.Marshal(coreapi.Listing{Path: c.Str("path"), Total: 2001, Truncated: true, Entries: []coreapi.DirEntry{{Name: "src", Dir: true, Kind: "dir"}, {Name: "report.pdf", Kind: "file"}}})
	})
	fc := f.hub.FileClient(f.id)
	list, err := fc.ListDir(t.Context(), "/home/box")
	if err != nil || list.Path != "/home/box" || len(list.Entries) != 2 || !list.Entries[0].Dir || list.Entries[1].Name != "report.pdf" || !list.Truncated || list.Total != 2001 {
		t.Fatalf("主机目录内容或截断状态丢失：%+v %v", list, err)
	}
	stat, err := fc.Stat(context.Background(), "/home/box/report.pdf")
	if err != nil {
		t.Fatalf("Stat: %v", err)
	}
	if stat.Kind != coreapi.ArtifactPDF || stat.Size != int64(len(payload)) {
		t.Fatalf("unexpected stat: %+v", stat)
	}

	empty, err := fc.ReadBytes(t.Context(), "/home/box/empty.html", 0)
	if err != nil || empty == nil || len(empty) != 0 {
		t.Fatalf("未保留空文件：%#v %v", empty, err)
	}

	gotBytes, err := fc.ReadBytes(context.Background(), "/home/box/report.pdf", 0)
	if err != nil || !bytes.Equal(gotBytes, payload) {
		t.Fatalf("ReadBytes: %v, len=%d", err, len(gotBytes))
	}

	localDest := filepath.Join(t.TempDir(), "downloads", "report.pdf")
	n, err := fc.DownloadTo(context.Background(), "/home/box/report.pdf", localDest, 0, nil)
	if err != nil || n != int64(len(payload)) {
		t.Fatalf("DownloadTo: n=%d err=%v", n, err)
	}
	saved, err := os.ReadFile(localDest)
	if err != nil || !bytes.Equal(saved, payload) {
		t.Fatalf("saved file mismatch: %v", err)
	}

	if _, err := fc.ReadBytes(context.Background(), "/home/box/report.pdf", 4); !errors.Is(err, hostlink.ErrTooLarge) {
		t.Fatalf("expected ErrTooLarge, got %v", err)
	}
}
