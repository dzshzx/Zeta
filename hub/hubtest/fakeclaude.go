package hubtest

import (
	"os"
	"os/exec"
	"path/filepath"
)

// InstallFakeClaude 把按剧本回话的假 Claude（tools/fake-claude，script 是它的脚本相对测试包目录的路径）装成家目录 home 下的
// ~/.local/bin/claude，按 scenario 一行一轮回话。登录 shell 的 PATH 补上了 ~/.local/bin，host-run 起的 claude 就是它；
// 剧本放在它旁边（它默认在自己的目录里找）。
func InstallFakeClaude(t interface {
	Helper()
	Fatal(...any)
}, script, home, scenario string) {
	t.Helper()
	for _, tool := range []string{"bash", "jq"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Fatal("假 Claude 要 "+tool+"：", err)
		}
	}
	fake, err := os.ReadFile(script)
	if err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(home, ".local/bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bin, "claude"), fake, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bin, "scenario.jsonl"), []byte(scenario), 0o644); err != nil {
		t.Fatal(err)
	}
}
