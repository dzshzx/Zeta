package hostlink

import (
	"os"
	"path/filepath"
	"sync"
	"syscall"
	"unsafe"
)

// systemZoneName 是系统时区的 IANA 名字（如 Asia/Shanghai）：Windows 上 Go 的 time.Local 只叫 Local，改问系统自带的
// ICU（Windows 10 1903 起 System32\icu.dll 的 ucal_getDefaultTimeZone，Windows 时区名到 IANA 名的对照随系统更新）。
// DLL 按 System32 的绝对路径加载，不走搜索路径（防 DLL 预加载劫持）。只问一次，同 Windows 上 time.Local 启动时定下；
// 没有 ICU 或出错时为空。
var systemZoneName = sync.OnceValue(func() string {
	root := os.Getenv("SystemRoot")
	if root == "" {
		return ""
	}
	proc := syscall.NewLazyDLL(filepath.Join(root, "System32", "icu.dll")).NewProc("ucal_getDefaultTimeZone")
	if proc.Find() != nil {
		return ""
	}
	buf := make([]uint16, 128)
	var status int32 // ICU 的 UErrorCode：大于 0 是出错
	n, _, _ := proc.Call(uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)), uintptr(unsafe.Pointer(&status)))
	// 名字超出缓冲区时 ICU 报 U_BUFFER_OVERFLOW_ERROR（status > 0）；再比一次长度，防 ICU 行为异常时切片越界
	if status > 0 || n > uintptr(len(buf)) {
		return ""
	}
	return syscall.UTF16ToString(buf[:n])
})
