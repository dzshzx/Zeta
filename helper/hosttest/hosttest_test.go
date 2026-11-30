package hosttest

import (
	"bytes"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

const (
	releaseName = "zeta"
	devName     = "zeta-dev"

	// readUntilEnd 是替身的读输入循环：一直读输入管道，和真 Claude Code 一样收到 end_session 就退出。
	readUntilEnd = `while read -r line; do case $line in *'"subtype":"end_session"'*) exit 0 ;; esac; done`
	// readForever 是卡住的替身：不理 end_session，一直读。
	readForever = `while read -r line; do :; done`
	// endSession 是发给托管进程输入管道的结束请求（同 zeta_host.sh 的 end_claude 发的 end_session）。
	endSession = `{"type":"control_request","request_id":"t","request":{"subtype":"end_session"}}` + "\n"
)

var (
	selfStart       = procStartTime(os.Getpid())
	builtHelperPath string
	helperSourceHit sync.Once
	hostScriptHit   sync.Once
	fakeScriptHit   sync.Once
)

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "hosttest-helper-")
	if err == nil {
		out := filepath.Join(dir, "zeta-helper")
		cmd := exec.Command("go", "build", "-tags", "hosttest", "-o", out, "..") // hosts 子命令只在这个构建里有（helper/hosts_hosttest.go）
		if text, buildErr := cmd.CombinedOutput(); buildErr != nil {
			err = fmt.Errorf("%w\n%s", buildErr, text)
		} else {
			builtHelperPath = out
		}
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "hosttest: 编不出测试用的 zeta-helper：", err)
		os.Exit(1)
	}
	code := m.Run()
	_ = os.RemoveAll(dir)
	os.Exit(code)
}

// searchPath 包含 ~/.local/bin 与现有 PATH，与 Kotlin TestDeps.searchPath 一致。
func searchPath() string {
	home, _ := os.UserHomeDir()
	path := os.Getenv("PATH")
	if home == "" {
		return path
	}
	localBin := filepath.Join(home, ".local", "bin")
	if path == "" {
		return localBin
	}
	return localBin + ":" + path
}

func onPath(command string) bool {
	for _, dir := range strings.Split(searchPath(), ":") {
		if dir == "" {
			continue
		}
		info, err := os.Stat(filepath.Join(dir, command))
		if err == nil && !info.IsDir() && info.Mode()&0o111 != 0 {
			return true
		}
	}
	return false
}

// requireDep 缺依赖时在本机失败，只在 CI（环境变量 CI 非空）里跳过并打印一行。
func requireDep(t *testing.T, what string, present bool) {
	t.Helper()
	if present {
		return
	}
	if os.Getenv("CI") != "" {
		t.Skipf("CI 上缺 %s", what)
	}
	t.Fatalf("缺 %s：本机测试要它，装上再跑（只在 CI 里跳过）", what)
}

func requireLinux(t *testing.T) {
	t.Helper()
	_, err := os.Stat("/proc/self/cmdline")
	requireDep(t, "Linux 的 /proc 和 bash", err == nil)
}

func requireLinuxAndJq(t *testing.T) {
	t.Helper()
	_, err := os.Stat("/proc/self/cmdline")
	requireDep(t, "Linux 的 /proc 和 bash、jq", err == nil && onPath("jq"))
}

// hostScriptPath 读取 helper/host/zeta_host.sh 以确保 go test 缓存认得脚本改动，返回其绝对路径。
func hostScriptPath(t *testing.T) string {
	t.Helper()
	rel := filepath.Join("..", "host", "zeta_host.sh")
	hostScriptHit.Do(func() {
		if _, err := os.ReadFile(rel); err != nil {
			t.Fatalf("读 %s 失败：%v", rel, err)
		}
	})
	abs, err := filepath.Abs(rel)
	if err != nil {
		t.Fatal(err)
	}
	return abs
}

// fakeClaudeScriptBytes 经 helper/testdata/fake-claude 符号链接读取 fake-claude.sh，确保 go test 缓存认得脚本改动。
func fakeClaudeScriptBytes(t *testing.T) []byte {
	t.Helper()
	rel := filepath.Join("..", "testdata", "fake-claude", "fake-claude.sh")
	data, err := os.ReadFile(rel)
	if err != nil {
		t.Fatalf("读 %s 失败：%v", rel, err)
	}
	fakeScriptHit.Do(func() {})
	return data
}

// helperBinaryPath 返回 TestMain 编好的 zeta-helper 路径，并在测试进程内扫一遍 helper 源码让 go test 缓存跟踪。
func helperBinaryPath(t *testing.T) string {
	t.Helper()
	helperSourceHit.Do(func() {
		err := filepath.WalkDir("..", func(p string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if d.IsDir() && (p == filepath.Join("..", "hosttest") || p == filepath.Join("..", "contracttest")) {
				return filepath.SkipDir
			}
			return nil
		})
		if err != nil {
			t.Fatalf("扫描 helper 源码失败：%v", err)
		}
	})
	return builtHelperPath
}

// newTempHome 建临时 HOME 并在测试结束前杀掉仍用着它的进程，避免 TempDir 清理与后台看门狗竞争。
func newTempHome(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	realDir, err := filepath.EvalSymlinks(dir)
	if err == nil {
		dir = realDir
	}
	t.Cleanup(func() {
		cleanupDirProcesses(t, dir)
	})
	return dir
}

func cleanupDirProcesses(t *testing.T, dirs ...string) {
	t.Helper()
	roots := collectRoots(dirs)
	inside := func(p string) bool {
		for _, r := range roots {
			if p == r || strings.HasPrefix(p, r+"/") {
				return true
			}
		}
		return false
	}
	deadline := time.Now().Add(60 * time.Second)
	for {
		left := processesUsing(inside)
		if len(left) == 0 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("%v 还有进程用着：%v", dirs, left)
		}
		for _, pid := range left {
			_ = syscall.Kill(pid, syscall.SIGKILL)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func collectRoots(dirs []string) []string {
	seen := make(map[string]bool, len(dirs)*2)
	var roots []string
	add := func(p string) {
		if p != "" && !seen[p] {
			seen[p] = true
			roots = append(roots, p)
		}
	}
	for _, d := range dirs {
		if abs, err := filepath.Abs(d); err == nil {
			add(abs)
		}
		if real, err := filepath.EvalSymlinks(d); err == nil {
			add(real)
		}
	}
	return roots
}

func processesUsing(inside func(string) bool) []int {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return nil
	}
	var pids []int
	for _, e := range entries {
		pid, err := strconv.Atoi(e.Name())
		if err != nil || pid <= 0 {
			continue
		}
		st := procStartTime(pid)
		if st == 0 || st <= selfStart {
			continue
		}
		if procMatchesDir(pid, inside) {
			pids = append(pids, pid)
		}
	}
	return pids
}

func procMatchesDir(pid int, inside func(string) bool) bool {
	if cwd, err := os.Readlink("/proc/" + strconv.Itoa(pid) + "/cwd"); err == nil && inside(cwd) {
		return true
	}
	data, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/environ")
	if err != nil {
		return false
	}
	for _, kv := range strings.Split(string(data), "\x00") {
		if _, val, ok := strings.Cut(kv, "="); ok && inside(val) {
			return true
		}
	}
	return false
}

func procStatFields(pid int) []string {
	data, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if err != nil {
		return nil
	}
	s := string(data)
	idx := strings.LastIndex(s, ") ")
	if idx < 0 {
		return nil
	}
	return strings.Split(s[idx+2:], " ")
}

func procStartTime(pid int) int64 {
	fields := procStatFields(pid)
	if len(fields) <= 19 || fields[0] == "Z" {
		return 0
	}
	v, _ := strconv.ParseInt(fields[19], 10, 64)
	return v
}

func alive(pid int) bool {
	fields := procStatFields(pid)
	return len(fields) > 0 && fields[0] != "Z"
}

func parentOf(t *testing.T, pid int) int {
	t.Helper()
	fields := procStatFields(pid)
	if len(fields) < 2 {
		t.Fatalf("读不到进程 %d 的父进程号", pid)
	}
	p, err := strconv.Atoi(fields[1])
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func envOf(pid int, name string) (string, bool) {
	data, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/environ")
	if err != nil {
		return "", false
	}
	prefix := name + "="
	for _, kv := range strings.Split(string(data), "\x00") {
		if strings.HasPrefix(kv, prefix) {
			return kv[len(prefix):], true
		}
	}
	return "", false
}

func cmdLineOf(t *testing.T, pid int) string {
	t.Helper()
	data, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/cmdline")
	if err != nil {
		t.Fatal(err)
	}
	return strings.ReplaceAll(string(data), "\x00", " ")
}

func named(name string) map[string]string {
	if name == "" {
		return nil
	}
	return map[string]string{"ZETA_NAME": name}
}

func mergeEnv(maps ...map[string]string) map[string]string {
	out := make(map[string]string)
	for _, m := range maps {
		for k, v := range m {
			out[k] = v
		}
	}
	return out
}

// buildCmd 构造与 HostTesting.builder 一致的命令（干净环境，stderr 丢弃）。
func buildCmd(home string, command []string, env map[string]string) *exec.Cmd {
	cmd := exec.Command(command[0], command[1:]...)
	cmd.Dir = home
	cmd.Stderr = io.Discard
	vars := map[string]string{
		"HOME":           home,
		"PATH":           filepath.Join(home, "bin") + ":" + os.Getenv("PATH"),
		"LANG":           "C.UTF-8",
		"ZETA_IDLE_STEP": "1",
	}
	for k, v := range env {
		vars[k] = v
	}
	cmd.Env = make([]string, 0, len(vars))
	for k, v := range vars {
		cmd.Env = append(cmd.Env, k+"="+v)
	}
	return cmd
}

// runHost 以临时 HOME 跑一条命令（stdin 立即关闭、stderr 丢弃、60 秒超时），返回标准输出。
func runHost(t *testing.T, home string, command []string, env map[string]string) string {
	t.Helper()
	cmd := buildCmd(home, command, env)
	cmd.Stdin = nil
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	type readRes struct {
		data []byte
		err  error
	}
	outCh := make(chan readRes, 1)
	go func() {
		b, rerr := io.ReadAll(stdout)
		outCh <- readRes{b, rerr}
	}()
	// 先读到标准输出关闭，再 Wait：Wait 会关掉管道的读端，抢在读完之前调会把输出截断（os/exec 的 StdoutPipe 文档）。
	var out []byte
	select {
	case res := <-outCh:
		if res.err != nil {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
			t.Fatalf("读标准输出失败：%v：%v", command, res.err)
		}
		out = res.data
	case <-time.After(60 * time.Second):
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		t.Fatalf("命令超时或标准输出一直没关：%v", command)
	}
	waitCh := make(chan error, 1)
	go func() {
		waitCh <- cmd.Wait()
	}()
	select {
	case <-waitCh:
	case <-time.After(60 * time.Second):
		_ = cmd.Process.Kill()
		t.Fatalf("命令超时：%v", command)
	}
	return string(out)
}

func writeFile(t *testing.T, path, content string, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), mode); err != nil {
		t.Fatal(err)
	}
}

func writeClaudeStandIn(t *testing.T, home, prelude, loop string) {
	t.Helper()
	if loop == "" {
		loop = readUntilEnd
	}
	var buf bytes.Buffer
	buf.WriteString("#!/bin/bash\n")
	if prelude != "" {
		buf.WriteString(prelude)
		buf.WriteByte('\n')
	}
	buf.WriteString(loop)
	buf.WriteByte('\n')
	writeFile(t, filepath.Join(home, "bin", "claude"), buf.String(), 0o755)
}

func registersAs(session string) string {
	return `mkdir -p "$HOME/.claude/sessions"; ` +
		`printf '{"pid":%s,"sessionId":"` + session + `","kind":"sdk"}' $$ > "$HOME/.claude/sessions/$$.json"; ` +
		`echo '{"type":"system","subtype":"init","session_id":"` + session + `"}'`
}

func markedCmd(command []string, mark string) *exec.Cmd {
	cmd := exec.Command(command[0], command[1:]...)
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "ZETA_HOST=") {
			cmd.Env = append(cmd.Env, kv)
		}
	}
	if mark != "" {
		cmd.Env = append(cmd.Env, "ZETA_HOST="+mark)
	}
	return cmd
}

func waitUntil(timeout time.Duration, cond func() bool) bool {
	deadline := time.Now().Add(timeout)
	for !cond() {
		if time.Now().After(deadline) {
			return false
		}
		time.Sleep(20 * time.Millisecond)
	}
	return true
}

func registeredPid(t *testing.T, home string) int {
	t.Helper()
	dir := filepath.Join(home, ".claude", "sessions")
	if !waitUntil(60*time.Second, func() bool {
		entries, _ := os.ReadDir(dir)
		return len(entries) > 0
	}) {
		t.Fatal("替身没登记")
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 {
		t.Fatalf("替身登记数量不对：%v %v", entries, err)
	}
	pid, err := strconv.Atoi(strings.TrimSuffix(entries[0].Name(), ".json"))
	if err != nil {
		t.Fatal(err)
	}
	return pid
}

type wrapperKind string

const (
	wrapperFunction wrapperKind = "FUNCTION"
	wrapperScript   wrapperKind = "SCRIPT"
)

var allWrappers = []wrapperKind{wrapperFunction, wrapperScript}

func wrapClaude(t *testing.T, home string, w wrapperKind) map[string]string {
	t.Helper()
	switch w {
	case wrapperFunction:
		envPath := filepath.Join(home, "bash-env.sh")
		writeFile(t, envPath, "claude() { command claude \"$@\"; }\n", 0o644)
		return map[string]string{"BASH_ENV": envPath}
	case wrapperScript:
		wrapPath := filepath.Join(home, "wrap", "claude")
		writeFile(t, wrapPath, "#!/bin/bash\n\"$HOME/bin/claude\" \"$@\"\n", 0o755)
		return map[string]string{"PATH": filepath.Join(home, "wrap") + ":" + filepath.Join(home, "bin") + ":" + os.Getenv("PATH")}
	default:
		t.Fatalf("未知包装方式：%s", w)
		return nil
	}
}

type watchdogRounds struct {
	logPath string
}

func newWatchdogRounds(t *testing.T, home string) *watchdogRounds {
	t.Helper()
	logPath := filepath.Join(home, "rounds")
	script := "#!/bin/bash\n" +
		`[ "$1" = 1 ] && tr '\0' '\n' < /proc/$PPID/cmdline | grep -m1 -x '/.*/hosts/[^/]*' >> '` + logPath + "'\n" +
		"PATH=${PATH#*:} exec sleep \"$@\"\n"
	writeFile(t, filepath.Join(home, "bin", "sleep"), script, 0o755)
	return &watchdogRounds{logPath: logPath}
}

func (w *watchdogRounds) of(dir string) int {
	data, err := os.ReadFile(w.logPath)
	if err != nil {
		return 0
	}
	count := 0
	for _, line := range strings.Split(string(data), "\n") {
		if line == dir {
			count++
		}
	}
	return count
}

func readPidFile(t *testing.T, dir string) int {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, "pid"))
	if err != nil {
		t.Fatal(err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil {
		t.Fatal(err)
	}
	return pid
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}
