package hosttest

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type fakeClaudeFixture struct {
	t    *testing.T
	home string
	host string
}

func newFakeClaudeFixture(t *testing.T) *fakeClaudeFixture {
	t.Helper()
	requireLinuxAndJq(t)
	home := newTempHome(t)
	writeClaudeStandIn(t, home, "", readUntilEnd)
	return &fakeClaudeFixture{
		t:    t,
		home: home,
		host: hostScriptPath(t),
	}
}

func (f *fakeClaudeFixture) fakeDir() string {
	return filepath.Join(f.home, ".config", "zeta-dev", "fake-claude")
}

func (f *fakeClaudeFixture) installFake() {
	f.t.Helper()
	script := fakeClaudeScriptBytes(f.t)
	if err := os.MkdirAll(f.fakeDir(), 0o755); err != nil {
		f.t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(f.fakeDir(), "fake-claude.sh"), script, 0o755); err != nil {
		f.t.Fatal(err)
	}
	writeFile(f.t, filepath.Join(f.fakeDir(), "scenario.jsonl"), `{"steps":[{"text":"剧本里的回答","delay":0}]}`+"\n", 0o644)
}

func (f *fakeClaudeFixture) start(name, key string, extra ...string) string {
	f.t.Helper()
	args := append([]string{
		"bash", f.host, "start", key, f.home, "t",
		"-p", "--input-format", "stream-json", "--output-format", "stream-json",
	}, extra...)
	return runHost(f.t, f.home, args, named(name))
}

func (f *fakeClaudeFixture) hostDir(name, key string) string {
	if name == "" {
		name = releaseName
	}
	return filepath.Join(f.home, ".cache", name, "hosts", key)
}

func (f *fakeClaudeFixture) pid(name, key string) int {
	f.t.Helper()
	return readPidFile(f.t, f.hostDir(name, key))
}

func TestDevRunsTheFakeWhileAScenarioIsInPlace(t *testing.T) {
	f := newFakeClaudeFixture(t)
	f.installFake()
	f.start(devName, "k-dev")
	pid := f.pid(devName, "k-dev")
	line := cmdLineOf(t, pid)
	if !strings.Contains(line, "fake-claude/fake-claude.sh") {
		t.Fatalf("应运行 fake-claude.sh：%s", line)
	}

	userMsg := `{"type":"user","uuid":"0a1b2c3d-0000-4000-8000-000000000001","message":{"role":"user","content":[{"type":"text","text":"hi"}]}}` + "\n"
	writeFile(t, filepath.Join(f.hostDir(devName, "k-dev"), "in"), userMsg, 0o644)
	outPath := filepath.Join(f.hostDir(devName, "k-dev"), "out.jsonl")
	if !waitUntil(60*time.Second, func() bool {
		b, err := os.ReadFile(outPath)
		if err != nil {
			return false
		}
		s := string(b)
		return strings.Contains(s, `"type":"result"`) && strings.Contains(s, `"state":"completed"`)
	}) {
		t.Fatal("没等到这一轮结束")
	}
	data, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	if !strings.Contains(text, `"fake_claude":true`) ||
		!strings.Contains(text, "剧本里的回答") ||
		!strings.Contains(text, `"state":"completed"`) {
		t.Fatalf("输出不对：%s", text)
	}

	if err := os.RemoveAll(f.fakeDir()); err != nil {
		t.Fatal(err)
	}
	if !waitUntil(60*time.Second, func() bool { return !alive(pid) }) {
		t.Fatal("剧本删了，假 Claude 还在")
	}
	f.start(devName, "k-dev")
	if strings.Contains(cmdLineOf(t, f.pid(devName, "k-dev")), "fake-claude") {
		t.Fatal("删剧本后不应再跑假 Claude")
	}
}

func TestDevStartsNewConversationsOnHaikuUnlessAModelSessionOrRelayIsGiven(t *testing.T) {
	f := newFakeClaudeFixture(t)
	const haiku = "--model claude-haiku-5-5"
	started := 0
	launched := func(name string, extra ...string) string {
		key := fmt.Sprintf("k-%d", started)
		started++
		f.start(name, key, extra...)
		return cmdLineOf(t, f.pid(name, key))
	}

	first := launched(devName)
	if !strings.Contains(first, filepath.Join(f.home, "bin", "claude")) || !strings.HasSuffix(first, haiku+" ") {
		t.Fatalf("默认应补 haiku：%q", first)
	}
	cases := [][]string{
		{"--model", "sonnet"},
		{"--resume", "0a1b2c3d-0000-4000-8000-000000000002"},
		{"--resume", "0a1b2c3d-0000-4000-8000-000000000002", "--fork-session"},
		{"--settings", "/nonexistent/relay.json"},
	}
	for _, extra := range cases {
		if got := launched(devName, extra...); strings.Contains(got, haiku) {
			t.Fatalf("%v 不应补 haiku：%s", extra, got)
		}
	}
	f.installFake()
	if got := launched(devName); strings.Contains(got, haiku) {
		t.Fatalf("假 Claude 不应补 haiku：%s", got)
	}
	if got := launched(releaseName); strings.Contains(got, haiku) {
		t.Fatalf("正式版不应补 haiku：%s", got)
	}
}

func TestReleaseAlwaysRunsTheRealClaude(t *testing.T) {
	f := newFakeClaudeFixture(t)
	f.installFake()
	f.start(releaseName, "k-release")
	f.start("", "k-old")
	for _, item := range []struct{ name, key string }{
		{releaseName, "k-release"},
		{"", "k-old"},
	} {
		line := cmdLineOf(t, f.pid(item.name, item.key))
		if !strings.Contains(line, filepath.Join(f.home, "bin", "claude")) || strings.Contains(line, "fake-claude") {
			t.Fatalf("正式版应运行真 claude：%s", line)
		}
	}
}
