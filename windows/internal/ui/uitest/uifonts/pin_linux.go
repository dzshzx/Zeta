package uifonts

import (
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"

	"github.com/dzshzx/Zeta/helper/atomicfile"
)

// notoDir 是 fonts-noto-cjk 装字体的目录，与 fonts.conf 的 <dir> 一致。
const notoDir = "/usr/share/fonts/opentype/noto"

//go:embed fonts.conf
var conf []byte

func pin() {
	for _, f := range []string{"NotoSansCJK-Regular.ttc", "NotoSansCJK-Bold.ttc"} {
		if _, err := os.Stat(filepath.Join(notoDir, f)); err != nil {
			panic(fmt.Sprintf("uifonts: 缺字体 %s，先装：sudo apt install fonts-noto-cjk", filepath.Join(notoDir, f)))
		}
	}
	if err := useConf(); err != nil {
		panic(fmt.Sprintf("uifonts: 交不出 fontconfig 配置：%v", err))
	}
}

// useConf 把 fonts.conf 写进临时目录并设为 FONTCONFIG_FILE。按内容取名：内容不变时各测试进程共用一份，
// 改了配置自然换新文件；原子写入，并行的测试进程不会读到半截。
func useConf() error {
	sum := sha256.Sum256(conf)
	path := filepath.Join(os.TempDir(), "zeta-uifonts-"+hex.EncodeToString(sum[:6])+".conf")
	if _, err := os.Stat(path); err != nil {
		if err := atomicfile.WriteAtomic(path, conf); err != nil {
			return err
		}
	}
	return os.Setenv("FONTCONFIG_FILE", path)
}
