package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/agystore"
	"github.com/dzshzx/Zeta/helper/claudecfg"
	"github.com/dzshzx/Zeta/helper/conv"
	"github.com/dzshzx/Zeta/helper/core"
	"github.com/dzshzx/Zeta/helper/harnessdef"
	"github.com/dzshzx/Zeta/helper/internal/configrpc"
	"github.com/dzshzx/Zeta/helper/internal/harness"
	"github.com/dzshzx/Zeta/helper/internal/sessions"
	"github.com/dzshzx/Zeta/helper/internal/sysops"
)

const (
	agyParentID = "11111111-aaaa-4444-bbbb-222222222222"
	agyChildID  = "33333333-cccc-4444-dddd-444444444444"
	claudeID    = "55555555-eeee-4444-ffff-666666666666"
)

func seedAgySession(t *testing.T, e *env) string {
	t.Helper()
	childPath := agystore.TranscriptPath(e.Agy, agyChildID)
	writeLines(t, childPath,
		`{"step_index":0,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","created_at":"2026-11-28T07:00:01Z","content":"<USER_REQUEST>\n检查子模块\n</USER_REQUEST>"}`,
		`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-11-28T07:00:03Z","model":"gemini-4-flash","content":"子模块正常","input_tokens":800,"output_tokens":30}`,
	)
	agystore.WriteZetaMeta(e.Agy, agyChildID, agystore.ZetaMeta{Parent: agyParentID})

	parentPath := agystore.TranscriptPath(e.Agy, agyParentID)
	writeLines(t, parentPath,
		`{"step_index":0,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","created_at":"2026-11-28T07:00:00Z","content":"<USER_REQUEST>\n排查登录模块关键词独特标记\n</USER_REQUEST>"}`,
		`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-11-28T07:00:01Z","model":"gemini-4-pro","thinking":"派子代理查","input_tokens":2000,"output_tokens":90,"tool_calls":[{"id":"call-sub-1","name":"invoke_subagent","args":{"TypeName":"\"research\"","Role":"\"Researcher\""}}]}`,
		`{"step_index":2,"source":"MODEL","type":"GENERIC","status":"DONE","created_at":"2026-11-28T07:00:04Z","output":"conversationId: 33333333-cccc-4444-dddd-444444444444\n子模块正常"}`,
		`{"step_index":3,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-11-28T07:00:05Z","model":"gemini-4-pro","content":"登录模块已修复完毕。","input_tokens":2400,"output_tokens":50}`,
	)
	agystore.WriteZetaMeta(e.Agy, agyParentID, agystore.ZetaMeta{Cwd: "/workspace/demo", Title: "登录修复"})
	return parentPath
}

func TestAgySessionListAndHistory(t *testing.T) {
	e := testEnv(t)
	parentPath := seedAgySession(t, e)
	writeLines(t, e.Root+"/-demo/"+claudeID+".jsonl",
		`{"type":"user","cwd":"/workspace/demo","message":{"content":"Claude 问题"}}`,
		`{"type":"assistant","message":{"id":"m1","content":[{"type":"text","text":"Claude 回答"}]}}`,
	)

	listOut := sessions.Snapshot(e)
	if len(listOut) != 2 {
		t.Fatalf("list 应含父 agy 会话与 claude 会话（不含子代理）：%v", listOut)
	}
	byID := map[string]obj{}
	for _, row := range listOut {
		byID[asString(row["id"])] = row
	}
	if byID[agyParentID]["harness"] != "agy" || byID[agyParentID]["title"] != "登录修复" || byID[claudeID]["harness"] != "claude" {
		t.Fatalf("list harness/title 不对：%v", byID)
	}

	hist := mustHistory(t, e, conv.HistoryRequest{File: parentPath})
	if len(hist.Events) < 2 || hist.Model != "gemini-4-pro" {
		t.Fatalf("agy history 不对：%+v", hist)
	}
}

func TestAgySearchExportSubagentRenameDelete(t *testing.T) {
	e := testEnv(t)
	parentPath := seedAgySession(t, e)

	hits, done, err := searched(t, e, "独特标记")
	if err != nil || len(hits) != 1 || hits[0]["id"] != agyParentID || done.Matched != 1 {
		t.Fatalf("agy search 不对：%v %+v %v", hits, done, err)
	}

	markdown, _, err := sessions.ExportSession(parentPath, "")
	if err != nil || !strings.Contains(markdown, "登录模块已修复完毕") {
		t.Fatalf("agy export 不对：%v %s", err, markdown)
	}

	subRes, err := sessions.ReadSubagent(e, conv.SubagentRequest{ToolUse: "call-sub-1", Sessions: []string{agyParentID}}, sessions.SubagentChunk)
	if err != nil || subRes.Missing || subRes.Meta.AgentID != agyChildID || !strings.Contains(fmt.Sprint(subRes.Events), "子模块正常") {
		t.Fatalf("agy readSubagent 不对：err=%v res=%+v", err, subRes)
	}

	gotTitle, err := harness.RenameSession(parentPath, "新标题")
	if err != nil || gotTitle != "新标题" || agystore.ReadAnnotation(e.Agy, agyParentID).Title != "新标题" {
		t.Fatalf("agy renameSession 不对：title=%q err=%v", gotTitle, err)
	}

	delRec, err := harness.DeleteRecord(e, parentPath)
	if err != nil || !delRec.Dir || e.SessionFile(agyParentID) != "" {
		t.Fatalf("agy deleteRecord 不对：rec=%+v err=%v", delRec, err)
	}
}

func TestAgyAccountsAndQuotaWatch(t *testing.T) {
	home := t.TempDir()
	e := newEnvAt(home, "zeta")
	writeFile(t, filepath.Join(e.Agy, "antigravity-oauth-token"), "fake-agy-oauth-token-alpha")

	list := mustAccounts(t, e, "accounts.list", `{"harness":"agy"}`)
	cur, _ := list["current"].(map[string]any)
	if cur == nil || cur["subscription"] != "antigravity" {
		t.Fatalf("未保存的活跃 OAuth 令牌应识别为当前账号：%v", list)
	}

	saved := mustAccounts(t, e, "accounts.save", `{"harness":"agy"}`)
	if saved["name"] != "agy" {
		t.Fatalf("保存 agy 账号后 name = %v", saved["name"])
	}
	if afterSave := mustAccounts(t, e, "accounts.list", `{"harness":"agy"}`); currentName(afterSave) != "agy" {
		t.Fatalf("保存后 accounts.list current = %v", afterSave)
	}

	mustAccounts(t, e, "accounts.relay_save", `{"harness":"agy","name":"gw","baseUrl":"https://relay.example.com","key":"fake-key-1234","model":"gemini-4-pro","create":true}`)
	mustAccounts(t, e, "accounts.switch", `{"harness":"agy","name":"gw"}`)
	afterRelay := mustAccounts(t, e, "accounts.list", `{"harness":"agy"}`)
	if afterRelay["current"] != nil || !strings.Contains(fmt.Sprint(afterRelay["relays"]), "gw") {
		t.Fatalf("切到 agy 中转后 accounts.list = %v", afterRelay)
	}
	mustAccounts(t, e, "accounts.switch", `{"harness":"agy","name":"agy"}`)

	inProcessCore(t, e, fastWatch)
	c := startServe(t, e, testIdle)
	other := startServe(t, e, testIdle)
	c.ok("quota.watch", `"harness":"agy"`)
	c.stashed("quota.snapshot")

	usagePayload := `{"harness":"agy","response":{"rate_limits_available":true,"rate_limits":{"limits":[{"kind":"session_scoped","group":"session","percent":25,"resets_at":"2030-01-01T00:00:00Z","is_active":true,"scope":{"model":{"display_name":"Gemini"}}}]}}}`
	other.ok("quota.usage", strings.TrimSuffix(strings.TrimPrefix(usagePayload, "{"), "}"))
	c.call("quota.get", `"harness":"agy"`)
	pushes := c.stashed("quota.snapshot")
	if len(pushes) != 1 || pushes[0]["harness"] != "agy" || !strings.Contains(fmt.Sprint(pushes[0]["snapshot"]), "Gemini") {
		t.Fatalf("agy quota.snapshot 推送不对：%v", pushes)
	}
}

func TestAgySystemVersionAndUpdate(t *testing.T) {
	dir := t.TempDir()
	verFile := filepath.Join(dir, "ver")
	writeFile(t, verFile, "1.5.18")
	fakeBin := filepath.Join(dir, "fake-agy")
	script := "#!/usr/bin/env bash\n" +
		"if [[ \"${1:-}\" == \"--version\" ]]; then\n" +
		"  printf 'agy version %s\\n' \"$(cat " + verFile + ")\"\n" +
		"elif [[ \"${1:-}\" == \"update\" ]]; then\n" +
		"  printf '1.5.19' > " + verFile + "\n" +
		"  printf 'Updated agy to 1.5.19\\n'\n" +
		"fi\n"
	writeFile(t, fakeBin, script)
	if err := os.Chmod(fakeBin, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ZETA_AGY_BIN", fakeBin)

	e := testEnv(t)
	h := sessions.OneShotHandler{Env: e}
	v, err := h.Request(nil, core.Request{Method: "system.cli", Raw: json.RawMessage(`{"harness":"agy"}`)})
	if err != nil || v.(obj)["version"] != "1.5.18" {
		t.Fatalf("system.cli(agy) = %v, err=%v", v, err)
	}
	u, err := h.Request(nil, core.Request{Method: "system.cli_update", Raw: json.RawMessage(`{"harness":"agy"}`)})
	if err != nil {
		t.Fatal(err)
	}
	rep := u.(obj)
	if rep["ok"] != true || rep["before"] != "1.5.18" || rep["version"] != "1.5.19" {
		t.Fatalf("system.cli_update(agy) = %v", rep)
	}
}

func TestAgyDiagAndStorageLogs(t *testing.T) {
	e := testEnv(t)
	logDir := filepath.Join(e.Agy, "log")
	writeFile(t, logDir+"/old.log", "old log")
	age(t, logDir+"/old.log", 72*time.Hour)
	writeFile(t, logDir+"/fresh.log", "fresh log")
	if err := os.Symlink(logDir+"/fresh.log", logDir+"/cli.log"); err != nil {
		t.Fatal(err)
	}
	brainPath := seedAgySession(t, e)
	age(t, brainPath, 72*time.Hour)

	v, err := diagFilesCall(e)
	if err != nil || len(v.Files) != 2 {
		t.Fatalf("diag.files 应只列 2 个普通 agy 日志（跳过 cli.log 链接）：%v %v", v, err)
	}
	if !sysops.DiagReadable(e.Hosts, e.DiagCache(), e.DebugLogSources(), logDir+"/old.log") || sysops.DiagReadable(e.Hosts, e.DiagCache(), e.DebugLogSources(), filepath.Join(e.Agy, "antigravity-oauth-token")) {
		t.Fatal("DiagReadable 边界检查不对")
	}

	keys := cleanedKeys(t, e, "agy-logs")
	if !keys["old.log"] || keys["fresh.log"] || keys["cli.log"] {
		t.Fatalf("agy-logs 候选不对：%v", keys)
	}
	cleanStorage(e, "agy-logs", nil)
	if lexists(logDir+"/old.log") || !lexists(logDir+"/fresh.log") || !lexists(brainPath) {
		t.Fatal("cleanStorage(agy-logs) 删除范围不对")
	}
}

func TestAgySessionStartHookTarget(t *testing.T) {
	got, ok := harness.SessionStartTarget(obj{"conversationId": agyParentID})
	if !ok || got.ID != agyParentID || got.ResumeCmd != "agy --conversation" || got.Harness != "agy" {
		t.Fatalf("conversationId 解析不对：%v %+v", ok, got)
	}
	got2, ok2 := harness.SessionStartTarget(obj{"session_id": claudeID, "source": "resume"})
	if !ok2 || got2.ID != claudeID || got2.ResumeCmd != "claude --resume" || got2.Harness != "claude" {
		t.Fatalf("session_id 解析不对：%v %+v", ok2, got2)
	}
	codexID := "019b1234-5678-7abc-def0-999999999999"
	got3, ok3 := harness.SessionStartTarget(obj{"thread_id": codexID, "source": "resume"})
	if !ok3 || got3.ID != codexID || got3.ResumeCmd != "codex resume" || got3.Harness != "codex" {
		t.Fatalf("thread_id 解析不对：%v %+v", ok3, got3)
	}
}

func TestAgyConfigModelsDefaultsAndCacheInvalidation(t *testing.T) {
	home := t.TempDir()
	e := newEnvAt(home, "zeta")
	writeFile(t, filepath.Join(e.Agy, "antigravity-oauth-token"), "fake-agy-oauth-token-beta")

	probed := 0
	origProbe := configrpc.ProbeAgyModels
	configrpc.ProbeAgyModels = func(_ context.Context, probeHome string) (agystore.ModelCatalog, error) {
		probed++
		cat := agystore.BuildModelCatalog(
			[]agystore.BaseModelInput{
				{ID: "gemini-4-neon", DisplayName: "Gemini 4 Neon"},
				{ID: "gemini-pro-orchestrator-neon", DisplayName: "Orchestrator (Neon)"},
			},
			[]agystore.ModelVariant{
				{ID: "gemini-4-neon-low", DisplayName: "Gemini 4 Neon (Low)"},
				{ID: "gemini-4-neon-high", DisplayName: "Gemini 4 Neon (High)"},
				{ID: "gemini-4-neon-xhigh", DisplayName: "Gemini 4 Neon (XHigh)"},
				{ID: "gemini-pro-orchestrator-neon", DisplayName: "Orchestrator (Neon)"},
			},
			"gemini-4-neon", "high",
		)
		_ = agystore.SaveModelCatalog(probeHome, cat)
		return cat, nil
	}
	t.Cleanup(func() { configrpc.ProbeAgyModels = origProbe })

	store := configrpc.NewStore(home, func(h harnessdef.Harness, home string) claudecfg.RelayOps {
		return harness.Of(h).RelayOps(home)
	})
	ctx := context.Background()

	// 首次 config.models.read 触发探测并写入磁盘缓存。
	res, err := configrpc.Handle(ctx, store, "config.models.read", json.RawMessage(`{"harness":"agy"}`))
	if err != nil {
		t.Fatalf("config.models.read: %v", err)
	}
	raw, _ := json.Marshal(res)
	if !strings.Contains(string(raw), `"supportedEffortLevels":["low","high","xhigh"]`) || !strings.Contains(string(raw), `"supportsEffort":false`) {
		t.Fatalf("config.models.read 缺少档位信息：%s", raw)
	}
	if probed != 1 {
		t.Fatalf("probed = %d, want 1", probed)
	}

	// 第二次走缓存，不再探测。
	if _, err := configrpc.Handle(ctx, store, "config.models.read", json.RawMessage(`{"harness":"agy"}`)); err != nil {
		t.Fatal(err)
	}
	if probed != 1 {
		t.Fatalf("命中缓存不应重复探测：probed = %d", probed)
	}

	// 设置默认模型与思考强度，settings.json 只写原生展示名。
	if _, err := configrpc.Handle(ctx, store, "config.defaults.setModel", json.RawMessage(`{"harness":"agy","value":"gemini-4-neon"}`)); err != nil {
		t.Fatal(err)
	}
	defRes, err := configrpc.Handle(ctx, store, "config.defaults.setEffort", json.RawMessage(`{"harness":"agy","value":"xhigh"}`))
	if err != nil {
		t.Fatal(err)
	}
	defJSON, _ := json.Marshal(defRes)
	if !strings.Contains(string(defJSON), `"model":"gemini-4-neon"`) || !strings.Contains(string(defJSON), `"effort":"xhigh"`) {
		t.Fatalf("setEffort 返回不对：%s", defJSON)
	}
	settingsRaw, err := os.ReadFile(filepath.Join(home, ".gemini", "antigravity-cli", "settings.json"))
	if err != nil || !strings.Contains(string(settingsRaw), `"Gemini 4 Neon (XHigh)"`) {
		t.Fatalf("settings.json 未写入原生展示名：%s err=%v", settingsRaw, err)
	}

	// 切换中转会清掉目录缓存并拒绝 setEffort。
	mustAccounts(t, e, "accounts.relay_save", `{"harness":"agy","name":"gw","baseUrl":"https://relay.example.com","key":"fake-key-1234","model":"gemini-4-pro","create":true}`)
	mustAccounts(t, e, "accounts.switch", `{"harness":"agy","name":"gw"}`)
	if _, ok := agystore.LoadModelCatalog(home, 0); ok {
		t.Fatal("切换中转后应清除模型目录缓存")
	}
	if _, err := configrpc.Handle(ctx, store, "config.defaults.setEffort", json.RawMessage(`{"harness":"agy","value":"high"}`)); err == nil {
		t.Fatal("中转模式下应拒绝 config.defaults.setEffort")
	}
}
