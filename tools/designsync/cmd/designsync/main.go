// designsync 实现 Zeta 双端设计规范的代码真源提取、托管块校验/生成与多项目 Stitch Canvas 同步前守卫。
package main

import (
	"context"
	"flag"
	"fmt"
	"os"

	"github.com/dzshzx/Zeta/tools/designsync"
)

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	cmd := os.Args[1]
	args := os.Args[2:]
	switch cmd {
	case "check":
		fs := flag.NewFlagSet("check", flag.ExitOnError)
		root := fs.String("root", ".", "仓库根目录")
		_ = fs.Parse(args)
		drifts, err := designsync.CheckRepo(*root)
		if err != nil {
			fmt.Fprintln(os.Stderr, "designsync check:", err)
			os.Exit(1)
		}
		if len(drifts) > 0 {
			for _, d := range drifts {
				fmt.Fprintln(os.Stderr, d.String())
			}
			os.Exit(1)
		}
		fmt.Println("designsync: ok")
	case "generate":
		fs := flag.NewFlagSet("generate", flag.ExitOnError)
		root := fs.String("root", ".", "仓库根目录")
		_ = fs.Parse(args)
		if err := designsync.GenerateRepo(*root); err != nil {
			fmt.Fprintln(os.Stderr, "designsync generate:", err)
			os.Exit(1)
		}
		fmt.Println("designsync generate: ok")
	case "sync":
		fs := flag.NewFlagSet("sync", flag.ExitOnError)
		root := fs.String("root", ".", "仓库根目录")
		platform := fs.String("platform", "", "目标平台：android 或 windows")
		projects := fs.String("projects", "", "逗号分隔的 Stitch Project ID（省略时依次查环境变量、git config、AGENTS.local.md）")
		dryRun := fs.Bool("dry-run", false, "仅输出校验结果与同步计划，不修改远端或本地状态缓存")
		overwriteRemote := fs.Bool("overwrite-remote", false, "显式覆盖出现反向漂移的远端项目")
		skipLint := fs.Bool("skip-designmd-lint", false, "跳过 Gate 3（npx --yes @google/design.md lint）")
		_ = fs.Parse(args)
		if *platform == "" {
			fmt.Fprintln(os.Stderr, "designsync sync: 必须指定 --platform android|windows")
			os.Exit(2)
		}
		err := designsync.Sync(context.Background(), designsync.SyncOptions{
			Root:             *root,
			Platform:         *platform,
			Projects:         *projects,
			DryRun:           *dryRun,
			OverwriteRemote:  *overwriteRemote,
			SkipDesignMDLint: *skipLint,
		})
		if err != nil {
			fmt.Fprintln(os.Stderr, "designsync sync:", err)
			os.Exit(1)
		}
	default:
		usage()
		os.Exit(2)
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, "用法: designsync <check|generate|sync> [flags]")
}
