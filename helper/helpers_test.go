package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/conv"
	"github.com/dzshzx/Zeta/helper/transcript"
)

// 测试用的小工具：在临时家目录里写文件、跑命令、解析输出。

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func writeLines(t *testing.T, path string, lines ...string) {
	t.Helper()
	writeFile(t, path, strings.Join(lines, "\n")+"\n")
}

// age 把 path 的修改时刻改到 ago 之前。
func age(t *testing.T, path string, ago time.Duration) {
	t.Helper()
	when := time.Now().Add(-ago)
	if err := os.Chtimes(path, when, when); err != nil {
		t.Fatal(err)
	}
}

func testEnv(t *testing.T) *env {
	t.Helper()
	e := newEnvAt(t.TempDir(), "zeta")
	e.tmpDir = t.TempDir()
	return e
}

// call 跑一个命令，返回解析后的输出行。
func call(t *testing.T, e *env, args ...string) ([]obj, error) {
	t.Helper()
	var buf bytes.Buffer
	o := newEmitter(&buf)
	err := runCommand(e, o, args)
	o.flush()
	return outputLines(t, buf.Bytes()), err
}

func mustCall(t *testing.T, e *env, args ...string) []obj {
	t.Helper()
	out, err := call(t, e, args...)
	if err != nil {
		t.Fatalf("%v: %v", args, err)
	}
	return out
}

// mustHistory 读一段历史（readHistory），失败时中止测试。
func mustHistory(t *testing.T, e *env, req conv.HistoryRequest) conv.HistoryResult {
	t.Helper()
	res, err := readHistory(e, req)
	if err != nil {
		t.Fatalf("history %+v: %v", req, err)
	}
	return res
}

// mustSubagent 读一段子代理记录（readSubagent），失败时中止测试。
func mustSubagent(t *testing.T, e *env, req conv.SubagentRequest) conv.SubagentResult {
	t.Helper()
	res, err := readSubagent(e, req, subagentChunk)
	if err != nil {
		t.Fatalf("subagent %+v: %v", req, err)
	}
	return res
}

func msgText(m *transcript.Message) string {
	if m == nil {
		return ""
	}
	if m.Content.Blocks == nil {
		return m.Content.Text
	}
	var parts []string
	for _, b := range m.Content.Blocks {
		if b.Type == "text" {
			parts = append(parts, b.Text)
		}
	}
	return strings.Join(parts, "|")
}

// outputLines 把一行一个 JSON 的输出解析成 obj（数字保留原样）。
func outputLines(t *testing.T, data []byte) []obj {
	t.Helper()
	var out []obj
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		if line == "" {
			continue
		}
		out = append(out, jsonObj(t, json.RawMessage(line)))
	}
	return out
}

// jsonObj 把核心方法的结果按 JSON 转成 obj（数字保留原样），断言照 JSON 的字段名写。
func jsonObj(t *testing.T, v any) obj {
	t.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	var m obj
	if err := dec.Decode(&m); err != nil {
		t.Fatalf("not a JSON object: %s", data)
	}
	return m
}

func num(t *testing.T, v any) int64 {
	t.Helper()
	n, ok := v.(json.Number)
	if !ok {
		t.Fatalf("not a number: %#v", v)
	}
	i, err := n.Int64()
	if err != nil {
		t.Fatal(err)
	}
	return i
}

func textOf(e obj) string {
	var parts []string
	for _, b := range asList(asObj(e["message"])["content"]) {
		if m := asObj(b); m["type"] == "text" {
			parts = append(parts, asString(m["text"]))
		}
	}
	return strings.Join(parts, "|")
}

// stub 起一个命令行里带 claude 的脚本 body（第一个参数是 dir），另加环境变量 env，返回 pid 和它退出后关闭的通道。
// 测试本身跑在 Zeta 托管的 Claude Code 里时会继承它的记号（hostMark），这里去掉，只留 env 里给的。
func stub(t *testing.T, body, dir string, env ...string) (int, <-chan struct{}) {
	t.Helper()
	script := filepath.Join(t.TempDir(), "claude")
	writeFile(t, script, "#!/bin/bash\n"+body)
	if err := os.Chmod(script, 0o755); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(script, dir)
	// 跑测试的环境自己的 ZETA_HOST、SSH_CONNECTION 不传给假进程：要的由 env 给
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, hostMark+"=") && !strings.HasPrefix(kv, "SSH_CONNECTION=") {
			cmd.Env = append(cmd.Env, kv)
		}
	}
	cmd.Env = append(cmd.Env, env...)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() { _ = cmd.Wait(); close(done) }()
	t.Cleanup(func() { _ = cmd.Process.Kill(); <-done })
	return cmd.Process.Pid, done
}

// trapped 起一个设了 trap 的 stub，一直跑着；trap 设好后才返回。
func trapped(t *testing.T, trap string, env ...string) (int, <-chan struct{}) {
	t.Helper()
	ready := filepath.Join(t.TempDir(), "ready")
	pid, done := stub(t, trap+"\n: > \"$1\"\nwhile :; do sleep 0.05; done\n", ready, env...)
	waitFile(t, ready)
	return pid, done
}

// tui 是终端里的 Claude Code：收到 SIGINT 就退出（照 /exit），[stubborn] 时不理它；env 是另加的环境变量。
func tui(t *testing.T, stubborn bool, env ...string) (int, <-chan struct{}) {
	t.Helper()
	if stubborn {
		return trapped(t, "trap '' INT", env...)
	}
	return trapped(t, "trap 'exit 0' INT", env...)
}

func waitFile(t *testing.T, path string) {
	t.Helper()
	waitFor(t, func() bool { _, err := os.Stat(path); return err == nil })
}

// waitFor 每 10 毫秒看一次 cond，30 秒内没等到就让测试失败（上限只防卡死，条件一成立就返回）。
func waitFor(t *testing.T, cond func() bool) {
	t.Helper()
	for deadline := time.Now().Add(30 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		if cond() {
			return
		}
	}
	t.Fatal("等了 30 秒没等到")
}

// registerStatus 像 Claude Code 那样登记，带上忙闲状态（空串时不写这一项）。
func registerStatus(t *testing.T, e *env, pid int, session, status, waitingFor string) {
	t.Helper()
	extra := ""
	if status != "" {
		extra += `,"status":"` + status + `"`
	}
	if waitingFor != "" {
		extra += `,"waitingFor":"` + waitingFor + `"`
	}
	register(t, e, pid, session, "", extra)
}

func stillUp(done <-chan struct{}) bool {
	select {
	case <-done:
		return false
	default:
		return true
	}
}

// searched 跑一次 searchSessions（核心的 sessions.search 用的那份），命中按 JSON 转成 obj。
func searched(t *testing.T, e *env, query string) ([]obj, searchDone, error) {
	t.Helper()
	var found []obj
	done, err := searchSessions(context.Background(), e, query, "", func(m searchMatch) { found = append(found, jsonObj(t, m)) })
	return found, done, err
}
