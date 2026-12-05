package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/codexstore"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/klauspost/compress/zstd"
)

func TestCodexHarnessAndStorage(t *testing.T) {
	home := t.TempDir()
	e := newEnvAt(home, "zeta-test")
	codexDir := codexstore.Dir(home)
	sid := "019b1234-5678-7abc-def0-333333333333"

	rolloutPath := filepath.Join(codexDir, "sessions", "2026", "12", "05", "rollout-2026-12-05T12-00-00-"+sid+".jsonl.zst")
	if err := os.MkdirAll(filepath.Dir(rolloutPath), 0o755); err != nil {
		t.Fatal(err)
	}
	raw := strings.Join([]string{
		`{"ordinal":1,"timestamp":"2026-12-05T12:00:00Z","type":"session_meta","payload":{"id":"` + sid + `","cwd":"/repo/demo","timestamp":"2026-12-05T12:00:00Z"}}`,
		`{"ordinal":2,"timestamp":"2026-12-05T12:00:01Z","type":"turn_context","payload":{"model":"gpt-5.4","effort":"xhigh"}}`,
		`{"ordinal":3,"timestamp":"2026-12-05T12:00:02Z","type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"Audit codex storage"}]}}`,
		`{"ordinal":4,"timestamp":"2026-12-05T12:00:05Z","type":"response_item","payload":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"Storage audit complete"}]}}`,
	}, "\n") + "\n"

	enc, err := zstd.NewWriter(nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(rolloutPath, enc.EncodeAll([]byte(raw), nil), 0o644); err != nil {
		enc.Close()
		t.Fatal(err)
	}
	enc.Close()

	// Create an old log file for codex-logs storage cleanup.
	logPath := filepath.Join(codexDir, "log", "codex-old.log")
	if err := os.MkdirAll(filepath.Dir(logPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(logPath, []byte("old log data\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	oldTime := time.Now().Add(-2 * time.Hour)
	if err := os.Chtimes(logPath, oldTime, oldTime); err != nil {
		t.Fatal(err)
	}

	h := recordHarness(rolloutPath)
	if h.Name() != sessionproto.HarnessCodex {
		t.Fatalf("recordHarness = %q, want codex", h.Name())
	}
	if !h.holdsRecord(e, rolloutPath) || h.sessionID(rolloutPath) != sid {
		t.Fatalf("holdsRecord/sessionID failed for %s", rolloutPath)
	}
	if err := h.rename(rolloutPath, "Codex Renamed"); err != nil {
		t.Fatalf("rename: %v", err)
	}
	sum, ok, err := h.summarize(rolloutPath, nil)
	if err != nil || !ok || sum.title != "Codex Renamed" || sum.cwd != "/repo/demo" || sum.harness != sessionproto.HarnessCodex {
		t.Fatalf("summarize = %+v, %v, %v", sum, ok, err)
	}

	md, title, err := exportSession(rolloutPath, "en")
	if err != nil || title != "Codex Renamed" || !strings.Contains(md, "Storage audit complete") {
		t.Fatalf("exportSession = (%q, %q, %v)", title, md, err)
	}

	s := searcher{ctx: context.Background(), needle: "storage audit", lang: "en"}
	role, snip, found := h.search(s, rolloutPath)
	if !found || role != "assistant" || !strings.Contains(strings.ToLower(snip), "storage audit") {
		t.Fatalf("search = (%q, %q, %v)", role, snip, found)
	}

	// Storage scan & sessions & clean codex-logs.
	rep := scanStorage(e, nil)
	foundProj := false
	for _, p := range rep.Projects {
		if p.Dir == codexStorageProjectDir && p.Sessions == 1 && p.Cwd == "Codex" {
			foundProj = true
		}
	}
	if !foundProj {
		t.Fatalf("expected __codex__ project in scanStorage: %+v", rep.Projects)
	}
	pu, err := storageSessions(e, codexStorageProjectDir, nil)
	if err != nil || len(pu.Sessions) != 1 || pu.Sessions[0].ID != sid {
		t.Fatalf("storageSessions(__codex__) = %+v, %v", pu, err)
	}
	cl := cleanStorage(e, "codex-logs", nil)
	if cl.Removed != 1 || cl.Freed == 0 {
		t.Fatalf("cleanStorage(codex-logs) = %+v", cl)
	}
	if _, err := os.Stat(logPath); !os.IsNotExist(err) {
		t.Fatalf("expected %s to be deleted", logPath)
	}
}
