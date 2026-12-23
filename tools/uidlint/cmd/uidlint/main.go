// uidlint 命令行工具：输出 Android UI 设计 Token 语义槽的当前分包统计或明细，便于收口还债时刷新预算表。
package main

import (
	"flag"
	"fmt"
	"os"

	"github.com/dzshzx/Zeta/tools/uidlint"
)

func main() {
	root := flag.String("root", ".", "仓库根目录")
	verbose := flag.Bool("verbose", false, "逐条打印命中位置")
	check := flag.Bool("check", false, "对照 scripts/uidlint-budget.txt 校验预算")
	flag.Parse()

	if *check {
		vs, err := uidlint.CheckRepo(*root)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		if len(vs) > 0 {
			for _, v := range vs {
				fmt.Fprintln(os.Stderr, v.String())
			}
			os.Exit(1)
		}
		fmt.Println("uidlint: ok")
		return
	}

	rep, err := uidlint.ScanRepo(*root)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Print(uidlint.FormatBudget(rep.ByPackage))
	if *verbose {
		fmt.Println()
		for _, h := range rep.Hits {
			fmt.Println(h.String())
		}
	}
}
