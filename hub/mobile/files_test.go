package mobile

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/hub/hubtest"
)

func TestMobileFilesArchiveRPCs(t *testing.T) {
	c, d := newCore(t)
	devID := addDevice(t, c, d)

	d.Handle("files.archive_ls", func(_ *hubtest.ChatLink, req hubtest.Call) (json.RawMessage, error) {
		return json.Marshal(coreapi.ArchiveListing{
			Path:   req.Str("path"),
			Format: "zip",
			Total:  2,
			Entries: []coreapi.ArchiveEntry{
				{Path: "src", Dir: true},
				{Path: "src/app.go", Size: 11, Kind: coreapi.ArtifactText, Mime: "text/plain; charset=utf-8"},
			},
		})
	})
	d.ArchiveEntries = map[string]map[string][]byte{
		"/home/box/bundle.zip": {
			"src/app.go": []byte("package app"),
		},
	}

	got := call[coreapi.ArchiveListing](t, c, "files.archive_ls", map[string]any{
		"backend": devID,
		"path":    "/home/box/bundle.zip",
	})
	if got.Format != "zip" || len(got.Entries) != 2 || got.Entries[1].Path != "src/app.go" {
		t.Fatalf("files.archive_ls = %+v", got)
	}

	local := filepath.Join(t.TempDir(), "app.go")
	rep := call[fileDownloadReply](t, c, "files.archive_entry", map[string]any{
		"backend": devID,
		"path":    "/home/box/bundle.zip",
		"entry":   "src/app.go",
		"local":   local,
	})
	if rep.Bytes != 11 {
		t.Fatalf("files.archive_entry bytes = %d, want 11", rep.Bytes)
	}
	data, err := os.ReadFile(local)
	if err != nil || string(data) != "package app" {
		t.Fatalf("extracted file = %q, err=%v", data, err)
	}

	if msg := failure(c, "files.archive_ls", `{"backend":"`+devID+`"}`); msg == "" {
		t.Fatal("files.archive_ls missing path should fail")
	}
	if msg := failure(c, "files.archive_entry", `{"backend":"`+devID+`","path":"/a.zip"}`); msg == "" {
		t.Fatal("files.archive_entry missing entry/local should fail")
	}
}

func TestMobileFilesListRPC(t *testing.T) {
	c, d := newCore(t)
	devID := addDevice(t, c, d)

	d.Handle("files.ls", func(_ *hubtest.ChatLink, req hubtest.Call) (json.RawMessage, error) {
		return json.Marshal(coreapi.Listing{
			Path:  req.Str("path"),
			Total: 2,
			Entries: []coreapi.DirEntry{
				{Name: "src", Dir: true, Kind: "dir"},
				{Name: "README.md", Dir: false, Kind: "file", Size: 128, Mtime: 1700000000},
			},
		})
	})

	got := call[coreapi.Listing](t, c, "files.ls", map[string]any{
		"backend": devID,
		"path":    "/home/box/repo",
	})
	if got.Path != "/home/box/repo" || got.Total != 2 || len(got.Entries) != 2 {
		t.Fatalf("files.ls = %+v", got)
	}
	if !got.Entries[0].Dir || got.Entries[0].Name != "src" || got.Entries[1].Name != "README.md" {
		t.Fatalf("files.ls entries = %+v", got.Entries)
	}

	if msg := failure(c, "files.ls", `{"backend":"`+devID+`"}`); msg == "" {
		t.Fatal("files.ls missing path should fail")
	}
}
