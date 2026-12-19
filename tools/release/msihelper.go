package main

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// check-helpers 核对桌面版 MSI 与 APK 带的 zeta-helper 是同一份构建产物。两端共用 tools/build-helper.sh 各自编
// （app/build.gradle.kts 的 zetaHelper、hub/scripts/assets.sh），工具链或构建环境走偏时字节仍可能不同：
// 主机会在两端之间来回换 zeta-helper，桌面版也下不了 Release 里的那一份（取自 APK，客户端按自己带的哈希核对）。
func runCheckHelpers(args []string) error {
	flags := flag.NewFlagSet("check-helpers", flag.ContinueOnError)
	apk := flags.String("apk", "", "手机版的包（签没签名都行）")
	msi := flags.String("msi", "", "桌面版的 Windows 安装包")
	if err := parse(flags, args, "apk", "msi"); err != nil {
		return err
	}
	program, err := msiProgram(*msi)
	if err != nil {
		return err
	}
	if err := checkEmbeddedHelpers(program, *apk); err != nil {
		return err
	}
	fmt.Printf("%s 与 %s 带的 zeta-helper 逐字节相同\n", filepath.Base(*msi), filepath.Base(*apk))
	return nil
}

// msiProgram 取出 MSI 里唯一的 exe，用 msitools 的 msiextract 解包。
func msiProgram(msi string) ([]byte, error) {
	dir, err := os.MkdirTemp("", "zeta-msi")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	if _, err := command("msiextract", "-C", dir, msi); err != nil {
		return nil, fmt.Errorf("%s 解不开（要 msitools 的 msiextract）：%w", filepath.Base(msi), err)
	}
	var programs []string
	err = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() && strings.EqualFold(filepath.Ext(path), ".exe") {
			programs = append(programs, path)
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	if len(programs) != 1 {
		return nil, fmt.Errorf("%s 里应该正好有一个 exe，实际 %d 个", filepath.Base(msi), len(programs))
	}
	return os.ReadFile(programs[0])
}

// checkEmbeddedHelpers 核对 program 里原样嵌着 apk 带的每一份 zeta-helper（go:embed 不压缩，整份连续存放）。
func checkEmbeddedHelpers(program []byte, apk string) error {
	var errs []error
	for _, arch := range helperArches {
		want, err := apkHelper(apk, arch)
		switch {
		case err != nil:
			errs = append(errs, err)
		case len(want) == 0:
			errs = append(errs, fmt.Errorf("%s 里的 zeta-helper（linux-%s）是空的", filepath.Base(apk), arch))
		case !bytes.Contains(program, want):
			errs = append(errs, fmt.Errorf("桌面版带的 zeta-helper（linux-%s）和 %s 里的不是同一份", arch, filepath.Base(apk)))
		}
	}
	return errors.Join(errs...)
}
