// vd：后台虚拟屏。在不占用主屏的情况下运行、截图、点按 Zeta，做法取自 Eta 的 VirtualDisplayCommandMain。
// 入口是 tools/vd，它按需把本目录编到 build/vd 再执行；用法见 usage。
package main

import (
	"errors"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

const usageHead = `后台虚拟屏：在不占用主屏的情况下运行、截图、点按 Zeta。

设备：测试版默认在本机的模拟器上（经 adb，没开就由 tools/emu 开机），ZETA_DEVICE=phone 时在手机上；正式版只在手机上。
在工作站上经 ssh 连手机（手机 Debian 的别名取 ZETA_PHONE_SSH 或 git config zeta.phoneSsh）；在手机 Debian 里跑时就是这台手机。
模拟器上进 Debian 用的 Linux 用户取 ZETA_LINUX_USER 或 zeta.linuxUser，默认 zeta（Zeta 装环境时的默认用户名）。

用法：tools/vd [--release] <命令>
  默认操作测试版（com.dzshzx.zeta.dev）。设备上的测试写成脚本交给 tools/phone-run，脚本里的 vd 就是 tools/vd：
  phone-run 已经开好模拟器、拿着租约（ZETA_PHONE_TICKET），脚本里的 vd 不再重做这两步。
  ZETA_PHONE_OWNER 不是 main（子代理）时只能在 phone-run 里用，直接调会被拒绝。
  --release 操作手机上的正式版（com.dzshzx.zeta），只由主会话在上线后验证时用：命令前要写明 ZETA_PHONE_OWNER=main，没设或是别的名字都不做，phone-run 里也不做。
  测试版和正式版各有自己的虚拟屏。
  --main 对设备的主屏做：模拟器上随便用；手机的主屏是用户在用的，只截图（shot --main）不用开关，别的要经维护者同意占用主屏后
  设 ZETA_ALLOW_PHONE_MAIN=1（phone-run 认同一个开关，脚本里的 vd 跟着继承）。
`

// spec 是一条命令。用法、参数个数、参数核对、怎么执行都写在 commands 这一张表里：加命令只加一项。
type spec struct {
	name, params string                 // 命令名，用法里参数的写法
	help         string                 // 用法里的说明，可以多行
	min, max     int                    // 参数个数；max 为 -1 时不限
	local        bool                   // 只在本机做，不碰设备
	pipesStdin   bool                   // 认 --stdin：把本地的标准输入交给远端
	devOnly      bool                   // 只给测试版用：带了 --release 就拒绝
	onMain       bool                   // 认 --main：对设备的主屏（屏号 0）做，不是虚拟屏；手机上要开关（见 mainAllowed），mainAnywhere 的除外
	mainAnywhere bool                   // --main 只读主屏、不碰用户在用的界面，手机上不用开关
	check        func(c *command) error // 核对参数；只看个数的不写
	run          func(v *vd, c *command)
}

var commands = []spec{
	{name: "build", help: "编译 VdHold.java 为 dex", local: true,
		run: func(v *vd, _ *command) { v.buildDex() }},
	{name: "start", params: "[宽 高 dpi]", max: 3, check: checkStart,
		help: "建虚拟屏并在上面启动 Zeta（手机上默认取主屏尺寸，模拟器上默认和手机一样大）",
		run:  func(v *vd, c *command) { v.start(c.args) }},
	{name: "launch", params: "[--main]", onMain: true, help: "在虚拟屏（带 --main 时是主屏）上重新启动 Zeta（装了新包之后）",
		run: func(v *vd, c *command) { v.onScreen(c.main, v.launchCmd(`"$d"`)) }},
	{name: "shot", params: "[--main] 文件.png", min: 1, max: 1, onMain: true, mainAnywhere: true,
		help: "截图；带 --main 时截设备的主屏（手机上也行：只截图，不碰用户在用的界面）",
		run:  func(v *vd, c *command) { v.shot(c.args[0], c.main) }},
	{name: "tap", params: "X Y", min: 2, max: 2, check: checkIntegers, help: "点一下", run: inputArgs},
	{name: "swipe", params: "X1 Y1 X2 Y2 [毫秒]", min: 4, max: 5, check: checkIntegers, help: "滑动", run: inputArgs},
	{name: "text", params: "文字", min: 1, max: 1, help: "输入文字，只能是 ASCII",
		run: func(v *vd, c *command) { v.input("text " + shQuote(c.args[0])) }},
	{name: "key", params: "键码", min: 1, max: 1, check: checkKey, help: "按一个键，比如 KEYCODE_BACK",
		run: func(v *vd, c *command) { v.input("keyevent " + c.args[0]) }},
	{name: "nodes", params: "[--main] [正则]", max: 1, check: compileMatch, devOnly: true, onMain: true,
		help: `虚拟屏（带 --main 时是设备的主屏）上看得见、带文字或说明的控件，含 Zeta 自己的悬浮层（胶囊、结果卡片），最上层窗口的在前；
一行一个：中心 x、y、文字、说明，以制表符分隔。给了正则时只列文字或说明对得上的。
经测试版自己的无障碍服务读（core/diag/UiNodes），只给测试版用`,
		run: func(v *vd, c *command) { v.nodes(c.match, c.main) }},
	{name: "tap-text", params: "[--main] 正则", min: 1, max: 1, check: compileMatch, devOnly: true, onMain: true,
		help: "点虚拟屏（带 --main 时是主屏）上第一个文字或说明对得上的控件的中心；没有就以退出码 1 失败",
		run:  func(v *vd, c *command) { v.tapText(c.match, c.main) }},
	{name: "prefs", params: "键名…", min: 1, max: -1, check: checkPrefs,
		help: "读 Zeta 设置（shared_prefs/zeta.xml）里这几项，只按键名取，不整份输出",
		run:  func(v *vd, c *command) { v.prefs(c.args) }},
	{name: "prefs-set", params: "键[:int]=值…", min: 1, max: -1, check: checkPrefsSet, devOnly: true,
		help: `改测试版的设置（shared_prefs/zeta.xml，默认是字符串，:int 是整数）：force-stop 后原地改写；
每个键第一次改时记下原值，stop 时改回去（phoneDisplay 一律删掉）`,
		run: func(v *vd, c *command) { v.prefsSet(c.args) }},
	{name: "hub-prefs", params: "[键名]", max: 1, check: checkHubPrefs,
		help: "读中枢设置（files/hub/zeta.json）：不带键名输出整份 JSON，带键名输出解码后的值（缺失时输出空）",
		run:  func(v *vd, c *command) { v.hubPrefs(c.args) }},
	{name: "hub-prefs-set", params: "键[:s|i|l|b|set]=值…", min: 1, max: -1, check: checkHubPrefsSet, devOnly: true,
		help: `改测试版的中枢设置（files/hub/zeta.json，不存在时以应用身份创建；默认 :s，支持 :i/:l/:b/:set）：
force-stop 后原地改写；第一次改前备份原文件（或记下原先不存在），stop 时还原`,
		run: func(v *vd, c *command) { v.hubPrefsSet(c.args) }},
	{name: "sh", params: "[--stdin] '命令'", min: 1, max: 1, pipesStdin: true,
		help: "在 Android 一侧以 root 跑一条 shell 命令，原样输出、带回退出码；--stdin 时把标准输入交给它",
		run:  (*vd).sh},
	{name: "debian", params: "[--stdin] '命令'", min: 1, max: 1, pipesStdin: true,
		help: `在 Debian 里以 Linux 用户跑一条命令（手机经 ssh 登录，模拟器经进入脚本），原样输出；失败时退出码非 0。
带 --stdin 时把本地的标准输入交给它（比如往 Debian 里写文件：--stdin 'cat > 路径' < 文件）`,
		run: func(v *vd, c *command) { fmt.Print(v.debian(c.args[0], stdinIf(c.stdin))) }},
	{name: "fake", params: "剧本.jsonl | --off | --mark 标记名", min: 1, max: 2, check: checkFake, devOnly: true,
		help: `测试版之后起的对话换用按剧本回话的假 Claude（tools/fake-claude）：把它和剧本放到 Debian 的
~/.config/zeta-dev/fake-claude/，进度从第一轮算起；fake --off 或 stop 删掉，回到真的 claude。
fake --mark 标记名：放下剧本里 {"wait":"标记名"} 等的标记`,
		run: func(v *vd, c *command) { v.fake(c.args[0], c.args[len(c.args)-1]) }},
	{name: "main-check", local: true,
		help: "tools/phone-run 用：核对 ZETA_DEVICE 选的设备上能不能用 --main 开测试版，不能时说明原因、以退出码 1 失败；不碰设备",
		run: func(v *vd, _ *command) {
			if err := mainCheck(v.onPhone, os.Getenv("ZETA_DEVICE"), phoneMainAllowed()); err != nil {
				die("%s", err)
			}
		}},
	{name: "status", help: "虚拟屏在不在、屏号",
		run: func(v *vd, _ *command) { v.status() }},
	{name: "stop",
		help: `关掉虚拟屏（屏上的应用随屏销毁）；测试版另外 force-stop，撤销它的通知监听、改回 prefs-set 与 hub-prefs-set 改过的设置，
并把它留在用户「最近任务」里的记录全部清掉，假 Claude 的剧本也删掉。
force-stop 会让系统把那个包的无障碍服务从启用列表里拿掉，所以不对正式版做`,
		run: func(v *vd, _ *command) { v.stop() }},
}

// inputArgs 是 tap、swipe 的执行：命令名和参数原样交给 input。
func inputArgs(v *vd, c *command) { v.input(c.name + " " + strings.Join(c.args, " ")) }

// usage 是这条命令在用法里的那一段：一行写法，说明缩进在下面。
func (s *spec) usage() string {
	head := "  vd " + s.name
	if s.params != "" {
		head += " " + s.params
	}
	return head + "\n      " + strings.ReplaceAll(s.help, "\n", "\n      ") + "\n"
}

// usage 是不带参数时打印的全部用法。
func usage() string {
	var b strings.Builder
	b.WriteString(usageHead)
	for i := range commands {
		b.WriteString(commands[i].usage())
	}
	return strings.TrimRight(b.String(), "\n")
}

// command 是认出来的一条命令。参数在碰设备之前就核对完：认不出的不拿租约、不开模拟器。
type command struct {
	*spec
	args    []string
	release bool
	stdin   bool           // sh、debian 带了 --stdin
	main    bool           // launch、shot、nodes、tap-text 带了 --main
	match   *regexp.Regexp // nodes、tap-text 的正则
}

var (
	keyName       = regexp.MustCompile(`^[A-Za-z0-9_]+$`)
	assignment    = regexp.MustCompile(`(?s)^([A-Za-z0-9_]+)(?::(int))?=(.*)$`)
	hubAssignment = regexp.MustCompile(`(?s)^([A-Za-z0-9_]+)(?::(s|i|l|b|set))?=(.*)$`)
)

// parse 认出命令、核对参数，出错时返回给人看的说明。
func parse(argv []string) (command, error) {
	var c command
	var rest []string
	for _, a := range argv {
		if a == "--release" {
			c.release = true
		} else {
			rest = append(rest, a)
		}
	}
	if len(rest) > 0 {
		if i := slices.IndexFunc(commands, func(s spec) bool { return s.name == rest[0] }); i >= 0 {
			c.spec, c.args = &commands[i], rest[1:]
		}
	}
	if c.spec == nil {
		return c, errors.New(usage())
	}
	if c.pipesStdin && len(c.args) > 0 && c.args[0] == "--stdin" {
		c.stdin, c.args = true, c.args[1:]
	}
	if c.onMain && len(c.args) > 0 && c.args[0] == "--main" {
		c.main, c.args = true, c.args[1:]
	}
	switch {
	case len(c.args) < c.min || (c.max >= 0 && len(c.args) > c.max):
		return c, fmt.Errorf("vd %s 的参数个数不对，用法：\n%s", c.name, c.usage())
	case c.release && c.devOnly:
		return c, fmt.Errorf("vd %s 只给测试版用：去掉 --release", c.name)
	case c.check == nil:
		return c, nil
	}
	err := c.check(&c)
	return c, err
}

func checkIntegers(c *command) error {
	for _, a := range c.args {
		if _, err := strconv.Atoi(a); err != nil {
			return fmt.Errorf("vd %s 的参数要是整数：%s", c.name, a)
		}
	}
	return nil
}

func checkStart(c *command) error {
	if len(c.args) != 0 && len(c.args) != 3 {
		return fmt.Errorf("vd start 要么不给尺寸，要么给全宽、高、dpi")
	}
	return checkIntegers(c)
}

func checkKey(c *command) error {
	if !keyName.MatchString(c.args[0]) {
		return fmt.Errorf("vd key 的键码只含字母、数字、下划线：%s", c.args[0])
	}
	return nil
}

func checkPrefs(c *command) error {
	if slices.ContainsFunc(c.args, func(k string) bool { return !keyName.MatchString(k) }) {
		return fmt.Errorf("用法：vd [--release] prefs 键名…（键名只含字母、数字、下划线）")
	}
	return nil
}

func checkPrefsSet(c *command) error {
	for _, a := range c.args {
		m := assignment.FindStringSubmatch(a)
		if m == nil {
			return fmt.Errorf("用法：vd prefs-set 键[:int]=值…")
		}
		if _, err := strconv.Atoi(m[3]); m[2] == "int" && err != nil {
			return fmt.Errorf("%s 不是整数", a)
		}
	}
	return nil
}

func checkHubPrefs(c *command) error {
	if len(c.args) == 1 && !keyName.MatchString(c.args[0]) {
		return fmt.Errorf("用法：vd [--release] hub-prefs [键名]（键名只含字母、数字、下划线）")
	}
	return nil
}

func checkHubPrefsSet(c *command) error {
	for _, a := range c.args {
		if _, _, err := parseHubAssignment(a); err != nil {
			return err
		}
	}
	return nil
}

func checkFake(c *command) error {
	if (c.args[0] == "--mark") != (len(c.args) == 2) || (len(c.args) == 2 && !keyName.MatchString(c.args[1])) {
		return fmt.Errorf("用法：vd fake 剧本.jsonl | --off | --mark 标记名（标记名只含字母、数字、下划线）")
	}
	return nil
}

func compileMatch(c *command) error {
	pattern := ""
	if len(c.args) > 0 {
		pattern = c.args[0]
	}
	re, err := regexp.Compile(pattern)
	if err != nil {
		return fmt.Errorf("正则写错了：%v", err)
	}
	c.match = re
	return nil
}

// allowPhoneMain 是放行手机主屏的开关（环境变量）：手机的主屏是用户在用的，维护者同意占用时设成 1。
// tools/phone-run 认同一个，脚本里调的 vd 从环境里继承它。
const allowPhoneMain = "ZETA_ALLOW_PHONE_MAIN"

func phoneMainAllowed() bool { return os.Getenv(allowPhoneMain) == "1" }

// mainAllowed 核对能不能对设备 device 的主屏做带 --main 的命令：模拟器上都行；手机上只读的（anywhere）不用开关，别的要 allowed。
func mainAllowed(device string, anywhere, allowed bool) error {
	if device == "emu" || anywhere || allowed {
		return nil
	}
	return fmt.Errorf("手机的主屏是用户在用的，经维护者同意占用后设 %s=1 再跑", allowPhoneMain)
}

// mainCheck 是 main-check 的判断：按 ZETA_DEVICE（want）选出测试版所在的设备，再看能不能在它的主屏上开测试版。
func mainCheck(onPhone bool, want string, allowed bool) error {
	device, err := pickDevice(true, onPhone, want)
	if err != nil {
		return err
	}
	return mainAllowed(device, false, allowed)
}

// die 把说明写到标准错误，以退出码 1 退出。
func die(format string, a ...any) {
	fmt.Fprintf(os.Stderr, format+"\n", a...)
	os.Exit(1)
}

func main() {
	c, err := parse(os.Args[1:])
	if err != nil {
		die("%s", err)
	}
	v := newVD(!c.release)
	if !c.local {
		v.connect()
	}
	if c.main {
		if err := mainAllowed(v.device, c.mainAnywhere, phoneMainAllowed()); err != nil {
			die("vd %s --main：%s", c.name, err)
		}
	}
	c.run(v, &c)
}
