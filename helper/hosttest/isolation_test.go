package hosttest

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

type isolationFixture struct {
	t      *testing.T
	home   string
	host   string
	helper string
}

func newIsolationFixture(t *testing.T) *isolationFixture {
	t.Helper()
	requireLinux(t)
	home := newTempHome(t)
	writeClaudeStandIn(t, home, "", readUntilEnd)
	return &isolationFixture{
		t:      t,
		home:   home,
		host:   hostScriptPath(t),
		helper: helperBinaryPath(t),
	}
}

func (f *isolationFixture) run(name string, args ...string) string {
	f.t.Helper()
	return runHost(f.t, f.home, args, named(name))
}

func (f *isolationFixture) start(name, key string) {
	f.t.Helper()
	f.run(name, "bash", f.host, "start", key, f.home, "t", "-p")
}

func (f *isolationFixture) hostObjects(name string) []map[string]any {
	f.t.Helper()
	out := f.run(name, f.helper, "hosts")
	var items []map[string]any
	for _, line := range strings.Split(out, "\n") {
		if !strings.HasPrefix(line, "{") {
			continue
		}
		var obj map[string]any
		if err := json.Unmarshal([]byte(line), &obj); err != nil {
			f.t.Fatalf("hosts 输出不是 JSON：%q %v", line, err)
		}
		items = append(items, obj)
	}
	return items
}

func (f *isolationFixture) hostKeys(name string) []string {
	f.t.Helper()
	var keys []string
	for _, item := range f.hostObjects(name) {
		k, _ := item["key"].(string)
		keys = append(keys, k)
	}
	return keys
}

func (f *isolationFixture) pid(name, key string) int {
	f.t.Helper()
	return readPidFile(f.t, filepath.Join(f.home, ".cache", name, "hosts", key))
}

func TestHostsStayWithTheirOwnPackage(t *testing.T) {
	f := newIsolationFixture(t)
	// 旧版正式版不传 ZETA_NAME：落在原来的 ~/.cache/zeta，新版正式版（传 zeta）照样接得上
	f.start("", "k-release")
	f.start(devName, "k-dev")
	releasePid := f.pid(releaseName, "k-release")
	devPid := f.pid(devName, "k-dev")
	if !alive(releasePid) || !alive(devPid) {
		t.Fatal("两个包的进程应该都活着")
	}
	if fileExists(filepath.Join(f.home, ".cache", releaseName, "hosts", "k-dev")) {
		t.Fatal("正式版目录里出现了 k-dev")
	}
	if fileExists(filepath.Join(f.home, ".cache", devName, "hosts", "k-release")) {
		t.Fatal("测试版目录里出现了 k-release")
	}

	if got := f.hostKeys(releaseName); !slices.Equal(got, []string{"k-release"}) {
		t.Fatalf("正式版 hosts=%v", got)
	}
	if got := f.hostKeys(devName); !slices.Equal(got, []string{"k-dev"}) {
		t.Fatalf("测试版 hosts=%v", got)
	}

	// 测试版结束不了正式版的对话
	f.run(devName, "bash", f.host, "stop", "k-release")
	if !alive(releasePid) {
		t.Fatal("测试版 stop 不应结束正式版进程")
	}
	if got := f.hostKeys(releaseName); !slices.Equal(got, []string{"k-release"}) {
		t.Fatalf("正式版 hosts=%v", got)
	}

	f.run(devName, "bash", f.host, "stop", "k-dev")
	if !waitUntil(60*time.Second, func() bool { return !alive(devPid) }) {
		t.Fatal("测试版进程没退出")
	}
	if got := f.hostKeys(devName); len(got) != 0 {
		t.Fatalf("测试版 hosts 应为空：%v", got)
	}
	if !alive(releasePid) {
		t.Fatal("正式版进程不应受影响")
	}

	f.run(releaseName, "bash", f.host, "stop", "k-release")
	if !waitUntil(60*time.Second, func() bool { return !alive(releasePid) }) {
		t.Fatal("正式版进程没退出")
	}
}

func TestHostTitleComesFromTranscript(t *testing.T) {
	f := newIsolationFixture(t)
	f.start(releaseName, "k-release")
	session := "0a1b2c3d-0000-4000-8000-000000000001"
	outPath := filepath.Join(f.home, ".cache", releaseName, "hosts", "k-release", "out.jsonl")
	initLine := `{"type":"system","subtype":"init","cwd":"/p","session_id":"` + session + `","model":"claude-opus-5-5","permissionMode":"default"}` + "\n"
	outFile, err := os.OpenFile(outPath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := outFile.WriteString(initLine); err != nil {
		_ = outFile.Close()
		t.Fatal(err)
	}
	_ = outFile.Close()

	transcript := filepath.Join(f.home, ".claude", "projects", "-p", session+".jsonl")
	userLine := `{"type":"user","message":{"role":"user","content":"第一句话"},"cwd":"/p"}`
	title := func() string {
		items := f.hostObjects(releaseName)
		if len(items) != 1 {
			t.Fatalf("hosts 数量=%d，应为 1", len(items))
		}
		v, _ := items[0]["title"].(string)
		return v
	}

	writeFile(t, transcript, userLine+"\n"+`{"type":"custom-title","customTitle":"改过的"}`+"\n"+`{"type":"ai-title","aiTitle":"自动的"}`+"\n", 0o644)
	if got := title(); got != "改过的" {
		t.Fatalf("标题=%q，应为 改过的", got)
	}
	writeFile(t, transcript, userLine+"\n"+`{"type":"ai-title","aiTitle":"自动的"}`+"\n", 0o644)
	if got := title(); got != "自动的" {
		t.Fatalf("标题=%q，应为 自动的", got)
	}
	writeFile(t, transcript, userLine+"\n", 0o644)
	if got := title(); got != "t" {
		t.Fatalf("标题=%q，应为 t", got)
	}
	writeFile(t, filepath.Join(f.home, ".cache", releaseName, "hosts", "k-release", "title"), "", 0o644)
	if got := title(); got != "第一句话" {
		t.Fatalf("标题=%q，应为 第一句话", got)
	}
}
