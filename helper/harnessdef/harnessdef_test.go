package harnessdef

import (
	"reflect"
	"strings"
	"testing"
)

func TestFor(t *testing.T) {
	for in, want := range map[string]Harness{"": Claude, "claude": Claude, "agy": Agy, " Agy ": Agy, "other": Claude} {
		if got := For(in); got != want {
			t.Errorf("For(%q) = %s，应为 %s", in, got.Name(), want.Name())
		}
	}
}

// 两种工具各自的参数写法：同一份 Launch，只取自己认的项，顺序固定。
func TestLaunchArgs(t *testing.T) {
	l := Launch{Cwd: "/w", Title: "标题", Session: "s1", Model: "m", Mode: "plan", Effort: "high", SystemPrompt: " extra ",
		Agent: "rev", ExtraDirs: []string{"/a"}, Sandbox: true, AllowAll: true, Phone: true, MCPConfig: "{}"}
	prompt := func(args []string) string {
		for i, a := range args {
			if a == "--append-system-prompt" {
				return args[i+1]
			}
		}
		return ""
	}

	got := Claude.LaunchArgs(l)
	want := []string{"-p", "--input-format", "stream-json", "--output-format", "stream-json", "--verbose",
		"--include-partial-messages", "--permission-prompt-tool", "stdio", "--resume", "s1",
		"--allow-dangerously-skip-permissions", "--model", "m", "--permission-mode", "plan", "--effort", "high",
		"--append-system-prompt", prompt(got), "--agent", "rev", "--add-dir", "/a", "--mcp-config", "{}"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Claude Code 的参数：\n%q\n应为\n%q", got, want)
	}
	if p := prompt(got); !strings.Contains(p, "Read tool") || !strings.HasSuffix(p, " extra") {
		t.Errorf("Claude Code 追加的提示：%q", p)
	}

	fork := l
	fork.Session, fork.ForkSource, fork.Phone = "", "src", false
	got = Claude.LaunchArgs(fork)
	if s := strings.Join(got, " "); !strings.Contains(s, "--resume src --fork-session --name 标题") || strings.Contains(s, "--mcp-config") {
		t.Errorf("分支的参数：%q", got)
	}

	got = Agy.LaunchArgs(l)
	want = []string{"--cwd", "/w", "--resume", "s1", "--model", "m", "--permission-mode", "plan", "--effort", "high",
		"--append-system-prompt", prompt(got), "--title", "标题", "--agent", "rev", "--add-dir", "/a",
		"--sandbox", "--allow-all", "--phone-mcp"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Antigravity 的参数：\n%q\n应为\n%q", got, want)
	}
	if p := prompt(got); !strings.Contains(p, "read_file") {
		t.Errorf("Antigravity 追加的提示：%q", p)
	}
}
