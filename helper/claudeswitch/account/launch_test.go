package account

import (
	"os"
	"path/filepath"
	"testing"
)

// putFile 在 dir 下写 rel 这个文件，目录不在时建上。
func putFile(t *testing.T, dir, rel, content string) {
	t.Helper()
	path := filepath.Join(dir, rel)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestLaunchSettingsFollowsTheSwitchRecord(t *testing.T) {
	dir := home(t)
	gw := filepath.Join(dir, TargetsDir, "gw.json")
	steps := []struct {
		name    string
		prepare func()
		want    string
	}{
		{"没有切换记录", func() {}, ""},
		{"记录是账号名", func() { switchedTo(t, dir, "work\n") }, ""},
		{"记录是中转名但设置文件不在", func() { switchedTo(t, dir, "gw\n") }, ""},
		{"设置文件是目录", func() { _ = os.MkdirAll(gw, 0o755) }, ""},
		{"设置文件在", func() { _ = os.Remove(gw); putFile(t, dir, TargetsDir+"/gw.json", `{}`) }, gw},
		{"记录不合写法", func() { switchedTo(t, dir, "../gw") }, ""},
	}
	for _, s := range steps {
		s.prepare()
		if got := (Launch{}).Settings(dir); got != s.want {
			t.Errorf("%s：%q，应为 %q", s.name, got, s.want)
		}
	}
}

func TestLaunchSettingsYieldsToOwnBaseURL(t *testing.T) {
	dir := home(t)
	switchedTo(t, dir, "gw\n")
	putFile(t, dir, TargetsDir+"/gw.json", `{}`)
	gw := filepath.Join(dir, TargetsDir, "gw.json")

	for _, c := range []struct {
		settings string
		want     string
	}{
		{`{"model":"opus"}`, gw},
		{`{"env":{"ANTHROPIC_BASE_URL":"https://own.example.com"}}`, ""},
		{`{"env":{"ANTHROPIC_BASE_URL":" \t\n"}}`, gw},
		{`{"env":{"ANTHROPIC_BASE_URL":""}}`, gw},
		{`{"env":{"ANTHROPIC_BASE_URL":1}}`, gw},
		{`{"env":{"ANTHROPIC_BASE_URL":null}}`, gw},
		{`{"env":"https://own.example.com"}`, gw},
		{`["https://own.example.com"]`, gw},
		{`"https://own.example.com"`, gw},
		{`null`, gw},
		{`{"env":{"ANTHROPIC_BASE_URL":"https://own.example.com"}} {}`, gw},
		{`不是 JSON`, gw},
	} {
		putFile(t, dir, ".claude/settings.json", c.settings)
		if got := (Launch{}).Settings(dir); got != c.want {
			t.Errorf("settings.json %s：%q，应为 %q", c.settings, got, c.want)
		}
	}

	_ = os.Remove(filepath.Join(dir, ".claude/settings.json"))
	// 环境里的地址非空就算配了，全是空白也算（同 shell 的 [ -n ]）
	for baseURL, want := range map[string]string{"": gw, "https://own.example.com": "", " ": ""} {
		if got := (Launch{BaseURL: baseURL}).Settings(dir); got != want {
			t.Errorf("ANTHROPIC_BASE_URL=%q：%q，应为 %q", baseURL, got, want)
		}
	}
}

func TestLaunchSettingsReadsTheConfigDirSettings(t *testing.T) {
	dir := home(t)
	switchedTo(t, dir, "gw\n")
	putFile(t, dir, TargetsDir+"/gw.json", `{}`)
	gw := filepath.Join(dir, TargetsDir, "gw.json")
	own := `{"env":{"ANTHROPIC_BASE_URL":"https://own.example.com"}}`
	putFile(t, dir, ".claude-batch/settings.json", own)

	// 另设配置目录时看它下面的 settings.json，~/.claude 里的不算
	for _, configDir := range []string{filepath.Join(dir, ".claude-batch"), "~/.claude-batch"} {
		if got := (Launch{ConfigDir: configDir}).Settings(dir); got != "" {
			t.Errorf("CLAUDE_CONFIG_DIR=%q 配了地址：%q", configDir, got)
		}
	}
	if got := (Launch{}).Settings(dir); got != gw {
		t.Errorf("默认配置目录没配地址：%q", got)
	}
	putFile(t, dir, ".claude/settings.json", own)
	putFile(t, dir, ".claude-batch/settings.json", `{}`)
	if got := (Launch{ConfigDir: "~/.claude-batch"}).Settings(dir); got != gw {
		t.Errorf("另设的配置目录没配地址、~/.claude 配了：%q", got)
	}
}

func TestEnvironReadsTheProcessEnvironment(t *testing.T) {
	t.Setenv("CLAUDE_CONFIG_DIR", "~/.claude-batch")
	t.Setenv("ANTHROPIC_BASE_URL", "https://own.example.com")
	if got := Environ(); got != (Launch{ConfigDir: "~/.claude-batch", BaseURL: "https://own.example.com"}) {
		t.Errorf("Environ = %+v", got)
	}
}
