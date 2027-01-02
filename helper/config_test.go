package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/dzshzx/Zeta/helper/core"
	"github.com/dzshzx/Zeta/helper/harnesscfg"
	"github.com/dzshzx/Zeta/helper/harnessdef"
	"github.com/dzshzx/Zeta/helper/internal/configrpc"
	"github.com/dzshzx/Zeta/helper/internal/harness"
)

func configCall(t *testing.T, line string) (string, error) {
	t.Helper()
	var req serveRequest
	if err := json.Unmarshal([]byte(line), &req); err != nil {
		t.Fatal(err)
	}
	store := configrpc.NewStoreFor(os.Getenv("HOME"), "", func(h harnessdef.Harness, home string) harnesscfg.RelayOps {
		return harness.Of(h).RelayOps(home)
	})
	result, err := (configrpc.Handler{Store: store}).RequestContext(context.Background(), nil, core.Request{Method: req.Method, Raw: json.RawMessage(line)})
	if err != nil {
		return "", err
	}
	out, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	return string(out), nil
}

func mustConfig(t *testing.T, line string) string {
	t.Helper()
	out, err := configCall(t, line)
	if err != nil {
		t.Fatalf("%s: %v", line, err)
	}
	return out
}

func TestServeConfigConcurrentWrites(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	rules := []string{"command(echo a)", "command(echo b)", "command(echo c)", "command(echo d)"}
	var wg sync.WaitGroup
	for _, r := range rules {
		wg.Go(func() {
			_, _ = configCall(t, `{"method":"config.permissions.add","harness":"agy","behavior":"ask","rule":"`+r+`"}`)
		})
	}
	wg.Wait()
	out := mustConfig(t, `{"method":"config.permissions.read","harness":"agy"}`)
	for _, r := range rules {
		if !strings.Contains(out, r) {
			t.Errorf("%s lost: %s", r, out)
		}
	}
}

func readFileString(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestServeRoutesConfig(t *testing.T) {
	e := testEnv(t)
	inProcessCore(t, e, fastWatch)
	c := startServe(t, e, testIdle)
	c.send(`{"id":"a","method":"config.defaults.setModel","harness":"codex","value":"gpt-5.4"}`)
	r := c.next("zeta_reply")
	res, _ := r["result"].(obj)
	if r["id"] != "a" || r["ok"] != true || res["model"] != "gpt-5.4" {
		t.Fatalf("reply %v", r)
	}
	if !strings.Contains(readFileString(t, filepath.Join(e.Home, ".codex", "config.toml")), `gpt-5.4`) {
		t.Error("settings not written under the core's HOME")
	}
	c.send(`{"id":2,"method":"config.memory.readFile","harness":"agy","path":"/etc/passwd"}`)
	if r := c.next("zeta_reply"); r["ok"] != false || !strings.Contains(asString(r["error"]), "仅支持编辑") {
		t.Errorf("error reply %v", r)
	}
}
