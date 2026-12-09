package coreapi

import (
	"bytes"
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// methodName 是核心请求方法的样子：前缀是核心挂处理器的那几个（helper/corehandlers.go 的 newCoreHandler）。
var methodName = regexp.MustCompile(`^(conv|sessions|accounts|quota|system|storage|files|images|config|diag|phone)\.[A-Za-z_.]+$`)

// serverMethods 只扫 helper/corehandlers.go 挂载的 6 个 RPC 路由域（非测试源码），
// 且仅提取分发位置（switch case、方法表 map 键、Handle/HandleAsync 首参及 == 比较）里的核心方法字面量，
// 避免把推送事件名或无关包源码带入集合，也不因无关子包改动导致 coreapi 测试缓存失效。
func serverMethods(t *testing.T) map[string]bool {
	t.Helper()
	roots := []string{
		"../corehandlers.go",
		"../conv",
		"../internal/sessions",
		"../internal/acctrpc",
		"../internal/configrpc",
		"../internal/phonehub",
	}
	out := map[string]bool{}
	addLit := func(expr ast.Expr) {
		lit, ok := expr.(*ast.BasicLit)
		if !ok || lit.Kind != token.STRING {
			return
		}
		if s, err := strconv.Unquote(lit.Value); err == nil && methodName.MatchString(s) {
			out[s] = true
		}
	}
	fset := token.NewFileSet()
	parseOne := func(path string) error {
		file, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			return err
		}
		ast.Inspect(file, func(n ast.Node) bool {
			switch x := n.(type) {
			case *ast.CaseClause:
				for _, e := range x.List {
					addLit(e)
				}
			case *ast.KeyValueExpr:
				addLit(x.Key)
			case *ast.BinaryExpr:
				if x.Op == token.EQL || x.Op == token.NEQ {
					addLit(x.X)
					addLit(x.Y)
				}
			case *ast.CallExpr:
				if sel, ok := x.Fun.(*ast.SelectorExpr); ok &&
					(sel.Sel.Name == "Handle" || sel.Sel.Name == "HandleAsync") &&
					len(x.Args) > 0 {
					addLit(x.Args[0])
				}
			}
			return true
		})
		return nil
	}
	for _, root := range roots {
		info, err := os.Stat(root)
		if err != nil {
			t.Fatal(err)
		}
		if !info.IsDir() {
			if err := parseOne(root); err != nil {
				t.Fatal(err)
			}
			continue
		}
		entries, err := os.ReadDir(root)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range entries {
			if e.IsDir() || !strings.HasSuffix(e.Name(), ".go") || strings.HasSuffix(e.Name(), "_test.go") {
				continue
			}
			if err := parseOne(filepath.Join(root, e.Name())); err != nil {
				t.Fatal(err)
			}
		}
	}
	if len(out) == 0 {
		t.Fatal("helper 路由域里一个核心方法也没扫到")
	}
	return out
}

// apiMethods 是本包源码里（测试除外）作为调用参数出现的方法名（同时支持字面量与包内字符串常量）。
func apiMethods(t *testing.T) map[string]bool {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	var parsed []*ast.File
	consts := map[string]string{}
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(fset, f, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		parsed = append(parsed, file)
		for _, decl := range file.Decls {
			gd, ok := decl.(*ast.GenDecl)
			if !ok || gd.Tok != token.CONST {
				continue
			}
			for _, spec := range gd.Specs {
				vs, ok := spec.(*ast.ValueSpec)
				if !ok {
					continue
				}
				for i, name := range vs.Names {
					if i >= len(vs.Values) {
						continue
					}
					if lit, ok := vs.Values[i].(*ast.BasicLit); ok && lit.Kind == token.STRING {
						if s, err := strconv.Unquote(lit.Value); err == nil {
							consts[name.Name] = s
						}
					}
				}
			}
		}
	}
	out := map[string]bool{}
	for _, file := range parsed {
		ast.Inspect(file, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			for _, a := range call.Args {
				switch v := a.(type) {
				case *ast.BasicLit:
					if v.Kind == token.STRING {
						if s, err := strconv.Unquote(v.Value); err == nil && methodName.MatchString(s) {
							out[s] = true
						}
					}
				case *ast.Ident:
					if s, ok := consts[v.Name]; ok && methodName.MatchString(s) {
						out[s] = true
					}
				}
			}
			return true
		})
	}
	return out
}

// serverOnlyMethods 是服务端有意处理但不经 coreapi 封装的少数方法（例如兼容旧路由或仅内部直连）。
// 任何条目若已补进 coreapi 或已从服务端移除，测试会自动报错提示删掉过时豁免。
var serverOnlyMethods = map[string]string{
	"config.plugins.update": "当前由 hub/mobile/routes.go 直接透传，尚未在 coreapi 建强类型封装；补齐封装后删掉本条",
}

// TestMethodsMatchServerHandlers：双向核对 coreapi 封装与 helper 服务端路由一致。
func TestMethodsMatchServerHandlers(t *testing.T) {
	srv, api := serverMethods(t), apiMethods(t)
	if len(api) == 0 {
		t.Fatal("coreapi 里一个方法也没扫到")
	}
	for m := range api {
		if !srv[m] {
			t.Errorf("coreapi 调了 %s，但 helper 服务端源码里没有对应方法", m)
		}
	}
	for m := range srv {
		if api[m] {
			continue
		}
		if _, ok := serverOnlyMethods[m]; ok {
			continue
		}
		t.Errorf("helper 服务端注册了 %s，但 coreapi 里没有封装（若刻意不封装请登记 serverOnlyMethods 并写明原因）", m)
	}
	for m := range serverOnlyMethods {
		if !srv[m] {
			t.Errorf("serverOnlyMethods 里的 %s 在服务端已不存在，删掉这条过时豁免", m)
		}
		if api[m] {
			t.Errorf("serverOnlyMethods 里的 %s 已在 coreapi 封装，删掉这条过时豁免", m)
		}
	}
}

type configContractBundle struct {
	Defaults         Defaults         `json:"defaults"`
	Permissions      Permissions      `json:"permissions"`
	McpServer        McpServer        `json:"mcpServer"`
	McpStatus        McpStatus        `json:"mcpStatus"`
	AgySettings      AgySettings      `json:"agySettings"`
	AgySettingsDraft AgySettingsDraft `json:"agySettingsDraft"`
	CLIUpdate        ClaudeUpdate     `json:"cliUpdate"`
}

// TestCoreConfigContractFixtures 用黄金 JSON 样本与严格字段解码锁住经 "core" 透传的核心配置载荷形状。
func TestCoreConfigContractFixtures(t *testing.T) {
	autoCompact := true
	sample := configContractBundle{
		Defaults: Defaults{
			Model:              "claude-opus-4-6",
			PermissionMode:     "default",
			Efforts:            []ModelEffort{{Model: "claude-opus-4-6", Level: "high"}},
			Effort:             "medium",
			CompactWindow:      400_000,
			AutoCompactEnabled: &autoCompact,
		},
		Permissions: Permissions{
			Version: "0123456789abcdef",
			Rules:   []RuleView{{Rule: Rule{Behavior: Allow, Text: "Bash(git status)"}, Malformed: false}},
			Builtin: []ToolView{{
				Name: "Bash", Label: "Run commands", Example: "Bash(npm run test:*)",
				Rule: "Bash", Own: Allow, State: ToolState{Behavior: Allow, Specific: []Rule{}},
			}},
			BuiltinBulk: BulkPair{
				Enable: BulkChange{
					Add:     []Rule{{Behavior: Allow, Text: "Read"}},
					Remove:  []Rule{},
					Summary: "Add to Allow (1 rule): Read",
				},
				Disable: BulkChange{
					Add:     []Rule{{Behavior: Deny, Text: "Bash"}},
					Remove:  []Rule{{Behavior: Allow, Text: "Bash"}},
					Summary: "Add to Deny (1 rule): Bash",
				},
			},
			Servers: []ServerView{{
				Name: "github", Rule: "mcp__github", Scope: "user",
				State: ToolState{Specific: []Rule{}},
				Bulk: BulkPair{
					Enable:  BulkChange{Add: []Rule{{Behavior: Allow, Text: "mcp__github"}}, Remove: []Rule{}, Summary: "Add to Allow (1 rule): mcp__github"},
					Disable: BulkChange{Add: []Rule{{Behavior: Deny, Text: "mcp__github"}}, Remove: []Rule{}, Summary: "Add to Deny (1 rule): mcp__github"},
				},
			}},
			ServerTools: []ToolView{},
		},
		McpServer: McpServer{
			Name: "dup", Scope: "user", Type: "http", URL: "https://example.com/mcp",
			Args: []string{}, EnvKeys: []string{}, HeaderKeys: []string{},
			Bearer: true, AuthHeader: true, ShadowedBy: "local",
			State: &McpState{State: "shadowed", Issue: "已被本地配置中的同名服务器覆盖"},
		},
		McpStatus: McpStatus{
			Servers: map[string]McpState{
				"user/dup": {State: "shadowed", Issue: "已被本地配置中的同名服务器覆盖"},
			},
			Connectors: []McpConnector{{
				Name: "claude.ai Gmail", Label: "Gmail", State: McpState{State: "connected"},
			}},
		},
		AgySettings: AgySettings{
			ToolPermission:        "request-review",
			EnableTerminalSandbox: true,
			ArtifactReviewPolicy:  "agent-decides",
			UseG1Credits:          true,
			Orchestrator: AgyOrchestrator{
				Planner: "Gemini 3 Pro (High)", Executor: "Gemini 3 Flash",
				PlannerModel: "gemini-3-pro", PlannerEffort: "high", ExecutorModel: "gemini-3-flash",
			},
			SandboxProxy: AgySandboxProxy{
				HTTP: "http://127.0.0.1:7890", NoProxy: "localhost", Username: "alice", HasPassword: true,
			},
			TrustedWorkspaces:  []string{},
			CustomModelsConfig: "/tmp/models.json",
			GCP:                AgyGCP{Project: "p1", Location: "us-central1"},
		},
		AgySettingsDraft: AgySettingsDraft{
			EnableTerminalSandbox: true,
			ArtifactReviewPolicy:  "agent-decides",
			UseG1Credits:          true,
			Orchestrator: AgyOrchestratorDraft{
				PlannerModel: "gemini-3-pro", PlannerEffort: "high", ExecutorModel: "gemini-3-flash",
			},
			SandboxProxy: AgySandboxProxyDraft{
				HTTP: "http://127.0.0.1:7890", NoProxy: "localhost", Username: "alice",
			},
			TrustedWorkspaces:  []string{"/workspace"},
			CustomModelsConfig: "/tmp/models.json",
			GCP:                AgyGCP{Project: "p1", Location: "us-central1"},
		},
		CLIUpdate: ClaudeUpdate{
			OK: true, Before: "1.0.0", Version: "1.1.0", Output: "updated", Note: "已从 1.0.0 更新到 1.1.0",
		},
	}

	fixtureBytes, err := os.ReadFile(filepath.Join("testdata", "config_contract.json"))
	if err != nil {
		t.Fatal(err)
	}
	gotBytes, err := json.Marshal(sample)
	if err != nil {
		t.Fatal(err)
	}
	var want, got any
	if err := json.Unmarshal(fixtureBytes, &want); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(gotBytes, &got); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(want, got) {
		t.Fatalf("config_contract.json mismatch:\nwant: %s\ngot:  %s", fixtureBytes, gotBytes)
	}

	var decoded configContractBundle
	dec := json.NewDecoder(bytes.NewReader(fixtureBytes))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&decoded); err != nil {
		t.Fatalf("strict decode config_contract.json: %v", err)
	}
	if !reflect.DeepEqual(sample, decoded) {
		t.Fatalf("round-trip mismatch:\nwant: %+v\ngot:  %+v", sample, decoded)
	}
}
