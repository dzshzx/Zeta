package configrpc

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/claudecfg"
	"github.com/dzshzx/Zeta/helper/core"
	"github.com/dzshzx/Zeta/helper/harnessdef"
	"github.com/dzshzx/Zeta/helper/internal/harness"
)

func newTestConfigStore(home string) *claudecfg.Store {
	return NewStoreFor(home, "", func(h harnessdef.Harness, home string) claudecfg.RelayOps {
		return harness.Of(h).RelayOps(home)
	})
}

func callConfig(t *testing.T, store *claudecfg.Store, line string) (string, error) {
	t.Helper()
	var hdr struct {
		Method string `json:"method"`
	}
	if err := json.Unmarshal([]byte(line), &hdr); err != nil {
		t.Fatal(err)
	}
	result, err := Handle(context.Background(), store, hdr.Method, json.RawMessage(line))
	if err != nil {
		return "", err
	}
	out, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	return string(out), nil
}

func mustCallConfig(t *testing.T, store *claudecfg.Store, line string) string {
	t.Helper()
	out, err := callConfig(t, store, line)
	if err != nil {
		t.Fatalf("%s: %v", line, err)
	}
	return out
}

func writeConfigFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func readConfigFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestServeConfigMethods(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	store := newTestConfigStore(home)
	writeConfigFile(t, filepath.Join(home, ".claude", "settings.json"), `{"theme":"dark"}`)
	writeConfigFile(t, filepath.Join(home, ".claude", "CLAUDE.md"), "回答用中文\n")

	if out := mustCallConfig(t, store, `{"id":1,"method":"config.defaults.setModel","value":"opus"}`); !strings.Contains(out, `"model":"opus"`) {
		t.Errorf("defaults %s", out)
	}
	if out := mustCallConfig(t, store, `{"id":2,"method":"config.defaults.setEffort","model":"claude-opus-5-5","value":"max"}`); !strings.Contains(out, `"efforts":[{"model":"claude-opus-5-5","level":"max"}]`) {
		t.Errorf("effort %s", out)
	}
	if out := mustCallConfig(t, store, `{"id":3,"method":"config.defaults.setPermissionMode","value":"bypassPermissions"}`); !strings.Contains(out, `"permissionMode":"bypassPermissions"`) {
		t.Errorf("bypass: %s", out)
	}
	if strings.Contains(mustCallConfig(t, store, `{"id":3,"method":"config.defaults.read"}`), "toolPermission") {
		t.Error("Claude Code 的默认值不该有 toolPermission")
	}
	if _, err := callConfig(t, store, `{"id":3,"method":"config.defaults.setToolPermission","value":"strict"}`); err == nil {
		t.Error("Claude Code 设默认工具放行应出错")
	}
	writeConfigFile(t, filepath.Join(home, ".gemini", "antigravity-cli", "settings.json"), `{"agentMode":"plan"}`)
	if out := mustCallConfig(t, store, `{"id":3,"method":"config.defaults.setToolPermission","harness":"agy","value":"always-proceed"}`); !strings.Contains(out, `"toolPermission":"always-proceed"`) || !strings.Contains(out, `"permissionMode":"plan"`) {
		t.Errorf("agy 默认工具放行：%s", out)
	}

	out := mustCallConfig(t, store, `{"id":4,"method":"config.memory.read","cwd":"`+home+`"}`)
	var mem struct {
		Instructions struct {
			Path   string
			Exists bool
		}
		Projects []struct{ Key string }
	}
	if err := json.Unmarshal([]byte(out), &mem); err != nil || !mem.Instructions.Exists || len(mem.Projects) != 1 {
		t.Fatalf("memory %s %v", out, err)
	}
	doc := mustCallConfig(t, store, `{"id":5,"method":"config.memory.readFile","path":"`+mem.Instructions.Path+`"}`)
	var d struct{ Content, SHA string }
	_ = json.Unmarshal([]byte(doc), &d)
	if d.Content != "回答用中文\n" {
		t.Fatalf("file %s", doc)
	}
	write := func(sha string) string {
		line, _ := json.Marshal(map[string]any{"id": 6, "method": "config.memory.writeFile", "path": mem.Instructions.Path, "content": "新的", "sha": sha})
		return mustCallConfig(t, store, string(line))
	}
	if out := write("stale"); out != `{"conflict":true}` {
		t.Errorf("conflict %s", out)
	}
	if out := write(d.SHA); !strings.HasPrefix(out, `{"sha":"`) {
		t.Errorf("write %s", out)
	}

	var zb bytes.Buffer
	zw := zip.NewWriter(&zb)
	f, _ := zw.Create("pdf/SKILL.md")
	_, _ = f.Write([]byte("---\nname: pdf\ndescription: 处理 PDF\n---\n"))
	_ = zw.Close()
	line := `{"id":7,"method":"config.skills.import","fileName":"pdf.zip","zip":"` + base64.StdEncoding.EncodeToString(zb.Bytes()) + `"}`
	if out := mustCallConfig(t, store, line); !strings.Contains(out, `"name":"pdf"`) || !strings.Contains(out, `"enabled":true`) {
		t.Errorf("import %s", out)
	}
	mustCallConfig(t, store, `{"id":8,"method":"config.skills.setEnabled","name":"pdf","enabled":false}`)
	if out := mustCallConfig(t, store, `{"id":9,"method":"config.skills.list"}`); !strings.Contains(out, `"enabled":false`) {
		t.Errorf("skills %s", out)
	}

	if out := mustCallConfig(t, store, `{"id":10,"method":"config.agents.save","original":null,"draft":{"name":"rev","description":"审查","tools":null,"prompt":"p"}}`); out != `{"file":"rev.md"}` {
		t.Errorf("agent %s", out)
	}
	if out := mustCallConfig(t, store, `{"id":11,"method":"config.agents.list"}`); !strings.Contains(out, `"file":"rev.md"`) || !strings.Contains(out, `"tools":null`) {
		t.Errorf("agents %s", out)
	}

	out = mustCallConfig(t, store, `{"id":12,"method":"config.permissions.add","behavior":"deny","rule":"Bash(rm:*)"}`)
	if !strings.Contains(out, `"rules":[{"behavior":"deny","rule":"Bash(rm:*)","malformed":false}]`) {
		t.Errorf("permissions %s", out)
	}
	out = mustCallConfig(t, store, `{"id":13,"method":"config.permissions.bulk","group":{"tools":["Bash"]},"enable":true}`)
	if !strings.Contains(out, `{"behavior":"allow","rule":"Bash","malformed":false}`) || strings.Contains(out, "rm:*") {
		t.Errorf("bulk %s", out)
	}
	if out := mustCallConfig(t, store, `{"id":14,"method":"config.mcp.list"}`); out != `[]` {
		t.Errorf("mcp %s", out)
	}

	for _, bad := range []string{
		`{"id":1,"method":"config.nope"}`,
		`{"id":1,"method":"config.memory.readFile","path":"` + home + `/.bashrc"}`,
		`{"id":1,"method":"config.permissions.add","behavior":"maybe","rule":"Bash"}`,
		`{"id":1,"method":"config.defaults.setCompactWindow","value":"big"}`,
	} {
		if _, err := callConfig(t, store, bad); err == nil {
			t.Errorf("%s accepted", bad)
		}
	}
	if !strings.Contains(readConfigFile(t, filepath.Join(home, ".claude", "settings.json")), `"theme": "dark"`) {
		t.Error("theme lost")
	}
}

func TestConfigRPCNewMethodsAndIsolation(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	store := newTestConfigStore(home)
	writeConfigFile(t, filepath.Join(home, ".gemini", "config", "hooks.json"), `{"agy-hook":{"SessionStart":[{"type":"command","command":"echo agy"}]}}`)

	if out := mustCallConfig(t, store, `{"id":1,"method":"config.hooks.read"}`); strings.Contains(out, "agy-hook") {
		t.Fatalf("claude hooks leaked agy hook: %s", out)
	}
	out := mustCallConfig(t, store, `{"id":2,"method":"config.hooks.save","draft":{"scope":"user","event":"PreToolUse","matcher":"Bash","command":"echo ok"}}`)
	if !strings.Contains(out, `"name":"PreToolUse#1"`) {
		t.Fatalf("save claude hook: %s", out)
	}

	if out := mustCallConfig(t, store, `{"id":3,"method":"config.defaults.setAutoCompact","value":false}`); !strings.Contains(out, `"autoCompactEnabled":false`) {
		t.Fatalf("setAutoCompact: %s", out)
	}
	mustCallConfig(t, store, `{"id":4,"method":"config.memory.setAutoDream","on":true}`)
	if out := mustCallConfig(t, store, `{"id":5,"method":"config.memory.read"}`); !strings.Contains(out, `"autoDream":true`) {
		t.Fatalf("memory autoDream: %s", out)
	}

	out = mustCallConfig(t, store, `{"id":6,"method":"config.permissions.setAutoMode","autoMode":{"allow":["git status"],"hard_deny":["rm -rf"]}}`)
	if !strings.Contains(out, `"hard_deny":["rm -rf"]`) {
		t.Fatalf("setAutoMode: %s", out)
	}
	out = mustCallConfig(t, store, `{"id":7,"method":"config.permissions.setAdditionalDirectories","directories":["/opt/a"]}`)
	if !strings.Contains(out, `"additionalDirectories":["/opt/a"]`) {
		t.Fatalf("setAdditionalDirectories: %s", out)
	}
	out = mustCallConfig(t, store, `{"id":8,"method":"config.permissions.setDisableBypassPermissions","value":"disable"}`)
	if !strings.Contains(out, `"disableBypassPermissionsMode":"disable"`) {
		t.Fatalf("setDisableBypassPermissions: %s", out)
	}
}

func TestConfigRPCMethodTimeoutsAndCancel(t *testing.T) {
	for _, slow := range []string{
		"config.plugins.list",
		"config.plugins.setEnabled",
		"config.plugins.install",
		"config.plugins.uninstall",
		"config.plugins.update",
		"config.mcp.list",
		"config.mcp.status",
		"config.skills.import",
		"config.phone_mcp.install",
		"config.peer_mcp.status",
		"config.models.read",
		"config.agy.settings.read",
		"config.agy.settings.update",
	} {
		if got := methodTimeout(slow); got != slowCallTimeout {
			t.Errorf("methodTimeout(%q) = %v, want %v", slow, got, slowCallTimeout)
		}
	}
	for _, fast := range []string{
		"config.defaults.read",
		"config.memory.read",
		"config.skills.list",
		"config.agents.list",
		"config.permissions.read",
		"config.hooks.read",
		"config.sidecars.list",
	} {
		if got := methodTimeout(fast); got != defaultCallTimeout {
			t.Errorf("methodTimeout(%q) = %v, want %v", fast, got, defaultCallTimeout)
		}
	}

	origSlow, origDef := slowCallTimeout, defaultCallTimeout
	slowCallTimeout = 40 * time.Millisecond
	defaultCallTimeout = 40 * time.Millisecond
	t.Cleanup(func() {
		slowCallTimeout = origSlow
		defaultCallTimeout = origDef
	})

	canceled := make(chan error, 2)
	store := NewStoreFor(t.TempDir(), "", func(harnessdef.Harness, string) claudecfg.RelayOps {
		return claudecfg.RelayOps{
			ReadCatalog: func(ctx context.Context) (claudecfg.ModelCatalog, error) {
				<-ctx.Done()
				canceled <- ctx.Err()
				return claudecfg.ModelCatalog{}, ctx.Err()
			},
			DefaultModel: func(ctx context.Context) (string, error) {
				<-ctx.Done()
				canceled <- ctx.Err()
				return "", ctx.Err()
			},
		}
	})
	h := Handler{Store: store}
	for _, method := range []string{"config.models.read", "config.defaults.read"} {
		_, err := h.Request(nil, core.Request{Method: method})
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("%s err = %v, want DeadlineExceeded", method, err)
		}
		select {
		case perr := <-canceled:
			if !errors.Is(perr, context.DeadlineExceeded) {
				t.Fatalf("%s ctx err = %v, want DeadlineExceeded", method, perr)
			}
		case <-time.After(time.Second):
			t.Fatalf("超时后 %s 上下文未取消", method)
		}
	}
}

func TestConfigRPCGoneAndDrainCancelAsync(t *testing.T) {
	started := make(chan struct{}, 2)
	canceled := make(chan struct{}, 2)

	store := NewStoreFor(t.TempDir(), "", func(harnessdef.Harness, string) claudecfg.RelayOps {
		return claudecfg.RelayOps{
			ReadCatalog: func(ctx context.Context) (claudecfg.ModelCatalog, error) {
				started <- struct{}{}
				<-ctx.Done()
				canceled <- struct{}{}
				return claudecfg.ModelCatalog{}, ctx.Err()
			},
		}
	})
	h := Handler{Store: store}
	var mux core.Mux
	mux.HandleAsync("config.", h)

	sock := filepath.Join(t.TempDir(), "core.sock")
	lock := sock + ".lock"
	srv, err := core.Listen(core.Paths{Socket: sock, Lock: lock}, core.Info{})
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancelSrv := context.WithCancel(context.Background())
	defer cancelSrv()
	srvDone := make(chan error, 1)
	go func() {
		srvDone <- srv.Serve(ctx, &mux, time.Hour)
	}()

	// 1. 客户端断开触发 Gone(c)，立即取消在途请求
	conn1, err := net.Dial("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := conn1.Write([]byte("{\"id\":1,\"method\":\"config.models.read\"}\n")); err != nil {
		t.Fatal(err)
	}
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("未收到第一次 ReadCatalog 调用")
	}
	_ = conn1.Close()
	select {
	case <-canceled:
	case <-time.After(2 * time.Second):
		t.Fatal("客户端断开后未立即取消 configrpc 上下文")
	}

	// 2. Drain 时立即取消在途请求，确保 async.Drain() 不卡死
	conn2, err := net.Dial("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	defer conn2.Close()
	if _, err := conn2.Write([]byte("{\"id\":2,\"method\":\"config.models.read\"}\n")); err != nil {
		t.Fatal(err)
	}
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("未收到第二次 ReadCatalog 调用")
	}
	cancelSrv()
	select {
	case <-canceled:
	case <-time.After(2 * time.Second):
		t.Fatal("Serve 退出 Drain 未取消在途 configrpc 上下文")
	}
	select {
	case err := <-srvDone:
		if err != nil {
			t.Fatalf("Serve 返回错误：%v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("async.Drain() 卡死未及时返回")
	}
}

func TestHandlerCancelsImmediatelyWhenClientAlreadyClosed(t *testing.T) {
	called := make(chan struct{}, 1)
	store := NewStoreFor(t.TempDir(), "", func(harnessdef.Harness, string) claudecfg.RelayOps {
		return claudecfg.RelayOps{
			ReadCatalog: func(ctx context.Context) (claudecfg.ModelCatalog, error) {
				called <- struct{}{}
				return claudecfg.ModelCatalog{}, ctx.Err()
			},
		}
	})
	h := Handler{Store: store}
	var mux core.Mux
	mux.HandleAsync("config.", h)

	// 先通过真实 Server 让一个 Client 经历 hangUp + Gone，拿到已关闭的 *core.Client。
	sock := filepath.Join(t.TempDir(), "closed.sock")
	srv, err := core.Listen(core.Paths{Socket: sock, Lock: sock + ".lock"}, core.Info{})
	if err != nil {
		t.Fatal(err)
	}
	gotClient := make(chan *core.Client, 1)
	goneDone := make(chan struct{})
	probe := &captureClientHandler{
		onReq: func(c *core.Client) {
			select {
			case gotClient <- c:
			default:
			}
		},
		onGone: func() { close(goneDone) },
	}
	ctx, cancelSrv := context.WithCancel(context.Background())
	defer cancelSrv()
	go func() { _ = srv.Serve(ctx, probe, time.Hour) }()

	conn, err := net.Dial("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = conn.Write([]byte("{\"id\":1,\"method\":\"ping\"}\n"))
	closedClient := <-gotClient
	_ = conn.Close()
	<-goneDone
	cancelSrv()

	if closedClient.Context().Err() == nil {
		t.Fatal("断连后的 Client.Context() 应已取消")
	}
	if _, err := mux.Request(closedClient, core.Request{Method: "config.models.read"}); !errors.Is(err, context.Canceled) {
		t.Fatalf("已断开客户端的请求应立即返回 context.Canceled，实得 %v", err)
	}
	select {
	case <-called:
		t.Fatal("已断开客户端不应进入实际 Handle 执行")
	default:
	}
	if !mux.Idle() {
		t.Fatal("提前取消后 Mux.Idle() 应为 true")
	}
}

type captureClientHandler struct {
	onReq  func(*core.Client)
	onGone func()
}

func (h *captureClientHandler) Request(c *core.Client, _ core.Request) (any, error) {
	if h.onReq != nil {
		h.onReq(c)
	}
	return "ok", nil
}
func (h *captureClientHandler) Gone(*core.Client) {
	if h.onGone != nil {
		h.onGone()
	}
}
func (h *captureClientHandler) Idle() bool { return true }
