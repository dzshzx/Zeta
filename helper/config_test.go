package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/dzshzx/Zeta/helper/claudecfg"
	"github.com/dzshzx/Zeta/helper/harnessdef"
	"github.com/dzshzx/Zeta/helper/internal/configrpc"
	"github.com/dzshzx/Zeta/helper/internal/harness"
)

// config.*：参数和 id、method 平级写在请求那一行里，结果编成 JSON 就是回复的 result。在临时 HOME 里真读写。

// configCall 发一行请求，返回 result 编成的 JSON。
func configCall(t *testing.T, line string) (string, error) {
	t.Helper()
	var req serveRequest
	if err := json.Unmarshal([]byte(line), &req); err != nil {
		t.Fatal(err)
	}
	store := configrpc.NewStoreFor(os.Getenv("HOME"), "", func(h harnessdef.Harness, home string) claudecfg.RelayOps {
		return harness.Of(h).RelayOps(home)
	})
	result, err := configrpc.Handle(context.Background(), store, req.Method, json.RawMessage(line))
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

// 同时改 settings.json 的请求各自按校验值写回，撞上了重做，一个都不丢。
func TestServeConfigConcurrentWrites(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	rules := []string{"Bash(a:*)", "Bash(b:*)", "Bash(c:*)", "Bash(d:*)"}
	var wg sync.WaitGroup
	for _, r := range rules {
		wg.Go(func() {
			_, _ = configCall(t, `{"method":"config.permissions.add","behavior":"ask","rule":"`+r+`"}`)
		})
	}
	wg.Wait()
	out := mustConfig(t, `{"method":"config.permissions.read"}`)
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

// 经 serve 到核心：config. 的请求各自回复，结果在 result 里。
func TestServeRoutesConfig(t *testing.T) {
	e := testEnv(t)
	inProcessCore(t, e, fastWatch)
	c := startServe(t, e, testIdle)
	c.send(`{"id":"a","method":"config.defaults.setModel","value":"sonnet"}`)
	r := c.next("zeta_reply")
	res, _ := r["result"].(obj)
	if r["id"] != "a" || r["ok"] != true || res["model"] != "sonnet" {
		t.Fatalf("reply %v", r)
	}
	if !strings.Contains(readFileString(t, filepath.Join(e.Home, ".claude", "settings.json")), `"model": "sonnet"`) {
		t.Error("settings not written under the core's HOME")
	}
	c.send(`{"id":2,"method":"config.memory.readFile","path":"/etc/passwd"}`)
	if r := c.next("zeta_reply"); r["ok"] != false || !strings.Contains(asString(r["error"]), "仅支持编辑") {
		t.Errorf("error reply %v", r)
	}
}
