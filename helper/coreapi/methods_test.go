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
	"slices"
	"strconv"
	"strings"
	"testing"
)

// methodName 是核心请求方法的样子：前缀是核心挂处理器的那几个（helper/corehandlers.go 的 newCoreHandler）。
var methodName = regexp.MustCompile(`^(conv|sessions|accounts|quota|system|storage|files|images|config|diag)\.[A-Za-z_.]+$`)

// docMethods 是 docs/core.md 各张方法表（表头第一格是「方法」）第一格里列的方法。
func docMethods(t *testing.T) []string {
	b, err := os.ReadFile("../../docs/core.md")
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	inTable := false
	cell := regexp.MustCompile("`([^`]+)`")
	for line := range strings.SplitSeq(string(b), "\n") {
		if !strings.HasPrefix(line, "|") {
			inTable = false
			continue
		}
		first := strings.TrimSpace(strings.SplitN(line[1:], "|", 2)[0])
		if first == "方法" {
			inTable = true
			continue
		}
		if !inTable {
			continue
		}
		for _, m := range cell.FindAllStringSubmatch(first, -1) {
			if methodName.MatchString(m[1]) {
				out = append(out, m[1])
			}
		}
	}
	if len(out) == 0 {
		t.Fatal("docs/core.md 里一个方法也没找到：表的写法变了？")
	}
	return out
}

// apiMethods 是本包源码里（测试除外）作为调用参数出现的方法名。
func apiMethods(t *testing.T) []string {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	var out []string
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(fset, f, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(file, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			for _, a := range call.Args {
				lit, ok := a.(*ast.BasicLit)
				if !ok || lit.Kind != token.STRING {
					continue
				}
				if s, err := strconv.Unquote(lit.Value); err == nil && methodName.MatchString(s) {
					out = append(out, s)
				}
			}
			return true
		})
	}
	return out
}

// TestMethodsMatchTheDocs：docs/core.md 列的每个请求方法这里都有调用函数，这里调的每个方法那里都列着。
// 核心加了方法、改了名，文档和这里要一起改，不然这条失败。
func TestMethodsMatchTheDocs(t *testing.T) {
	docs, api := docMethods(t), apiMethods(t)
	for _, m := range docs {
		if !slices.Contains(api, m) {
			t.Errorf("docs/core.md 列了 %s，coreapi 里没有调它的函数", m)
		}
	}
	for _, m := range api {
		if !slices.Contains(docs, m) {
			t.Errorf("coreapi 调了 %s，docs/core.md 的方法表里没有它", m)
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
			QueuedMessages:        "queue",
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
			QueuedMessages:        "queue",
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
