package hosttest

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// 终端里接回 Zeta 托管着的会话（Claude Code 的 SessionStart hook 跑 zeta-helper session-start，source 是 resume）：
// claude 被包了一层（shell 函数、不 exec 的脚本）时，Zeta 这边闲着的 Claude Code 退出，pid 文件记的外面那层也跟着没了。
func TestSessionStartReleasesAWrappedClaudeWithItsWrapper(t *testing.T) {
	f := newHandoffFixture(t)
	for _, wrapper := range allWrappers {
		key := "k-" + string(wrapper)
		_ = os.RemoveAll(filepath.Join(f.home, ".claude", "sessions")) // 替身退出时不像 Claude Code 那样删自己的登记
		writeClaudeStandIn(t, f.home, registersAs(handoffSession)+`; echo '{"type":"result","subtype":"success"}'`, readUntilEnd)
		// 看门狗关掉（闲置轮数 0）：进程只能是 hook 让它退出的
		env := mergeEnv(named(f.name), wrapClaude(t, f.home, wrapper), map[string]string{"ZETA_IDLE_LIMIT": "0"})
		runHost(t, f.home, f.command("start", key, f.home, "t", "-p", "--resume", handoffSession), env)
		outer := readPidFile(t, f.hostDir(key))
		claude := registeredPid(t, f.home)
		if outer == claude {
			t.Fatalf("%s：pid 文件记的该是外面那层", wrapper)
		}

		hook := buildCmd(f.home, []string{helperBinaryPath(t), "session-start"}, named(f.name))
		hook.Stdin = strings.NewReader(`{"session_id":"` + handoffSession + `","source":"resume"}`)
		if out, err := hook.Output(); err != nil || len(out) != 0 {
			t.Fatalf("%s：session-start 输出 %q，%v", wrapper, out, err)
		}
		if !waitUntil(30*time.Second, func() bool { return !alive(claude) && !alive(outer) }) {
			t.Fatalf("%s：终端接回后 Claude Code 还在 %v，外面那层还在 %v", wrapper, alive(claude), alive(outer))
		}
		if !fileExists(filepath.Join(f.hostDir(key), "released")) {
			t.Fatalf("%s：托管目录里没有让出会话的记号", wrapper)
		}
	}
}
