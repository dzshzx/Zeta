package mobile

import (
	"encoding/json"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/hub/hubtest"
)

func decodePatchMap(t *testing.T, req hubtest.Call) map[string]any {
	t.Helper()
	var body struct {
		Harness string         `json:"harness"`
		Patch   map[string]any `json:"patch"`
	}
	if err := json.Unmarshal([]byte(req.JSON()), &body); err != nil {
		t.Fatalf("decode call %s: %v", req.JSON(), err)
	}
	if body.Harness != "agy" {
		t.Fatalf("expected harness=agy, got %q in %s", body.Harness, req.JSON())
	}
	return body.Patch
}

func TestAgySettingsReadNormalizesWorkspacesAndOfflineError(t *testing.T) {
	c, d := newCore(t)
	var seen hubtest.Call
	id := addAnswering(t, c, d, func(req hubtest.Call) (json.RawMessage, error) {
		if req.Method == "config.agy.settings.read" {
			seen = req
			return json.RawMessage(`{"toolPermission":"request-review","enableTerminalSandbox":true,"sandboxProxy":{"http":"http://127.0.0.1:7890","hasPassword":true},"orchestrator":{"planner":"Gemini 4 Neon (High)","plannerModel":"gemini-4-neon","plannerEffort":"high"}}`), nil
		}
		return json.RawMessage(`{}`), nil
	})

	raw := c.Call("claudecfg.agy.read", json.RawMessage(`{"backend":"`+id+`"}`))
	if !strings.Contains(string(raw), `"trustedWorkspaces":[]`) {
		t.Fatalf("expected non-null empty trustedWorkspaces array, got %s", raw)
	}
	var got coreapi.AgySettings
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatalf("unmarshal agy settings: %v (%s)", err, raw)
	}
	if seen.Method != "config.agy.settings.read" || seen.Str("harness") != "agy" {
		t.Fatalf("unexpected core read call: method=%q json=%s", seen.Method, seen.JSON())
	}
	if !got.EnableTerminalSandbox || !got.SandboxProxy.HasPassword || got.Orchestrator.PlannerModel != "gemini-4-neon" || got.Orchestrator.PlannerEffort != "high" {
		t.Fatalf("unexpected read result: %+v", got)
	}

	if errOut := string(c.Call("claudecfg.agy.read", json.RawMessage(`{"backend":"missing"}`))); !strings.Contains(errOut, `"error"`) {
		t.Fatalf("expected error for missing device, got %s", errOut)
	}
}

func TestAgySettingsUpdateWorkspacesNilVsEmpty(t *testing.T) {
	c, d := newCore(t)
	var (
		mu    sync.Mutex
		calls []hubtest.Call
	)
	id := addAnswering(t, c, d, func(req hubtest.Call) (json.RawMessage, error) {
		if req.Method == "config.agy.settings.update" {
			mu.Lock()
			calls = append(calls, req)
			mu.Unlock()
			return json.RawMessage(`{"enableTerminalSandbox":true,"trustedWorkspaces":[]}`), nil
		}
		return json.RawMessage(`{}`), nil
	})

	// 1. 省略 trustedWorkspaces（nil）时，不得下发该字段，保持原列表不动。
	call[coreapi.AgySettings](t, c, "claudecfg.agy.update", map[string]any{
		"backend": id,
		"patch":   map[string]any{"enableTerminalSandbox": true},
	})
	// 2. 显式传空数组 [] 时，必须透传 [] 以清空可信工作区。
	call[coreapi.AgySettings](t, c, "claudecfg.agy.update", map[string]any{
		"backend": id,
		"patch":   map[string]any{"trustedWorkspaces": []string{}},
	})
	// 3. 传非空数组时透传具体列表。
	call[coreapi.AgySettings](t, c, "claudecfg.agy.update", map[string]any{
		"backend": id,
		"patch":   map[string]any{"trustedWorkspaces": []string{"/w/a", "/w/b"}},
	})

	mu.Lock()
	defer mu.Unlock()
	if len(calls) != 3 {
		t.Fatalf("expected 3 update calls, got %d", len(calls))
	}

	patch0 := decodePatchMap(t, calls[0])
	if _, exists := patch0["trustedWorkspaces"]; exists {
		t.Fatalf("trustedWorkspaces should be omitted when nil: %v", patch0)
	}
	if patch0["enableTerminalSandbox"] != true {
		t.Fatalf("expected enableTerminalSandbox=true: %v", patch0)
	}

	patch1 := decodePatchMap(t, calls[1])
	ws1, ok := patch1["trustedWorkspaces"].([]any)
	if !ok || len(ws1) != 0 {
		t.Fatalf("expected explicit empty trustedWorkspaces [], got %#v", patch1["trustedWorkspaces"])
	}

	patch2 := decodePatchMap(t, calls[2])
	ws2, ok := patch2["trustedWorkspaces"].([]any)
	if !ok || !slices.Equal([]any{"/w/a", "/w/b"}, ws2) {
		t.Fatalf("expected [/w/a /w/b], got %#v", patch2["trustedWorkspaces"])
	}
}

func TestAgySettingsUpdateClearPasswordAndOrchestratorPairing(t *testing.T) {
	c, d := newCore(t)
	var (
		mu    sync.Mutex
		calls []hubtest.Call
	)
	id := addAnswering(t, c, d, func(req hubtest.Call) (json.RawMessage, error) {
		if req.Method == "config.agy.settings.update" {
			mu.Lock()
			calls = append(calls, req)
			mu.Unlock()
			return json.RawMessage(`{"trustedWorkspaces":[],"sandboxProxy":{"hasPassword":false}}`), nil
		}
		return json.RawMessage(`{}`), nil
	})

	// 1. 常规代理保存不含密码字段与 clearPassword。
	call[coreapi.AgySettings](t, c, "claudecfg.agy.update", map[string]any{
		"backend": id,
		"patch": map[string]any{
			"sandboxProxy": map[string]any{
				"http":     "http://127.0.0.1:7890",
				"https":    "",
				"noProxy":  "localhost",
				"username": "alice",
			},
			"gcp": map[string]any{"project": "p1", "location": "us-central1"},
		},
	})
	// 2. 显式清除密码只发 clearPassword: true。
	call[coreapi.AgySettings](t, c, "claudecfg.agy.update", map[string]any{
		"backend": id,
		"patch": map[string]any{
			"sandboxProxy": map[string]any{"clearPassword": true},
		},
	})
	// 3. 编排双模型思考强度成对携带 model + effort；清空模型时保留空串字段。
	call[coreapi.AgySettings](t, c, "claudecfg.agy.update", map[string]any{
		"backend": id,
		"patch": map[string]any{
			"orchestrator": map[string]any{
				"plannerModel":  "gemini-4-neon",
				"plannerEffort": "high",
				"executorModel": "",
			},
		},
	})

	mu.Lock()
	defer mu.Unlock()
	if len(calls) != 3 {
		t.Fatalf("expected 3 update calls, got %d", len(calls))
	}

	proxy0, _ := decodePatchMap(t, calls[0])["sandboxProxy"].(map[string]any)
	if proxy0["http"] != "http://127.0.0.1:7890" || proxy0["https"] != "" || proxy0["username"] != "alice" {
		t.Fatalf("unexpected proxy0: %#v", proxy0)
	}
	if _, hasPass := proxy0["password"]; hasPass {
		t.Fatalf("password should be omitted on regular save: %#v", proxy0)
	}
	if _, hasClear := proxy0["clearPassword"]; hasClear {
		t.Fatalf("clearPassword should be omitted on regular save: %#v", proxy0)
	}

	proxy1, _ := decodePatchMap(t, calls[1])["sandboxProxy"].(map[string]any)
	if proxy1["clearPassword"] != true || len(proxy1) != 1 {
		t.Fatalf("expected only clearPassword:true, got %#v", proxy1)
	}

	orch2, _ := decodePatchMap(t, calls[2])["orchestrator"].(map[string]any)
	if orch2["plannerModel"] != "gemini-4-neon" || orch2["plannerEffort"] != "high" {
		t.Fatalf("expected paired planner model+effort, got %#v", orch2)
	}
	execVal, execPresent := orch2["executorModel"]
	if !execPresent || execVal != "" {
		t.Fatalf("expected explicit empty executorModel for clearing, got present=%v val=%#v", execPresent, execVal)
	}
}
