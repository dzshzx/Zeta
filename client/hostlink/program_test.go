package hostlink

import (
	"bytes"
	"context"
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
	orig.Build = 42
	orig.Download = func(arch string) string { return "https://example.invalid/" + arch }
	orig.queues.Store("box\x00zeta", &sync.Mutex{})

	cloned := orig.Clone()
	if cloned == orig {
		t.Fatal("Clone() should return a distinct *Program")
	}
	if cloned.Name != orig.Name || cloned.Version != orig.Version || cloned.Build != orig.Build {
		t.Fatalf("cloned metadata = (%q, %q, %d), want (%q, %q, %d)", cloned.Name, cloned.Version, cloned.Build, orig.Name, orig.Version, orig.Build)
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
func (s *scripted) StartPlain(context.Context, string) (*sshlink.Process, error) {
	return nil, fmt.Errorf("scripted: 没有 StartPlain")
}

func (s *scripted) Run(_ context.Context, command string, stdin []byte, timeout time.Duration, plain bool) (sshlink.Result, error) {
	run := scriptedRun{command: command, sent: len(stdin), limit: timeout, plain: plain}
	s.mu.Lock()
	s.runs = append(s.runs, run)
	s.mu.Unlock()
	return s.answer(run), nil
}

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

func TestDownloadComesFirstBeforeUpload(t *testing.T) {
	const url = "https://example.com/zeta-helper-linux-amd64.gz"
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
	if r, err := p.Ensure(shell); err != nil || r.Code != 0 {
		t.Fatalf("%v %+v", err, r)
	}
	var downloads []scriptedRun
	for _, run := range host.runs {
		if strings.Contains(run.command, url) {
			downloads = append(downloads, run)
		}
	}
	if len(downloads) != 1 || downloads[0].plain || downloads[0].sent != 0 {
		t.Errorf("要在登录 shell 里下载一次：%+v", downloads)
	}
	if len(host.uploads()) != 1 {
		t.Errorf("传了 %d 次，要 1 次", len(host.uploads()))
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

func TestInstallScriptSyntaxPOSIXAndBash(t *testing.T) {
	p := NewProgram(ZetaHelper, map[string][]byte{"amd64": installBinary})
	p.Build = 10
	scripts := []struct {
		name string
		cmd  string
	}{
		{"install", p.InstallCommand(testName, installBinary)},
		{"download", p.DownloadCommand(testName, installBinary, "https://example.invalid/zeta-helper.gz")},
	}
	for _, shell := range []string{"sh", "bash"} {
		if _, err := exec.LookPath(shell); err != nil {
			continue
		}
		for _, sc := range scripts {
			c := exec.Command(shell, "-n", "-c", sc.cmd)
			if out, err := c.CombinedOutput(); err != nil {
				t.Fatalf("%s -n 校验 %s 失败：%v\n%s", shell, sc.name, err, out)
			}
		}
	}
}

func runInstallInHome(t *testing.T, home string, p *Program, envExtra ...string) {
	t.Helper()
	c := exec.Command("sh", "-c", p.InstallCommand(testName, installBinary))
	env := append(os.Environ(), "HOME="+home)
	env = append(env, envExtra...)
	c.Env = env
	c.Stdin = bytes.NewReader(packed(t, installBinary))
	if out, err := c.CombinedOutput(); err != nil {
		t.Fatalf("装 %s (build=%d) 失败：%v: %s", p.Version, p.Build, err, out)
	}
}

func assertHelperLinksTarget(t *testing.T, home, wantTarget string) {
	t.Helper()
	dir := filepath.Join(home, ".cache", testName, "bin")
	for _, name := range HelperLinks {
		got, err := os.Readlink(filepath.Join(dir, name))
		if err != nil || got != wantTarget {
			t.Fatalf("软链 %s = %q (err=%v)，要 %q", name, got, err, wantTarget)
		}
	}
}

func readBuildFile(t *testing.T, home string) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(home, ".cache", testName, "."+ZetaHelper+".build"))
	if err != nil {
		t.Fatalf("读取 build 文件失败：%v", err)
	}
	return strings.TrimSpace(string(raw))
}

func TestInstallMonotonicBuildUpgradeAndDowngradeGuard(t *testing.T) {
	home := t.TempDir()
	newVer := func(tag string, build int64) *Program {
		p := NewProgram(ZetaHelper, map[string][]byte{"amd64": []byte(tag)})
		p.Build = build
		return p
	}
	v9 := newVer("v9", 9)
	v10 := newVer("v10", 10)
	v9Late := newVer("v9-late", 9)
	vDev0 := newVer("v0-dev", 0)
	v11 := newVer("v11", 11)

	// 1. 首次装 v9 -> 软链指向 v9，构建号记为 9。
	runInstallInHome(t, home, v9)
	assertHelperLinksTarget(t, home, ZetaHelper+"-"+v9.Version)
	if got := readBuildFile(t, home); got != "9" {
		t.Fatalf("build = %q, want 9", got)
	}

	// 2. 高构建号 v10 升级 -> 软链切到 v10，构建号升至 10。
	runInstallInHome(t, home, v10)
	assertHelperLinksTarget(t, home, ZetaHelper+"-"+v10.Version)
	if got := readBuildFile(t, home); got != "10" {
		t.Fatalf("build = %q, want 10", got)
	}

	// 3. 旧构建号 v9-late 到达 -> 自身版本文件落地，但软链绝不降级，仍指向 v10 且 build 仍为 10。
	runInstallInHome(t, home, v9Late)
	if _, err := os.Stat(filepath.Join(home, v9Late.RelativePath(testName))); err != nil {
		t.Fatalf("v9-late 自身版本文件应存在：%v", err)
	}
	assertHelperLinksTarget(t, home, ZetaHelper+"-"+v10.Version)
	if got := readBuildFile(t, home); got != "10" {
		t.Fatalf("旧构建号不得降级 build，got = %q, want 10", got)
	}

	// 4. 未声明构建号（Build=0）同样不得降级已有高构建号软链。
	runInstallInHome(t, home, vDev0)
	assertHelperLinksTarget(t, home, ZetaHelper+"-"+v10.Version)
	if got := readBuildFile(t, home); got != "10" {
		t.Fatalf("Build=0 不得降级 build，got = %q, want 10", got)
	}

	// 5. 更高构建号 v11 升级 -> 软链正常切到 v11，build 升至 11。
	runInstallInHome(t, home, v11)
	assertHelperLinksTarget(t, home, ZetaHelper+"-"+v11.Version)
	if got := readBuildFile(t, home); got != "11" {
		t.Fatalf("build = %q, want 11", got)
	}

	// 6. bin/ 被整体清空而 .build 残留时，应能自愈重建软链（兼容设备测试重建 bin 目录）。
	if err := os.RemoveAll(filepath.Join(home, ".cache", testName, "bin")); err != nil {
		t.Fatal(err)
	}
	runInstallInHome(t, home, vDev0)
	assertHelperLinksTarget(t, home, ZetaHelper+"-"+vDev0.Version)
	if got := readBuildFile(t, home); got != "0" {
		t.Fatalf("清空 bin 后自愈 build = %q, want 0", got)
	}
}

func TestInstallReadlinkTargetProtection(t *testing.T) {
	home := t.TempDir()
	newVer := func(tag string, build int64) *Program {
		p := NewProgram(ZetaHelper, map[string][]byte{"amd64": []byte(tag)})
		p.Build = build
		return p
	}
	v10 := newVer("protect-v10", 10)
	v9 := newVer("protect-v9", 9)
	v8 := newVer("protect-v8", 8)
	v7 := newVer("protect-v7", 7)
	v6 := newVer("protect-v6", 6)

	setAge := func(p *Program, age time.Duration) {
		t.Helper()
		at := time.Now().Add(-age)
		if err := os.Chtimes(filepath.Join(home, p.RelativePath(testName)), at, at); err != nil {
			t.Fatal(err)
		}
	}

	// 先装 v10（构建号 10）并把 mtime 调成最早（5 小时前），再依次装更晚 mtime 的旧构建 v9、v8。
	// v10 按 mtime 排在第 3 位（超出 KeptVersions=2），但因全部 HelperLinks 仍指向 v10，必须受 readlink 保护不被删除。
	runInstallInHome(t, home, v10)
	setAge(v10, 5*time.Hour)

	runInstallInHome(t, home, v9)
	setAge(v9, 2*time.Hour)

	runInstallInHome(t, home, v8)
	setAge(v8, 1*time.Hour)

	assertHelperLinksTarget(t, home, ZetaHelper+"-"+v10.Version)
	if _, err := os.Stat(filepath.Join(home, v10.RelativePath(testName))); err != nil {
		t.Fatalf("被软链指向的 v10 不应被清理误删：%v", err)
	}
	if _, err := os.Stat(filepath.Join(home, v8.RelativePath(testName))); err != nil {
		t.Fatalf("刚装好的 v8 不应被删：%v", err)
	}

	// 进一步验证：即便某一条软链（如 zeta-phone-use）独立指向另一旧版 v7（mtime 最老），清理也不得删掉 v7。
	runInstallInHome(t, home, v7)
	setAge(v7, 6*time.Hour)
	dir := filepath.Join(home, ".cache", testName, "bin")
	if err := os.Remove(filepath.Join(dir, ZetaPhoneUse)); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(ZetaHelper+"-"+v7.Version, filepath.Join(dir, ZetaPhoneUse)); err != nil {
		t.Fatal(err)
	}

	runInstallInHome(t, home, v6)
	if _, err := os.Stat(filepath.Join(home, v10.RelativePath(testName))); err != nil {
		t.Fatalf("zeta-helper 软链目标 v10 被误删：%v", err)
	}
	if _, err := os.Stat(filepath.Join(home, v7.RelativePath(testName))); err != nil {
		t.Fatalf("zeta-phone-use 软链目标 v7 被误删：%v", err)
	}
}

func buildNoFlockPath(t *testing.T) string {
	t.Helper()
	binDir := t.TempDir()
	tools := []string{
		"sh", "mkdir", "rmdir", "mktemp", "rm", "mv", "chmod",
		"gzip", "sha256sum", "ls", "tail", "cat", "ln", "readlink", "sleep",
	}
	for _, name := range tools {
		p, err := exec.LookPath(name)
		if err != nil {
			t.Fatalf("缺少基础工具 %s：%v", name, err)
		}
		if err := os.Symlink(p, filepath.Join(binDir, name)); err != nil {
			t.Fatal(err)
		}
	}
	return binDir
}

func TestInstallPOSIXMkdirFallbackLockAndConcurrentMixedBuilds(t *testing.T) {
	noFlockPath := buildNoFlockPath(t)
	v9 := NewProgram(ZetaHelper, map[string][]byte{"amd64": []byte("race-v9")})
	v9.Build = 9
	v10 := NewProgram(ZetaHelper, map[string][]byte{"amd64": []byte("race-v10")})
	v10.Build = 10

	for _, tc := range []struct {
		name     string
		envExtra []string
		workers  int
	}{
		{name: "flock", envExtra: nil, workers: 16},
		{name: "posix_mkdir_fallback", envExtra: []string{"PATH=" + noFlockPath}, workers: 8},
	} {
		t.Run(tc.name, func(t *testing.T) {
			home := t.TempDir()
			cmd9 := v9.InstallCommand(testName, installBinary)
			cmd10 := v10.InstallCommand(testName, installBinary)
			payload := packed(t, installBinary)

			start := make(chan struct{})
			errs := make(chan error, tc.workers)
			var wg sync.WaitGroup
			for i := range tc.workers {
				cmdStr := cmd9
				if i%2 == 0 {
					cmdStr = cmd10
				}
				wg.Go(func() {
					<-start
					c := exec.Command("sh", "-c", cmdStr)
					env := append(os.Environ(), "HOME="+home)
					env = append(env, tc.envExtra...)
					c.Env = env
					c.Stdin = bytes.NewReader(payload)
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

			// 无论并发完成顺序如何，单调构建号守卫 + 跨进程锁都保证最终软链指向更高构建号 v10。
			assertHelperLinksTarget(t, home, ZetaHelper+"-"+v10.Version)
			if got := readBuildFile(t, home); got != "10" {
				t.Fatalf("并发混装后 build = %q, want 10", got)
			}
			// 降级锁目录不得残留。
			if _, err := os.Stat(filepath.Join(home, ".cache", testName, "."+ZetaHelper+".lock.d")); !os.IsNotExist(err) {
				t.Fatalf("POSIX mkdir 锁目录未清理：%v", err)
			}
			// bin/ 目录内不得残留任何临时文件或临时链接。
			entries, err := os.ReadDir(filepath.Join(home, ".cache", testName, "bin"))
			if err != nil {
				t.Fatal(err)
			}
			for _, e := range entries {
				if strings.HasPrefix(e.Name(), ".") {
					t.Errorf("bin/ 中残留隐藏临时文件：%s", e.Name())
				}
			}
		})
	}
}

func TestInstallCorruptPayloadFailsCleanly(t *testing.T) {
	home := t.TempDir()
	c := exec.Command("sh", "-c", installFixture.InstallCommand(testName, installBinary))
	c.Env = append(os.Environ(), "HOME="+home)
	c.Stdin = bytes.NewReader(packed(t, []byte("wrong-content")))
	out, err := c.CombinedOutput()
	if err == nil {
		t.Fatalf("错误哈希载荷不应安装成功：%s", out)
	}
	if !strings.Contains(string(out), "没有完整传过去") {
		t.Fatalf("错误提示不符：%s", out)
	}
	if entries, _ := os.ReadDir(filepath.Join(home, ".cache", testName, "bin")); len(entries) != 0 {
		t.Fatalf("失败后 bin/ 不应残留文件：%v", entries)
	}
}

func TestInstallLockIntegerSleepCapsAt60(t *testing.T) {
	binDir := t.TempDir()
	for _, name := range []string{"sh", "mkdir", "rmdir", "mktemp", "rm", "mv", "chmod", "gzip", "sha256sum", "ls", "tail", "cat", "ln", "readlink"} {
		p, err := exec.LookPath(name)
		if err != nil {
			t.Fatalf("缺少基础工具 %s：%v", name, err)
		}
		if err := os.Symlink(p, filepath.Join(binDir, name)); err != nil {
			t.Fatal(err)
		}
	}
	// 模拟仅支持整数秒的 sleep：拒绝小数秒，对整数秒立即返回并计数。
	countFile := filepath.Join(t.TempDir(), "sleep-count")
	sleepShim := filepath.Join(binDir, "sleep")
	shimBody := "#!/bin/sh\ncase \"$1\" in *.*) exit 1 ;; esac\nprintf 'x' >> " + Quote(countFile) + "\nexit 0\n"
	if err := os.WriteFile(sleepShim, []byte(shimBody), 0o755); err != nil {
		t.Fatal(err)
	}

	home := t.TempDir()
	lockDir := filepath.Join(home, ".cache", testName, "."+ZetaHelper+".lock.d")
	if err := os.MkdirAll(lockDir, 0o755); err != nil {
		t.Fatal(err)
	}
	c := exec.Command("sh", "-c", installFixture.InstallCommand(testName, installBinary))
	c.Env = []string{"HOME=" + home, "PATH=" + binDir}
	c.Stdin = bytes.NewReader(packed(t, installBinary))
	if err := c.Run(); err == nil {
		t.Fatal("锁一直被占时应超时退出非 0")
	}
	raw, err := os.ReadFile(countFile)
	if err != nil {
		t.Fatal(err)
	}
	if len(raw) != 59 {
		t.Fatalf("整数秒 sleep 宿主机应最多等 59 次间隔后在第 60 次退出（上限 60 秒），实际 sleep 次数=%d", len(raw))
	}
}
