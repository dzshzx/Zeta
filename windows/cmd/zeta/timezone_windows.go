package main

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

// ucalGetDefaultTimeZone 是 Windows 10 1903 起系统自带的 ICU（System32\icu.dll）里的 ucal_getDefaultTimeZone，
// 按系统时区设置给出 IANA 名字（如 Asia/Shanghai）；Windows 时区名到 IANA 名的对照随系统更新。
var ucalGetDefaultTimeZone = windows.NewLazySystemDLL("icu.dll").NewProc("ucal_getDefaultTimeZone")

// systemTimeZone 是交给设备的系统时区 IANA 名字。Windows 上 Go 的 time.Local 不带 IANA 名字，不问系统时
// hostlink.LocalTimeZone 只能退成 POSIX 写法的固定偏移（如 <+08>-8），那边的 Go 程序（agy、zeta-helper）不认、
// 按 UTC 记时间。系统没有 ICU 或出错时为空，仍照旧退回固定偏移。
func systemTimeZone() string {
	if ucalGetDefaultTimeZone.Find() != nil {
		return ""
	}
	buf := make([]uint16, 128)
	var status int32 // ICU 的 UErrorCode：大于 0 是出错
	n, _, _ := ucalGetDefaultTimeZone.Call(
		uintptr(unsafe.Pointer(&buf[0])),
		uintptr(len(buf)),
		uintptr(unsafe.Pointer(&status)),
	)
	if status > 0 || int32(n) <= 0 || int(n) > len(buf) {
		return ""
	}
	return windows.UTF16ToString(buf[:n])
}
