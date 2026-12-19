package agybridge

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/dzshzx/Zeta/helper/bridgekit"
	"github.com/dzshzx/Zeta/helper/harnessdef"
)

func TestCliDirNameIsolationPreventsGlobalAlwaysProceed(t *testing.T) {
	home := t.TempDir()
	agyDir := filepath.Join(home, ".gemini", "antigravity-cli")
	if err := os.MkdirAll(filepath.Join(agyDir, "zeta-ro"), 0o700); err != nil {
		t.Fatal(err)
	}
	// 默认 settings.json 设为 always-proceed；隔离目录 zeta-ro 设为 ask
	if err := os.WriteFile(filepath.Join(agyDir, "settings.json"), []byte(`{"toolPermission":"always-proceed"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(agyDir, "zeta-ro", "settings.json"), []byte(`{"toolPermission":"ask"}`), 0o600); err != nil {
		t.Fatal(err)
	}

	opts := bridgekit.Options{Home: home, Cwd: home, Sandbox: true, CliDirName: "zeta-ro"}
	args := buildACPArgs(opts)
	if !slices.Contains(args, "--cli_dir_name") || !slices.Contains(args, "zeta-ro") || !slices.Contains(args, "--sandbox") {
		t.Fatalf("buildACPArgs 应携带 --cli_dir_name zeta-ro 与 --sandbox，got=%v", args)
	}

	b := &bridge{opts: RunOptions{Options: opts}, agyDir: agyDir}
	got := b.readAgySettings()
	if got.toolPermission == harnessdef.AgyToolAlwaysProceed {
		t.Fatalf("使用 --cli_dir_name 隔离目录时不得继承全局 always-proceed，got=%+v", got)
	}
	if got.toolPermission != "ask" {
		t.Fatalf("应读取 zeta-ro/settings.json 的 toolPermission=ask，got=%+v", got)
	}
}
