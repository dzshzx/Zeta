package hostlink

import (
	"bytes"
	"crypto/rand"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/client/sshlink"
)

var (
	installFixture = NewProgram(ZetaHelper, map[string][]byte{"arm64": nil, "amd64": nil})
	installBinary  = []byte("#!/bin/sh\necho ok\n")
)

func packed(t testing.TB, data []byte) []byte {
	t.Helper()
	out, err := gzipped(data)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestProgramCloneSharesReadonlyBinariesAndIsolatesMutableState(t *testing.T) {
	t.Parallel()
	if (*Program)(nil).Clone() != nil {
		t.Fatal("nil.Clone() should return nil")
	}
	orig := NewProgram(ZetaHelper, map[string][]byte{"arm64": []byte("a"), "amd64": []byte("b")})
	orig.Download = func(arch string) string { return "https://example.invalid/" + arch }
	orig.queues.Store("box\x00zeta", &sync.Mutex{})

	cloned := orig.Clone()
	if cloned == orig {
		t.Fatal("Clone() should return a distinct *Program")
	}
	if cloned.Name != orig.Name || cloned.Version != orig.Version {
		t.Fatalf("cloned metadata = (%q, %q), want (%q, %q)", cloned.Name, cloned.Version, orig.Name, orig.Version)
	}
	if cloned.Download == nil || cloned.Download("arm64") != "https://example.invalid/arm64" {
		t.Fatal("Clone() should copy Download callback")
	}
	if _, loaded := cloned.queues.Load("box\x00zeta"); loaded {
		t.Fatal("Clone() must start with a fresh queues map")
	}
	cloned.Download = nil
	if orig.Download == nil {
		t.Fatal("mutating cloned.Download must not affect original")
	}
}

func TestInstallCommandMatchesTestdata(t *testing.T) {
	want, err := os.ReadFile("testdata/install-command.txt")
	if err != nil {
		t.Fatal(err)
	}
	if got := installFixture.InstallCommand(testName, installBinary); got != strings.TrimSuffix(string(want), "\n") {
		t.Errorf("安装命令变了，照这个改 testdata/install-command.txt：\n%s", got)
	}
}

func TestConcurrentInstallsAllSucceed(t *testing.T) {
	p := installFixture
	command := p.InstallCommand(testName, installBinary)
	home := t.TempDir()
	const rounds, together = 10, 16
	for range rounds {
		start := make(chan struct{})
		errs := make(chan error, together)
		var wg sync.WaitGroup
		for range together {
			wg.Go(func() {
				<-start
				c := exec.Command("bash", "-c", command)
				c.Env = append(os.Environ(), "HOME="+home)
				c.Stdin = bytes.NewReader(packed(t, installBinary))
				if out, err := c.CombinedOutput(); err != nil {
					errs <- fmt.Errorf("%v: %s", err, out)
				}
			})
		}
		close(start)
		wg.Wait()
		close(errs)
		for err := range errs {
			t.Fatal(err)
		}
	}
	installed := filepath.Join(home, p.RelativePath(testName))
	dir := filepath.Dir(installed)
	for _, name := range HelperLinks {
		if link, err := os.Readlink(filepath.Join(dir, name)); err != nil || link != filepath.Base(installed) {
			t.Errorf("%s 链接：%q %v", name, link, err)
		}
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	if want := installedNames(filepath.Base(installed)); !slices.Equal(names, want) {
		t.Errorf("装完留下 %q，要 %q（临时文件、临时链接都不留）", names, want)
	}
}

func installedNames(file string) []string {
	return slices.Sorted(slices.Values(append([]string{file}, HelperLinks...)))
}

func TestHelperLinksMatchDeviceTest(t *testing.T) {
	kt, err := os.ReadFile("../../devicetest/src/main/kotlin/com/dzshzx/zeta/devicetest/HelperInstallTest.kt")
	if err != nil {
		t.Fatal(err)
	}
	list := regexp.MustCompile(`val LINKS =\s*listOf\(([^)]*)\)`).FindSubmatch(kt)
	if list == nil {
		t.Fatal("HelperInstallTest.kt 里没找到 LINKS")
	}
	var got []string
	for _, m := range regexp.MustCompile(`"([^"]+)"`).FindAllSubmatch(list[1], -1) {
		got = append(got, string(m[1]))
	}
	if !slices.Equal(got, HelperLinks) {
		t.Errorf("HelperInstallTest 的 LINKS 是 %q，要和 HelperLinks 一样 %q", got, HelperLinks)
	}
}

func TestInstallKeepsLatestVersions(t *testing.T) {
	home := t.TempDir()
	versions := []*Program{
		NewProgram(ZetaHelper, map[string][]byte{"arm64": []byte("a")}),
		NewProgram(ZetaHelper, map[string][]byte{"arm64": []byte("b")}),
		NewProgram(ZetaHelper, map[string][]byte{"arm64": []byte("c")}),
	}
	install := func(p *Program, age time.Duration) {
		t.Helper()
		c := exec.Command("bash", "-c", p.InstallCommand(testName, installBinary))
		c.Env = append(os.Environ(), "HOME="+home)
		c.Stdin = bytes.NewReader(packed(t, installBinary))
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatalf("装 %s：%v: %s", p.Version, err, out)
		}
		at := time.Now().Add(-age)
		if err := os.Chtimes(filepath.Join(home, p.RelativePath(testName)), at, at); err != nil {
			t.Fatal(err)
		}
	}
	present := func() []string {
		t.Helper()
		var got []string
		for i, p := range versions {
			if _, err := os.Stat(filepath.Join(home, p.RelativePath(testName))); err == nil {
				got = append(got, string(rune('a'+i)))
			}
		}
		return got
	}
	install(versions[0], 3*time.Hour)
	install(versions[1], 2*time.Hour)
	install(versions[0], time.Hour)
	if got := present(); !slices.Equal(got, []string{"a", "b"}) {
		t.Fatalf("交替装 a、b 后留下 %q，要两份都在", got)
	}
	install(versions[2], 0)
	if got := present(); !slices.Equal(got, []string{"a", "c"}) {
		t.Errorf("装 c 后留下 %q，要删掉装得最早的 b", got)
	}
	link, err := os.Readlink(filepath.Join(home, ".cache", testName, "bin", ZetaHelper))
	if want := ZetaHelper + "-" + versions[2].Version; err != nil || link != want {
		t.Errorf("链接：%q %v，要 %q", link, err, want)
	}
}

type scripted struct {
	mu     sync.Mutex
	runs   []scriptedRun
	answer func(run scriptedRun) sshlink.Result
}

type scriptedRun struct {
	command string
	sent    int
	limit   time.Duration
	plain   bool
}

func (s *scripted) DisplayName() string { return "脚本主机" }
func (s *scripted) Start(string) (*sshlink.Process, error) {
	return nil, fmt.Errorf("scripted: 没有 Start")
}
func (s *scripted) StartPlain(string) (*sshlink.Process, error) {
	return nil, fmt.Errorf("scripted: 没有 StartPlain")
}

func (s *scripted) Run(command string, stdin []byte, timeout time.Duration, plain bool) (sshlink.Result, error) {
	run := scriptedRun{command: command, sent: len(stdin), limit: timeout, plain: plain}
	s.mu.Lock()
	s.runs = append(s.runs, run)
	s.mu.Unlock()
	return s.answer(run), nil
}

func (s *scripted) LinkProblem(r sshlink.Result) string { return remoteLinkProblem(s.DisplayName(), r) }

func (s *scripted) uploads() []scriptedRun {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []scriptedRun
	for _, r := range s.runs {
		if r.sent > 0 {
			out = append(out, r)
		}
	}
	return out
}

var missingAMD64 = sshlink.Result{Code: Missing, Stderr: ZetaHelper + "-missing x86_64\n"}

func TestUploadLimitFollowsSize(t *testing.T) {
	binary := bytes.Repeat([]byte("zeta-helper 的内容，压缩后还剩一些"), 4096)
	p := NewProgram(ZetaHelper, map[string][]byte{"amd64": binary})
	host := &scripted{answer: func(run scriptedRun) sshlink.Result {
		if run.sent > 0 {
			return sshlink.Result{Code: sshlink.ConnectionFailed, TimedOut: true}
		}
		return missingAMD64
	}}
	r, err := p.Ensure(NewShellWithTransport(host, testName))
	if err != nil {
		t.Fatal(err)
	}
	uploads := host.uploads()
	if len(uploads) != 1 {
		t.Fatalf("传了 %d 次，要 1 次", len(uploads))
	}
	sent := len(packed(t, binary))
	if uploads[0].sent != sent || sent >= len(binary) {
		t.Errorf("传了 %d 字节，要压缩后的 %d 字节（原来 %d）", uploads[0].sent, sent, len(binary))
	}
	if want := time.Minute + time.Duration(sent)*time.Second/slowestUplink; uploads[0].limit != want {
		t.Errorf("时限 %v，要 %v", uploads[0].limit, want)
	}
	if !strings.HasPrefix(r.Stderr, "装 zeta-helper 没成功：") || !strings.Contains(r.Stderr, "网络太慢") {
		t.Errorf("超时的原因：%q", r.Stderr)
	}
}

func TestDownloadComesFirstUnlessSameDevice(t *testing.T) {
	const url = "https://example.com/zeta-helper-linux-amd64.gz"
	for _, same := range []bool{false, true} {
		p := NewProgram(ZetaHelper, map[string][]byte{"amd64": []byte("x")})
		p.Download = func(arch string) string { return "https://example.com/zeta-helper-linux-" + arch + ".gz" }
		installed := false
		host := &scripted{answer: func(run scriptedRun) sshlink.Result {
			switch {
			case strings.Contains(run.command, url):
				return sshlink.Result{Code: 1, Stderr: "curl: (22) The requested URL returned error: 404\n"}
			case run.sent > 0:
				installed = true
				return sshlink.Result{}
			case installed:
				return sshlink.Result{}
			}
			return missingAMD64
		}}
		shell := NewShellWithTransport(host, testName)
		shell.SameDevice = same
		if r, err := p.Ensure(shell); err != nil || r.Code != 0 {
			t.Fatalf("同一台设备=%v：%v %+v", same, err, r)
		}
		var downloads []scriptedRun
		for _, run := range host.runs {
			if strings.Contains(run.command, url) {
				downloads = append(downloads, run)
			}
		}
		switch {
		case same && len(downloads) != 0:
			t.Errorf("那边就在这台设备上，还是让它下载了 %d 次", len(downloads))
		case !same && (len(downloads) != 1 || downloads[0].plain || downloads[0].sent != 0):
			t.Errorf("要在登录 shell 里下载一次：%+v", downloads)
		}
		if len(host.uploads()) != 1 {
			t.Errorf("同一台设备=%v：传了 %d 次，要 1 次", same, len(host.uploads()))
		}
	}
}

// 那边自己下载的时限跟着大小走：按 curl 不放弃的最低速度（slowestDownload）连上十秒再下完压过的那一份也来得及，
// 不在快下完时被结束（程序越编越大，固定的时限迟早不够）。
func TestDownloadLimitFollowsSize(t *testing.T) {
	binary := make([]byte, 6<<20)
	if _, err := rand.Read(binary); err != nil {
		t.Fatal(err)
	}
	p := NewProgram(ZetaHelper, map[string][]byte{"amd64": binary})
	p.Download = func(string) string { return "https://example.com/zeta-helper.gz" }
	var downloads []scriptedRun
	host := &scripted{answer: func(run scriptedRun) sshlink.Result {
		if strings.Contains(run.command, "example.com") {
			downloads = append(downloads, run)
			return sshlink.Result{TimedOut: true, Code: sshlink.ConnectionFailed}
		}
		return missingAMD64
	}}
	if _, err := p.Ensure(NewShellWithTransport(host, testName)); err != nil {
		t.Fatal(err)
	}
	if len(downloads) != 1 {
		t.Fatalf("下载了 %d 次，要 1 次", len(downloads))
	}
	need := 10*time.Second + time.Duration(len(packed(t, binary)))*time.Second/slowestDownload
	if downloads[0].limit < need {
		t.Errorf("时限 %v，按最低速度下完要 %v", downloads[0].limit, need)
	}
}

func TestDownloadFailureKeepsTheReason(t *testing.T) {
	t.Parallel()
	r := sshlink.Result{Code: 1, Stderr: "curl: (28) Operation too slow.\ngzip: stdin: unexpected end of file\nzeta-helper 没有完整传过去\n"}
	if got := downloadFailure(r); !strings.Contains(got, "curl: (28) Operation too slow.") {
		t.Errorf("原因：%q", got)
	}
	if got := downloadFailure(sshlink.Result{Code: sshlink.ConnectionFailed, TimedOut: true}); got != "超时" {
		t.Errorf("超时的原因：%q", got)
	}
}

func TestUploadLinkDropIsALinkProblem(t *testing.T) {
	p := NewProgram(ZetaHelper, map[string][]byte{"amd64": []byte("x")})
	host := &scripted{answer: func(run scriptedRun) sshlink.Result {
		if run.sent > 0 {
			return sshlink.Result{Code: sshlink.ConnectionFailed}
		}
		return missingAMD64
	}}
	shell := NewShellWithTransport(host, testName)
	r, err := p.Ensure(shell)
	if err != nil || shell.LinkProblem(r) != "连不上 脚本主机：连接断了" {
		t.Errorf("%v %+v → %q", err, r, shell.LinkProblem(r))
	}
}
