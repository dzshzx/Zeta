package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// gradleRepo 搭一个假的仓跑真的 tools/gradle：JDK、systemd 分组和 gradlew 都是假的。假 gradlew 起来时写
// started-<名字>，等 release-<名字> 出现才退出，所以测试能控制每个构建占着名额多久。
func gradleRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for _, sub := range []string{"tools", "scripts", "run"} {
		if err := os.Mkdir(filepath.Join(dir, sub), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, file := range []string{"tools/gradle", "scripts/load-gate.sh"} {
		script, err := os.ReadFile(filepath.Join("..", "..", file))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, file), script, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	writeExec(t, filepath.Join(dir, "tools/java-home"), "echo /nonexistent")
	if err := os.WriteFile(filepath.Join(dir, "tools/own-scope.sh"), []byte("own_scope() { OWN_SCOPE=(); }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	writeExec(t, filepath.Join(dir, "gradlew"),
		`touch "$ZETA_TEST_DIR/started-$1"; while [ ! -e "$ZETA_TEST_DIR/release-$1" ]; do sleep 0.05; done`)
	return dir
}

func TestGradleLoadGateLease(t *testing.T) {
	dir := gradleRepo(t)
	writeExec(t, filepath.Join(dir, "agent-hooks"), `[ "$1 $2 $3 $4" = "load-gate --kind gradle --" ] || exit 11
[ "$_ZETA_GRADLE_GATED" = 1 ] || exit 12
echo queued
shift 4
exec "$@"`)
	writeExec(t, filepath.Join(dir, "gradlew"), `printf 'built %s\n' "$1"`)
	lease := filepath.Join(dir, "lease")
	for _, tc := range []struct{ name, script, want string }{
		{"stale", "touch \"$AGENT_LOAD_GATE_LEASE\"", "queued\nbuilt two words\n"},
		{"live", "exec 8>\"$AGENT_LOAD_GATE_LEASE\"; flock 8", "built two words\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env := []string{"PATH=" + dir + ":" + os.Getenv("PATH"), "HOME=" + dir, "XDG_RUNTIME_DIR=" + dir, "AGENT_LOAD_GATE_LEASE=" + lease}
			rc, got := run(t, env, "bash", "-ec", tc.script+"; exec \"$1\" 'two words'", "test", filepath.Join(dir, "tools/gradle"))
			if rc != 0 || got != tc.want {
				t.Fatalf("退出码 %d，输出 %q，期望 %q", rc, got, tc.want)
			}
		})
	}
}

func startGradle(t *testing.T, dir, name, slots string, extraEnv ...string) *exec.Cmd {
	t.Helper()
	stderr, err := os.Create(filepath.Join(dir, "err-"+name))
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(filepath.Join(dir, "tools/gradle"), name)
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "ZETA_GRADLE_SLOTS=") &&
			!strings.HasPrefix(kv, "ZETA_GRADLE_PRIORITY=") &&
			!strings.HasPrefix(kv, "XDG_RUNTIME_DIR=") &&
			!strings.HasPrefix(kv, "ZETA_TEST_DIR=") {
			cmd.Env = append(cmd.Env, kv)
		}
	}
	cmd.Env = append(cmd.Env, "XDG_RUNTIME_DIR="+filepath.Join(dir, "run"), "ZETA_TEST_DIR="+dir, "AGENT_LOAD_GATE=0")
	if slots != "" {
		cmd.Env = append(cmd.Env, "ZETA_GRADLE_SLOTS="+slots)
	}
	cmd.Env = append(cmd.Env, extraEnv...)
	cmd.Stderr = stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		_ = stderr.Close()
	})
	return cmd
}

func awaitGradle(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("30 秒内没等到：%s", what)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func queued(dir, name string) func() bool {
	return func() bool {
		b, _ := os.ReadFile(filepath.Join(dir, "err-"+name))
		return strings.Contains(string(b), "排队等待")
	}
}

func TestGradleQueueFirstComeFirstServed(t *testing.T) {
	for _, freed := range []string{"a", "b"} {
		t.Run("先空出 "+freed, func(t *testing.T) {
			dir := gradleRepo(t)
			at := func(f string) string { return filepath.Join(dir, f) }
			release := func(name string) {
				if err := os.WriteFile(at("release-"+name), nil, 0o644); err != nil {
					t.Fatal(err)
				}
			}
			started := func(name string) func() bool { return func() bool { return exists(at("started-" + name)) } }

			startGradle(t, dir, "a", "2")
			startGradle(t, dir, "b", "2")
			awaitGradle(t, "a、b 拿到名额", func() bool { return started("a")() && started("b")() })
			startGradle(t, dir, "c", "2")
			awaitGradle(t, "c 排上队", queued(dir, "c"))
			startGradle(t, dir, "d", "2")
			awaitGradle(t, "d 排上队", queued(dir, "d"))

			release(freed)
			awaitGradle(t, "空出的名额有人拿", func() bool { return started("c")() || started("d")() })
			if !started("c")() || started("d")() {
				t.Fatalf("空出的名额该给先排上的 c：c 起来了 %v，d 起来了 %v", started("c")(), started("d")())
			}
			release("c")
			awaitGradle(t, "d 拿到下一个名额", started("d"))
			for _, name := range []string{"a", "b", "d"} {
				release(name)
			}
		})
	}
}

func TestGradleQueueDefaultsToSingleSlot(t *testing.T) {
	dir := gradleRepo(t)
	at := func(f string) string { return filepath.Join(dir, f) }
	release := func(name string) {
		if err := os.WriteFile(at("release-"+name), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	started := func(name string) func() bool { return func() bool { return exists(at("started-" + name)) } }

	startGradle(t, dir, "a", "")
	awaitGradle(t, "a 拿到唯一名额", started("a"))
	startGradle(t, dir, "b", "")
	awaitGradle(t, "b 排上队", queued(dir, "b"))
	if started("b")() {
		t.Fatal("a 未结束前 b 不应启动")
	}

	release("a")
	awaitGradle(t, "a 释放后 b 启动", started("b"))
	release("b")
}

func TestGradleQueuePriorityPreemptsNormalWaiters(t *testing.T) {
	dir := gradleRepo(t)
	at := func(f string) string { return filepath.Join(dir, f) }
	release := func(name string) {
		if err := os.WriteFile(at("release-"+name), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	started := func(name string) func() bool { return func() bool { return exists(at("started-" + name)) } }

	startGradle(t, dir, "a", "1")
	awaitGradle(t, "a 拿到唯一名额", started("a"))

	startGradle(t, dir, "b", "1")
	awaitGradle(t, "普通构建 b 排上队", queued(dir, "b"))
	startGradle(t, dir, "c", "1")
	awaitGradle(t, "普通构建 c 排上队", queued(dir, "c"))

	startGradle(t, dir, "p1", "1", "ZETA_GRADLE_PRIORITY=1")
	awaitGradle(t, "高优构建 p1 排上队", queued(dir, "p1"))
	startGradle(t, dir, "p2", "1", "ZETA_GRADLE_PRIORITY=1")
	awaitGradle(t, "高优构建 p2 排上队", queued(dir, "p2"))

	release("a")
	awaitGradle(t, "a 释放后有后续构建拿到名额", func() bool {
		return started("p1")() || started("p2")() || started("b")() || started("c")()
	})
	if !started("p1")() || started("p2")() || started("b")() || started("c")() {
		t.Fatalf("应由先排上的高优 p1 抢占名额：p1=%v p2=%v b=%v c=%v", started("p1")(), started("p2")(), started("b")(), started("c")())
	}

	release("p1")
	awaitGradle(t, "p1 释放后有后续构建拿到名额", func() bool {
		return started("p2")() || started("b")() || started("c")()
	})
	if !started("p2")() || started("b")() || started("c")() {
		t.Fatalf("应由第二个高优 p2 接棒：p2=%v b=%v c=%v", started("p2")(), started("b")(), started("c")())
	}

	release("p2")
	awaitGradle(t, "p2 释放后普通队列恢复先来先得", func() bool {
		return started("b")() || started("c")()
	})
	if !started("b")() || started("c")() {
		t.Fatalf("高优清空后应由先到的普通构建 b 接棒：b=%v c=%v", started("b")(), started("c")())
	}

	release("b")
	awaitGradle(t, "b 释放后 c 启动", started("c"))
	release("c")
}

func TestGradleQueueKilledPriorityDoesNotStallNormal(t *testing.T) {
	dir := gradleRepo(t)
	at := func(f string) string { return filepath.Join(dir, f) }
	release := func(name string) {
		if err := os.WriteFile(at("release-"+name), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	started := func(name string) func() bool { return func() bool { return exists(at("started-" + name)) } }

	startGradle(t, dir, "a", "1")
	awaitGradle(t, "a 拿到唯一名额", started("a"))
	startGradle(t, dir, "b", "1")
	awaitGradle(t, "b 排上队", queued(dir, "b"))
	p := startGradle(t, dir, "p", "1", "ZETA_GRADLE_PRIORITY=1")
	awaitGradle(t, "高优 p 排上队", queued(dir, "p"))

	if err := p.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	_ = p.Wait()

	release("a")
	awaitGradle(t, "高优进程异常退出后普通构建 b 照常接棒", started("b"))
	release("b")
}
