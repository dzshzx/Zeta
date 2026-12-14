// Package tester 建 Windows 端界面测试用的 ui.Tester，并让它在 Linux 上的文字排版与机器无关。
//
// mygo 在 Linux 上经 Pango 与 fontconfig 排字，选哪个字体取决于用户字体配置、用户字体目录和语言环境：
// 维护者本机选到用户目录里的 MiSans，每晚 CI 以 gh-ci 用户、空 HOME 运行选到 DejaVu Sans 加文泉驿，行高不同，
// 按文字框比像素的几何断言因此只在 CI 上失败过（TestComposerDockTrayFullLoadGeometry）。
// 这里建第一个 Tester 前把本进程的 fontconfig 配置换成本包的 fonts.conf：只用系统装的 Noto Sans CJK，
// sans-serif、system-ui 与 monospace 都映射到它。测试一律经 New、NewWith 建 Tester（scripts/source-rules.sh 禁止直接调 mygo 的）。
package tester

import (
	"bytes"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"testing"

	"github.com/dzshzx/Zeta/helper/atomicfile"
	"github.com/dzshzx/Zeta/windows/internal/ui/viewstate"
	"github.com/egoist/mygo/ui"
)

// New 同 ui.NewTester，先固定字体。
func New(t testing.TB, view func(), width, height int) *ui.Tester {
	return NewWith(t, view, width, height, ui.TesterOptions{})
}

// NewWith 同 ui.NewTesterWith，先固定字体。
func NewWith(t testing.TB, view func(), width, height int, o ui.TesterOptions) *ui.Tester {
	pinFonts()
	var tt *ui.Tester
	var ctx *ui.Context
	tt = ui.NewTesterWith(func() {
		ctx = ui.Current()
		if tt != nil {
			windows.Store(tt, ctx)
		}
		ui.OnCleanup(func() { windows.Delete(tt) })
		viewstate.Mount(view)
	}, float32(width), float32(height), o)
	windows.Store(tt, ctx)
	t.Cleanup(tt.Close)
	return tt
}

var windows sync.Map // *ui.Tester → *ui.Context；后台结果可能与窗口关闭同时到达。

// Post 将后台结果排进测试窗口的下一帧，和真窗口的 Update 一样。
func Post(tt *ui.Tester, fn func()) bool {
	ctx, open := windows.Load(tt)
	if open {
		ctx.(*ui.Context).Post(viewstate.Action(fn))
	}
	return open
}

// Update 按真窗口接收后台结果的顺序执行回调、通知模型，再画一帧。
func Update(tt *ui.Tester, fn func()) {
	if Post(tt, fn) {
		tt.Frame()
	}
}

// Refresh 让测试直接修改的模型值在下一帧生效。
func Refresh(tt *ui.Tester) {
	Update(tt, func() {})
}

// notoDir 是 fonts-noto-cjk 装字体的目录，写进 fonts.conf 的 <dir>。
const notoDir = "/usr/share/fonts/opentype/noto"

//go:embed fonts.conf
var confTemplate []byte

// pinFonts 在本进程第一次建 Tester 前设好 FONTCONFIG_FILE：fontconfig 在第一次排字时才读配置。
// 缺字体时 panic 并给出安装命令，不退回系统默认字体。只有 Linux 用 fontconfig，别的系统上什么也不做。
var pinFonts = sync.OnceFunc(func() {
	if runtime.GOOS != "linux" {
		return
	}
	for _, f := range []string{"NotoSansCJK-Regular.ttc", "NotoSansCJK-Bold.ttc"} {
		p := filepath.Join(notoDir, f)
		if _, err := os.Stat(p); err != nil {
			panic(fmt.Sprintf("tester: 缺字体 %s，先装：sudo apt install fonts-noto-cjk", p))
		}
	}
	if err := useConf(renderConf()); err != nil {
		panic(fmt.Sprintf("tester: 交不出 fontconfig 配置：%v", err))
	}
})

// renderConf 把 notoDir 填进 fonts.conf 的 <dir>。
func renderConf() []byte {
	return bytes.ReplaceAll(confTemplate, []byte("@NOTO_DIR@"), []byte(notoDir))
}

// useConf 把 conf 写进本用户的缓存目录并设为 FONTCONFIG_FILE。放在各用户自己的目录里：本机与每晚 CI 的 gh-ci
// 在同一台机器上，共用 /tmp 时可能读到对方建的、权限或内容不对的文件。按内容取名，内容相同的已有文件直接用，
// 否则原子写入，并行的测试进程不会读到半截。
func useConf(conf []byte) error {
	dir, err := os.UserCacheDir()
	if err != nil {
		return err
	}
	sum := sha256.Sum256(conf)
	path := filepath.Join(dir, "zeta", "uitest-fonts-"+hex.EncodeToString(sum[:6])+".conf")
	if have, err := os.ReadFile(path); err != nil || !bytes.Equal(have, conf) {
		if err := atomicfile.Write(path, conf, 0o644); err != nil {
			return err
		}
	}
	return os.Setenv("FONTCONFIG_FILE", path)
}
