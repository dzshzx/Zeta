package main

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

const (
	release   = "com.dzshzx.zeta"
	activity  = "com.dzshzx.zeta.ui.MainActivity" // 类名不随包名变：测试版只加了 applicationIdSuffix
	emuSerial = "emulator-5554"
)

var phoneScreen = [3]int{1220, 2656, 520}

type vd struct {
	tools  string // 本仓的 tools/ 目录
	sdk    string
	dev    bool   // 测试版
	device string // phone 或 emu
	serial string // 目标设备的唯一 adb 序列号
	// 下面三个按测试版还是正式版定：包名、虚拟屏名字（VdHold 的第 5 个参数）、设备上的工作目录
	pkg, name, work string
	settings        map[string]string // setting 读过的，一次调用里不再重复起 git
}

func newVD(dev bool) *vd {
	v := &vd{tools: toolsDir(), dev: dev, device: "phone"}
	v.sdk = os.Getenv("ANDROID_HOME") // 同 tools/gradle
	if v.sdk == "" {
		v.sdk = filepath.Join(os.Getenv("HOME"), "Android", "Sdk")
	}
	if dev {
		v.pkg, v.name = release+".dev", "zeta-vd"
	} else {
		v.pkg, v.name = release, "zeta-screen-main"
	}
	v.work = "/data/local/tmp/" + v.name
	return v
}

func toolsDir() string {
	exe, err := os.Executable()
	if err == nil {
		exe, err = filepath.EvalSymlinks(exe)
	}
	if err != nil {
		die("找不到 vd 自己的位置：%v", err)
	}
	dir := filepath.Dir(filepath.Dir(filepath.Dir(exe)))
	if _, err := os.Stat(filepath.Join(dir, "vdisplay", "VdHold.java")); err != nil {
		die("%s 不在 Zeta 仓的 tools/vdisplay/build 下：经 tools/vd 运行", exe)
	}
	return dir
}

// connect 选设备、校验序列号、拿租约、开模拟器并核对 adb 设备在线。
// 在 tools/phone-run 里（有 ZETA_PHONE_TICKET）时它已经开好模拟器、排队拿到了租约，这里不再重做。
// 碰正式版先问 phone-lock 让不让：phone-run 里不拿租约，这一问照样要过。
func (v *vd) connect() {
	device, err := pickDevice(v.dev, os.Getenv("ZETA_DEVICE"))
	if err != nil {
		die("%s", err)
	}
	v.device = device
	if !v.dev {
		v.tool("phone-lock", "--check", "main")
	}
	serial, err := resolveSerial(v.device, v.setting("ZETA_PHONE_SERIAL", "phoneSerial", ""))
	if err != nil {
		die("%s", err)
	}
	v.serial = serial
	if os.Getenv("ZETA_PHONE_TICKET") == "" {
		v.lease()
		if v.device == "emu" {
			v.tool("emu", "start") // 拿到租约之后才开：被拒绝时不白开一次模拟器
		}
	}
	v.checkDeviceOnline()
}

func pickDevice(dev bool, want string) (string, error) {
	if want == "" {
		want = "emu"
	}
	if want != "emu" && want != "phone" {
		return "", fmt.Errorf("ZETA_DEVICE 只能是 emu 或 phone（现在是 %s）", want)
	}
	if dev {
		return want, nil
	}
	return "phone", nil
}

func resolveSerial(device, configured string) (string, error) {
	switch device {
	case "emu":
		return emuSerial, nil
	case "phone":
		s := strings.TrimSpace(configured)
		if s == "" {
			return "", fmt.Errorf("连真机必须显式指定 adb 序列号：设 ZETA_PHONE_SERIAL，或 git config zeta.phoneSerial <序列号>")
		}
		if strings.ContainsAny(s, " \t\r\n") {
			return "", fmt.Errorf("真机 adb 序列号不能包含空白字符（现在是 %q）", s)
		}
		if strings.HasPrefix(s, "emulator-") {
			return "", fmt.Errorf("真机序列号不能是模拟器（现在是 %s）：请设真实设备的 ZETA_PHONE_SERIAL 或 zeta.phoneSerial", s)
		}
		return s, nil
	default:
		return "", fmt.Errorf("不支持的设备类型：%s", device)
	}
}

// lease 按设备和包拿租约（见 tools/phone-lock：模拟器上的测试版 emu，真机上的测试版 dev、正式版 main），拿不到就退出。
// 谁能碰哪个包由 phone-lock 定。
func (v *vd) lease() {
	kind := "main"
	if v.device == "emu" {
		kind = "emu"
	} else if v.dev {
		kind = "dev"
	}
	v.tool("phone-lock", kind)
}

func (v *vd) tool(name string, args ...string) {
	cmd := exec.Command(filepath.Join(v.tools, name), args...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			os.Exit(exit.ExitCode())
		}
		die("%s：%v", name, err)
	}
}

func (v *vd) setting(env, key, def string) string {
	value, seen := v.settings[env]
	if !seen {
		if value = os.Getenv(env); value == "" {
			out, _ := exec.Command("git", "-C", v.tools, "config", "--get", "zeta."+key).Output()
			value = strings.TrimSpace(string(out))
		}
		if v.settings == nil {
			v.settings = map[string]string{}
		}
		v.settings[env] = value
	}
	if value == "" {
		return def
	}
	return value
}

func (v *vd) adb() []string {
	if v.serial == "" {
		die("未指定 adb 目标序列号")
	}
	return []string{filepath.Join(v.sdk, "platform-tools", "adb"), "-s", v.serial}
}

func (v *vd) checkDeviceOnline() {
	r := capture(append(v.adb(), "get-state"), nil)
	state := strings.TrimSpace(string(r.stdout))
	if r.code != 0 || state != "device" {
		if state == "" {
			state = strings.TrimSpace(string(r.stderr))
		}
		if state == "" {
			state = "未连接"
		}
		die("adb 设备 %s 不可用（%s）；请检查连接与序列号，不自动回退到其他设备", v.serial, state)
	}
}

type result struct {
	stdout, stderr []byte
	code           int
}

func capture(argv []string, data []byte) result {
	cmd := exec.Command(argv[0], argv[1:]...)
	if data != nil {
		cmd.Stdin = bytes.NewReader(data)
	}
	var out, errOut bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errOut
	err := cmd.Run()
	r := result{out.Bytes(), errOut.Bytes(), 0}
	var exit *exec.ExitError
	switch {
	case errors.As(err, &exit):
		r.code = exit.ExitCode()
	case err != nil:
		die("跑不了 %s：%v", argv[0], err)
	}
	return r
}

// runArgv 构造在目标设备 Android 一侧以 root 运行 cmd 的完整 adb 命令行。
// 模拟器（tools/emu）adbd 已是 root；真机经 adb -s <序列号> 通过 su -c 提权。远端加 timeout：adb 断开后远端进程不会自己停。
func (v *vd) runArgv(cmd string, seconds int) []string {
	t := strconv.Itoa(seconds)
	sh := []string{"timeout", t, "/system/bin/sh", "-c", "export PATH=/system/bin:$PATH; " + cmd}
	remote := shJoin(sh)
	if v.device == "phone" {
		remote = shJoin([]string{"su", "-c", remote})
	}
	return append(v.adb(), "shell", "-T", remote)
}

// run 在 Android 一侧以 root 运行 cmd。
func (v *vd) run(cmd string, data []byte, seconds int) result {
	return capture(v.runArgv(cmd, seconds), data)
}

// android 在 Android 一侧以 root 跑 cmd，返回标准输出；失败时退出。
func (v *vd) android(cmd string) string { return v.androidIn(cmd, nil) }

func (v *vd) androidIn(cmd string, data []byte) string {
	r := v.run(cmd, data, 120)
	if r.code != 0 {
		die("android 命令失败（%d）：%s\n%s", r.code, cmd, strings.TrimSpace(string(r.stderr)))
	}
	return string(r.stdout)
}

func (v *vd) try(cmd string) string {
	return string(v.run(cmd, nil, 120).stdout)
}

// shellUnsafe：只含这些字符的参数不加引号（规则同 Python 的 shlex.quote）。
var shellUnsafe = regexp.MustCompile(`[^\w@%+=:,./-]`)

func shQuote(s string) string {
	if s == "" {
		return "''"
	}
	if !shellUnsafe.MatchString(s) {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'"'"'`) + "'"
}

func shJoin(args []string) string {
	quoted := make([]string, len(args))
	for i, a := range args {
		quoted[i] = shQuote(a)
	}
	return strings.Join(quoted, " ")
}
