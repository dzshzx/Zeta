package hosttest

import (
	"encoding/json"
	"fmt"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

const turnIdleLimit = 2

type turnState struct {
	turn  bool
	tasks bool
}

func (s turnState) String() string {
	a, b := "-", "-"
	if s.turn {
		a = "T"
	}
	if s.tasks {
		b = "B"
	}
	return a + b
}

func parseTurnState(mark string) turnState {
	return turnState{turn: mark[0] == 'T', tasks: mark[1] == 'B'}
}

type turnStep struct {
	mark string
	line string
}

type turnSample struct {
	key   string
	what  string
	steps []turnStep
}

type turnOut struct{ s string }

func (o turnOut) q(v string) string {
	if v == "" {
		return "null"
	}
	return `"` + v + `"`
}

func (o turnOut) agent(parent string) string {
	if parent == "" {
		return ""
	}
	return `,"agent_id":"a1"`
}

func (o turnOut) queued(u string) string {
	return fmt.Sprintf(`{"type":"command_lifecycle","command_uuid":"%s","state":"queued","uuid":"q-%s","session_id":"%s"}`, u, u, o.s)
}

func (o turnOut) started(u string) string {
	return fmt.Sprintf(`{"type":"command_lifecycle","command_uuid":"%s","state":"started","uuid":"s-%s","session_id":"%s"}`, u, u, o.s)
}

func (o turnOut) completed(u string) string {
	return fmt.Sprintf(`{"type":"command_lifecycle","command_uuid":"%s","state":"completed","uuid":"c-%s","session_id":"%s"}`, u, u, o.s)
}

func (o turnOut) cancelled(u string) string {
	return fmt.Sprintf(`{"type":"command_lifecycle","command_uuid":"%s","state":"cancelled","uuid":"x-%s","session_id":"%s"}`, u, u, o.s)
}

func (o turnOut) systemInit() string {
	return fmt.Sprintf(`{"type":"system","subtype":"init","cwd":"/workspace/claude","session_id":"%s","tools":["Agent","Bash"],"mcp_servers":[],"model":"claude-fake","permissionMode":"default","uuid":"i-%s"}`, o.s, o.s)
}

func (o turnOut) status() string {
	return fmt.Sprintf(`{"type":"system","subtype":"status","status":"requesting","session_id":"%s","uuid":"st-%s"}`, o.s, o.s)
}

func (o turnOut) streamStart() string {
	return fmt.Sprintf(`{"type":"stream_event","event":{"type":"message_start","message":{"id":"msg_1","type":"message","role":"assistant","model":"claude-fake","content":[],"stop_reason":null}},"session_id":"%s","parent_tool_use_id":null,"uuid":"se1"}`, o.s)
}

func (o turnOut) streamStop() string {
	return fmt.Sprintf(`{"type":"stream_event","event":{"type":"message_stop"},"session_id":"%s","parent_tool_use_id":null,"uuid":"se2"}`, o.s)
}

func (o turnOut) say(text, parent string) string {
	return fmt.Sprintf(`{"type":"assistant","message":{"id":"msg_1","type":"message","role":"assistant","model":"claude-fake","content":[{"type":"text","text":"%s"}],"stop_reason":null},"parent_tool_use_id":%s%s,"session_id":"%s","uuid":"a-%s"}`,
		text, o.q(parent), o.agent(parent), o.s, text)
}

func (o turnOut) call(id, name, input, parent string) string {
	return fmt.Sprintf(`{"type":"assistant","message":{"id":"msg_2","type":"message","role":"assistant","model":"claude-fake","content":[{"type":"tool_use","id":"%s","name":"%s","input":%s}],"stop_reason":null},"parent_tool_use_id":%s%s,"session_id":"%s","uuid":"a-%s","timestamp":"2026-11-20T05:56:40.000Z"}`,
		id, name, input, o.q(parent), o.agent(parent), o.s, id)
}

func (o turnOut) toolResult(id, content, parent string, isErr bool) string {
	return fmt.Sprintf(`{"type":"user","message":{"role":"user","content":[{"tool_use_id":"%s","type":"tool_result","content":"%s","is_error":%t}]},"parent_tool_use_id":%s%s,"session_id":"%s","uuid":"u-%s","timestamp":"2026-11-20T05:56:41.000Z"}`,
		id, content, isErr, o.q(parent), o.agent(parent), o.s, id)
}

func (o turnOut) userText(text, parent string) string {
	return fmt.Sprintf(`{"type":"user","message":{"role":"user","content":[{"type":"text","text":"%s"}]},"parent_tool_use_id":%s%s,"session_id":"%s","uuid":"ut-%s"}`,
		text, o.q(parent), o.agent(parent), o.s, o.s)
}

func (o turnOut) result(subtype string) string {
	if subtype == "" {
		subtype = "success"
	}
	return fmt.Sprintf(`{"duration_api_ms":43,"stop_reason":"end_turn","session_id":"%s","total_cost_usd":0.00028,"is_error":%t,"num_turns":1,"subtype":"%s","result":"done","type":"result","duration_ms":50,"uuid":"r-%s"}`,
		o.s, subtype != "success", subtype, o.s)
}

type taskPair struct{ id, kind string }

func (o turnOut) tasks(list ...taskPair) string {
	parts := make([]string, len(list))
	for i, item := range list {
		parts[i] = fmt.Sprintf(`{"task_id":"%s","task_type":"%s","description":"look around"}`, item.id, item.kind)
	}
	return fmt.Sprintf(`{"type":"system","subtype":"background_tasks_changed","tasks":[%s],"uuid":"bt-%s","session_id":"%s"}`,
		strings.Join(parts, ","), o.s, o.s)
}

func (o turnOut) taskStarted(id, toolUse, kind string, bg bool) string {
	return fmt.Sprintf(`{"type":"system","subtype":"task_started","task_id":"%s","tool_use_id":"%s","description":"look around","is_backgrounded":%t,"task_type":"%s","uuid":"ts-%s","session_id":"%s"}`,
		id, toolUse, bg, kind, id, o.s)
}

func (o turnOut) taskProgress(id string) string {
	return fmt.Sprintf(`{"type":"system","subtype":"task_progress","task_id":"%s","description":"Running sub step","usage":{"tool_uses":1},"last_tool_name":"Bash","uuid":"tp-%s","session_id":"%s"}`,
		id, id, o.s)
}

func (o turnOut) taskUpdated(id, status string) string {
	return fmt.Sprintf(`{"type":"system","subtype":"task_updated","task_id":"%s","patch":{"status":"%s","end_time":1795154208722},"uuid":"tu-%s","session_id":"%s"}`,
		id, status, id, o.s)
}

func (o turnOut) taskNotification(id, toolUse, status string) string {
	return fmt.Sprintf(`{"type":"system","subtype":"task_notification","task_id":"%s","tool_use_id":"%s","status":"%s","summary":"REPORT: all good","uuid":"tn-%s","session_id":"%s"}`,
		id, toolUse, status, id, o.s)
}

func (o turnOut) controlResponse(id, body string) string {
	return fmt.Sprintf(`{"type":"control_response","response":{"subtype":"success","request_id":"%s","response":%s}}`, id, body)
}

func turnSamples() []turnSample {
	plain := turnOut{"s-plain"}
	steer := turnOut{"s-steer"}
	late := turnOut{"s-late"}
	inter := turnOut{"s-interrupt"}
	fg := turnOut{"s-fg-agent"}
	bg := turnOut{"s-bg-agent"}
	bgStop := turnOut{"s-bg-stop"}
	bgDone := turnOut{"s-bg-done"}
	return []turnSample{
		{
			key: "plain", what: "普通一轮",
			steps: []turnStep{
				{"--", plain.queued("u1")},
				{"T-", plain.started("u1")},
				{"T-", plain.systemInit()},
				{"T-", plain.status()},
				{"T-", plain.streamStart()},
				{"T-", plain.say("done", "")},
				{"T-", plain.streamStop()},
				{"--", plain.result("")},
				{"--", plain.completed("u1")},
			},
		},
		{
			key: "steer", what: "插话在工具边界并进这一轮，两条消息只出一个 result",
			steps: []turnStep{
				{"T-", steer.started("u1")},
				{"T-", steer.systemInit()},
				{"T-", steer.call("toolu_0", "Bash", `{"command":"make"}`, "")},
				{"T-", steer.queued("u2")},
				{"T-", steer.taskStarted("b1", "toolu_0", "local_bash", false)},
				{"T-", steer.taskNotification("b1", "toolu_0", "completed")},
				{"T-", steer.toolResult("toolu_0", "ok", "", false)},
				{"T-", steer.started("u2")},
				{"T-", steer.say("done", "")},
				{"T-", steer.completed("u2")},
				{"--", steer.result("")},
				{"--", steer.completed("u1")},
			},
		},
		{
			key: "late", what: "插话没赶上这一轮：result 之后 Claude Code 取走它，另起一轮",
			steps: []turnStep{
				{"T-", late.started("u1")},
				{"T-", late.systemInit()},
				{"T-", late.queued("u2")},
				{"T-", late.say("done", "")},
				{"--", late.result("")},
				{"--", late.completed("u1")},
				{"T-", late.started("u2")},
				{"T-", late.systemInit()},
				{"T-", late.say("again", "")},
				{"--", late.result("")},
				{"--", late.completed("u2")},
			},
		},
		{
			key: "interrupt", what: "被打断：result 是 error_during_execution，之后还有 cancelled",
			steps: []turnStep{
				{"T-", inter.started("u1")},
				{"T-", inter.systemInit()},
				{"T-", inter.call("toolu_0", "Bash", `{"command":"make"}`, "")},
				{"T-", inter.controlResponse("z1", `{"still_queued":[]}`)},
				{"T-", inter.toolResult("toolu_0", "rejected by the user", "", true)},
				{"T-", inter.userText("[Request interrupted by user for tool use]", "")},
				{"--", inter.result("error_during_execution")},
				{"--", inter.cancelled("u1")},
			},
		},
		{
			key: "fg-agent", what: "前台子代理：内部的行都在这一轮里",
			steps: []turnStep{
				{"T-", fg.started("u1")},
				{"T-", fg.systemInit()},
				{"T-", fg.call("toolu_0", "Agent", `{"prompt":"look around","run_in_background":false}`, "")},
				{"T-", fg.taskStarted("a1", "toolu_0", "local_agent", false)},
				{"T-", fg.userText("look around", "toolu_0")},
				{"T-", fg.taskProgress("a1")},
				{"T-", fg.call("toolu_s0", "Bash", `{"command":"echo from-sub"}`, "toolu_0")},
				{"T-", fg.toolResult("toolu_s0", "from-sub", "toolu_0", false)},
				{"T-", fg.taskUpdated("a1", "completed")},
				{"T-", fg.taskNotification("a1", "toolu_0", "completed")},
				{"T-", fg.toolResult("toolu_0", "REPORT: all good", "", false)},
				{"T-", fg.say("done", "")},
				{"--", fg.result("")},
				{"--", fg.completed("u1")},
			},
		},
		{
			key: "bg-agent", what: "后台子代理：内部的行在这一轮的 result 之后写来，做完后 Claude Code 自己起一轮（只有 init）",
			steps: []turnStep{
				{"T-", bg.started("u1")},
				{"T-", bg.systemInit()},
				{"T-", bg.call("toolu_0", "Agent", `{"prompt":"look around","run_in_background":true}`, "")},
				{"TB", bg.tasks(taskPair{"a1", "local_agent"})},
				{"TB", bg.taskStarted("a1", "toolu_0", "local_agent", true)},
				{"TB", bg.toolResult("toolu_0", "Async agent launched successfully.", "", false)},
				{"TB", bg.say("started it", "")},
				{"-B", bg.result("")},
				{"-B", bg.completed("u1")},
				{"-B", bg.say("checking first", "toolu_0")},
				{"-B", bg.call("toolu_s0", "Bash", `{"command":"echo from-sub"}`, "toolu_0")},
				{"-B", bg.taskProgress("a1")},
				{"-B", bg.toolResult("toolu_s0", "from-sub", "toolu_0", false)},
				{"-B", bg.say("REPORT: all good", "toolu_0")},
				{"-B", bg.taskUpdated("a1", "completed")},
				{"-B", bg.taskNotification("a1", "toolu_0", "completed")},
				{"--", bg.tasks()},
				{"T-", bg.systemInit()},
				{"T-", bg.status()},
				{"T-", bg.say("the report says all good", "")},
				{"--", bg.result("")},
			},
		},
		{
			key: "bg-stop", what: "后台命令被停掉：不另起一轮",
			steps: []turnStep{
				{"T-", bgStop.started("u1")},
				{"T-", bgStop.systemInit()},
				{"T-", bgStop.call("toolu_0", "Bash", `{"command":"make test","run_in_background":true}`, "")},
				{"TB", bgStop.tasks(taskPair{"b1", "local_bash"})},
				{"TB", bgStop.taskStarted("b1", "toolu_0", "local_bash", true)},
				{"TB", bgStop.toolResult("toolu_0", "Command running in background", "", false)},
				{"TB", bgStop.say("running", "")},
				{"-B", bgStop.result("")},
				{"-B", bgStop.completed("u1")},
				{"-B", bgStop.controlResponse("c1", "{}")},
				{"-B", bgStop.taskUpdated("b1", "killed")},
				{"-B", bgStop.taskNotification("b1", "toolu_0", "stopped")},
				{"--", bgStop.tasks()},
			},
		},
		{
			key: "bg-done", what: "后台命令做完：Claude Code 自己起一轮汇报",
			steps: []turnStep{
				{"T-", bgDone.started("u1")},
				{"T-", bgDone.systemInit()},
				{"T-", bgDone.call("toolu_0", "Bash", `{"command":"make test","run_in_background":true}`, "")},
				{"TB", bgDone.tasks(taskPair{"b1", "local_bash"})},
				{"TB", bgDone.taskStarted("b1", "toolu_0", "local_bash", true)},
				{"TB", bgDone.toolResult("toolu_0", "Command running in background", "", false)},
				{"-B", bgDone.result("")},
				{"-B", bgDone.completed("u1")},
				{"-B", bgDone.taskUpdated("b1", "completed")},
				{"-B", bgDone.taskNotification("b1", "toolu_0", "completed")},
				{"--", bgDone.tasks()},
				{"T-", bgDone.systemInit()},
				{"T-", bgDone.say("tests passed", "")},
				{"--", bgDone.result("")},
			},
		},
	}
}

func TestHelperAndWatchdogAgreeAfterEveryLine(t *testing.T) {
	requireLinux(t)
	home := newTempHome(t)
	host := hostScriptPath(t)
	helper := helperBinaryPath(t)

	aliveCmd := exec.Command("bash", "-c", "exec -a claude-fake sleep 300")
	if err := aliveCmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = aliveCmd.Process.Kill()
		_ = aliveCmd.Wait()
	})

	samples := turnSamples()
	hosts := filepath.Join(home, ".cache", releaseName, "hosts")
	expected := make(map[string]turnState)
	var orderedKeys []string
	for _, sample := range samples {
		for n := 0; n <= len(sample.steps); n++ {
			key := fmt.Sprintf("%s-%d", sample.key, n)
			orderedKeys = append(orderedKeys, key)
			dir := filepath.Join(hosts, key)
			writeFile(t, filepath.Join(dir, "pid"), strconv.Itoa(aliveCmd.Process.Pid)+"\n", 0o644)
			var sb strings.Builder
			for i := range n {
				sb.WriteString(sample.steps[i].line)
				sb.WriteByte('\n')
			}
			writeFile(t, filepath.Join(dir, "out.jsonl"), sb.String(), 0o644)
			if n == 0 {
				expected[key] = turnState{}
			} else {
				expected[key] = parseTurnState(sample.steps[n-1].mark)
			}
		}
	}

	helperSays := readHelperTurnStates(t, home, helper)
	watchdogSays := readWatchdogTurnStates(t, home, host, orderedKeys)
	verifyTurnAgreement(t, samples, orderedKeys, expected, helperSays, watchdogSays)
}

func readHelperTurnStates(t *testing.T, home, helper string) map[string]turnState {
	t.Helper()
	out := runHost(t, home, []string{helper, "hosts"}, nil)
	res := make(map[string]turnState)
	for _, line := range strings.Split(out, "\n") {
		if !strings.HasPrefix(line, "{") {
			continue
		}
		var o map[string]any
		if err := json.Unmarshal([]byte(line), &o); err != nil {
			t.Fatal(err)
		}
		key, _ := o["key"].(string)
		busy, _ := o["busy"].(bool)
		tasks, _ := o["tasks"].(float64)
		res[key] = turnState{turn: busy, tasks: int(tasks) > 0}
	}
	return res
}

func readWatchdogTurnStates(t *testing.T, home, host string, keys []string) map[string]turnState {
	t.Helper()
	cmd := append([]string{"bash", "-c", `h=$1; shift; for k; do echo "$k $(bash "$h" state "$k")"; done`, "_", host}, keys...)
	out := runHost(t, home, cmd, nil)
	res := make(map[string]turnState)
	for _, line := range strings.Split(out, "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) != 3 {
			t.Fatalf("state 输出格式不对：%q", line)
		}
		res[fields[0]] = turnState{turn: fields[1] == "turn=1", tasks: fields[2] == "tasks=1"}
	}
	return res
}

func verifyTurnAgreement(t *testing.T, samples []turnSample, keys []string, expected, helperSays, watchdogSays map[string]turnState) {
	t.Helper()
	var wrong []string
	for _, key := range keys {
		want := expected[key]
		hs, okH := helperSays[key]
		ws, okW := watchdogSays[key]
		if okH && okW && hs == want && ws == want {
			continue
		}
		sample := findTurnSample(samples, key)
		idx := strings.LastIndex(key, "-")
		n, _ := strconv.Atoi(key[idx+1:])
		lineDesc := "一行都没有"
		if n > 0 && n <= len(sample.steps) {
			s := sample.steps[n-1].line
			if len(s) > 90 {
				s = s[:90]
			}
			lineDesc = s
		}
		wrong = append(wrong, fmt.Sprintf("%s，第 %d 行（%s）：应为 %s，scan_host %v，看门狗 %v",
			sample.what, n, lineDesc, want, hs, ws))
	}
	if len(wrong) > 0 {
		t.Fatal(strings.Join(wrong, "\n"))
	}
}

func findTurnSample(samples []turnSample, key string) turnSample {
	for _, s := range samples {
		if strings.HasPrefix(key, s.key+"-") {
			return s
		}
	}
	return turnSample{}
}

func TestWatchdogEndsOnlyIdleProcesses(t *testing.T) {
	requireLinux(t)
	home := newTempHome(t)
	host := hostScriptPath(t)
	writeClaudeStandIn(t, home, `printf '%s\n' "$@"`, readUntilEnd)
	rounds := newWatchdogRounds(t, home)
	out := turnOut{"s-dog"}
	env := map[string]string{"ZETA_IDLE_LIMIT": strconv.Itoa(turnIdleLimit)}
	start := func(key string, lines ...string) {
		args := append([]string{"bash", host, "start", key, home, "t"}, lines...)
		runHost(t, home, args, env)
	}
	start("k-idle", out.started("u1"), out.systemInit(), out.say("done", ""), out.result(""), out.completed("u1"))
	start("k-busy", out.started("u1"), out.systemInit(), out.say("checking first", "toolu_0"))
	start("k-tasks", out.started("u1"), out.systemInit(), out.tasks(taskPair{"b1", "local_bash"}), out.result(""), out.completed("u1"))

	dir := func(key string) string { return filepath.Join(home, ".cache", releaseName, "hosts", key) }
	busy := readPidFile(t, dir("k-busy"))
	tasks := readPidFile(t, dir("k-tasks"))

	if !waitUntil(60*time.Second, func() bool { return fileExists(filepath.Join(dir("k-idle"), "exit")) }) {
		t.Fatal("闲着的进程没有被看门狗结束")
	}
	waitUntil(60*time.Second, func() bool {
		return !alive(busy) || !alive(tasks) ||
			(rounds.of(dir("k-busy")) >= turnIdleLimit+2 && rounds.of(dir("k-tasks")) >= turnIdleLimit+2)
	})
	if !alive(busy) {
		t.Fatal("这一轮还在进行的被结束了")
	}
	if !alive(tasks) {
		t.Fatal("有后台任务在跑的被结束了")
	}
	if fileExists(filepath.Join(dir("k-busy"), "exit")) {
		t.Fatal("k-busy 不应有 exit 文件")
	}
	if fileExists(filepath.Join(dir("k-tasks"), "exit")) {
		t.Fatal("k-tasks 不应有 exit 文件")
	}
	if rounds.of(dir("k-busy")) < turnIdleLimit+2 || rounds.of(dir("k-tasks")) < turnIdleLimit+2 {
		t.Fatal("看门狗没在转")
	}
}
