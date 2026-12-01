package accounts

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/helper/locales"
)

// fakeUsageClaude 在 home 的 ~/.local/bin 放一个假的 claude：把收到的参数和 ZETA_HOST 记进 ~/probe.args，
// 对 initialize 答一行，对 get_usage 照 answer 那段 shell 做。
func fakeUsageClaude(t *testing.T, home, answer string) {
	t.Helper()
	t.Setenv("PATH", "/usr/bin:/bin")
	bin := filepath.Join(home, ".local/bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	script := `#!/bin/bash
echo "$* ZETA_HOST=$ZETA_HOST" > "$HOME/probe.args"
while read -r line; do
  case $line in
  *'"subtype":"initialize"'*) echo '{"type":"control_response","response":{"subtype":"success","request_id":"init","response":{"models":[]}}}' ;;
  *'"subtype":"get_usage"'*) ` + answer + ` ;;
  esac
done
echo 自己退出 > "$HOME/probe.exited"
`
	if err := os.WriteFile(filepath.Join(bin, "claude"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
}

// 单起的 Claude Code 答了额度：交回 get_usage 应答的 response 原文；参数是只问不存的那一组，进程带着本包的记号。
func TestQueryUsageAsksAOneShotClaude(t *testing.T) {
	home := t.TempDir()
	fakeUsageClaude(t, home, `echo '{"type":"control_response","response":{"subtype":"success","request_id":"usage","response":`+
		`{"subscription_type":"max","rate_limits_available":true,"rate_limits":null}}}'`)
	raw, err := QueryUsage(context.Background(), home, "zeta-dev")
	if err != nil || string(raw) != `{"subscription_type":"max","rate_limits_available":true,"rate_limits":null}` {
		t.Fatalf("%s %v", raw, err)
	}
	args, _ := os.ReadFile(filepath.Join(home, "probe.args"))
	want := "-p --input-format stream-json --output-format stream-json --verbose --no-session-persistence --strict-mcp-config ZETA_HOST=zeta-dev/quota"
	if strings.TrimSpace(string(args)) != want {
		t.Fatalf("起进程的参数与记号：%s", args)
	}
	if _, err := os.Stat(filepath.Join(home, "probe.exited")); err != nil {
		t.Fatalf("拿到应答后该等它自己退出，不是直接结束它：%v", err)
	}
	if m := hostMark.FindStringSubmatch("ZETA_HOST=zeta-dev/quota"); m == nil || m[1] != "zeta-dev" {
		t.Fatalf("记号认不出是哪个包：%v", m)
	}
}

// 答的是出错、没答就退出：都是出错应答，带着 Claude Code 的原话（没有时是它错误输出的最后一行）。
func TestQueryUsageFailures(t *testing.T) {
	for name, tc := range map[string]struct{ answer, detail string }{
		"答出错":  {`echo '{"type":"control_response","response":{"subtype":"error","request_id":"usage","error":"boom"}}'`, "boom"},
		"没答就退": {`echo "Not logged in" >&2; exit 1`, "Not logged in"},
	} {
		t.Run(name, func(t *testing.T) {
			home := t.TempDir()
			fakeUsageClaude(t, home, tc.answer)
			_, err := QueryUsage(context.Background(), home, "zeta")
			var said *locales.Error
			if !errors.As(err, &said) || said.Msg.Key != "errNoQuotaAnswer" || said.Msg.Args["detail"] != tc.detail {
				t.Fatalf("%v", err)
			}
		})
	}
}
