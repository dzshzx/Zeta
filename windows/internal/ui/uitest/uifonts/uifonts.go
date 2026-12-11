// Package uifonts 让 Windows 端界面测试在 Linux 上的文字排版与机器无关。
//
// mygo 在 Linux 上经 Pango 与 fontconfig 排字，选哪个字体取决于用户字体配置、用户字体目录和语言环境：
// 维护者本机选到用户目录里的 MiSans（行高 18），每晚 CI 以 gh-ci 用户、空 HOME 运行，选到 DejaVu Sans 加文泉驿（行高 17），
// 按文字框比像素的几何断言因此在 CI 上误报过（TestComposerDockTrayFullLoadGeometry）。
package uifonts

// Pin 把本测试进程的 fontconfig 配置换成本包的 fonts.conf：只用系统装的 Noto Sans CJK，
// sans-serif、system-ui 与 monospace 都映射到它。fontconfig 在第一个 ui.Tester 排字时才读配置，
// 所以每个建 ui.Tester 的测试包都在 TestMain 开头调用它（scripts/source-rules.sh 查漏）。
// 缺字体时直接 panic 并给出安装命令，不退回系统默认字体。只有 Linux 用 fontconfig，别的系统上什么也不做。
func Pin() { pin() }
