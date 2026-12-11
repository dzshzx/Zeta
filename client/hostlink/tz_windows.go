package hostlink

import (
	"sync"
	"syscall"
	"unsafe"
)

// loadLibrarySearchSystem32 是 LoadLibraryExW 的 LOAD_LIBRARY_SEARCH_SYSTEM32：DLL 和它依赖的 DLL 都只从 System32 找。
const loadLibrarySearchSystem32 = 0x00000800

var procLoadLibraryExW = syscall.NewLazyDLL("kernel32.dll").NewProc("LoadLibraryExW")

// systemZoneName 是系统时区的 IANA 名字（如 Asia/Shanghai）：Windows 上 Go 的 time.Local 只叫 Local，改问系统自带的 ICU。
// 只问一次，同 Windows 上 time.Local 启动时定下。测试可以换掉它。
var systemZoneName = sync.OnceValue(icuDefaultZoneName)

// icuDefaultZoneName 调 Windows 10 1903 起 System32\icu.dll 的 ucal_getDefaultTimeZone（Windows 时区名到 IANA 名的对照随系统更新）。
// icu.dll 只从 System32 加载（防 DLL 预加载劫持）。没有 ICU、出错或 ICU 也认不出（Etc/Unknown）时为空。
func icuDefaultZoneName() string {
	dll, _ := syscall.UTF16PtrFromString("icu.dll")
	h, _, _ := procLoadLibraryExW.Call(uintptr(unsafe.Pointer(dll)), 0, loadLibrarySearchSystem32)
	if h == 0 {
		return ""
	}
	proc, err := syscall.GetProcAddress(syscall.Handle(h), "ucal_getDefaultTimeZone")
	if err != nil {
		return ""
	}
	buf := make([]uint16, 128)
	var status int32 // ICU 的 UErrorCode：大于 0 是出错
	r, _, _ := syscall.SyscallN(proc, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)), uintptr(unsafe.Pointer(&status)))
	// 返回值是 int32_t，返回寄存器的高 32 位没有约定，先截断。名字超出缓冲区时 ICU 报 U_BUFFER_OVERFLOW_ERROR（status > 0）；
	// 再比一次长度，防 ICU 行为异常时切片越界
	n := int32(r)
	if status > 0 || n <= 0 || int(n) > len(buf) {
		return ""
	}
	if name := syscall.UTF16ToString(buf[:n]); name != "Etc/Unknown" {
		return name
	}
	return ""
}
