//go:build windows

package wintoast

import (
	"fmt"
	"runtime"
	"sync"
	"syscall"
	"unsafe"
)

const (
	// loadLibrarySearchSystem32 限制 LoadLibraryExW 仅从 System32 加载系统 DLL，防止 DLL 预加载劫持。
	loadLibrarySearchSystem32 = 0x00000800

	sOK                 = 0x00000000
	sFalse              = 0x00000001
	eNoInterface        = 0x80004002
	ePointer            = 0x80004003
	classENoAggregation = 0x80040110
	rpcEChangedMode     = 0x80010106

	coinitApartmentThreaded = 0x2
	roInitMultithreaded     = 0x1

	clsctxInprocServer = 0x1
	clsctxLocalServer  = 0x4
	regclsMultipleUse  = 0x1

	stgmReadWrite = 0x00000002

	vtLPWSTR = 31
	vtCLSID  = 72

	keyCreateSubKey = 0x0004
)

var (
	iidIUnknown                        = MustParseGUID("{00000000-0000-0000-C000-000000000046}")
	iidIClassFactory                   = MustParseGUID("{00000001-0000-0000-C000-000000000046}")
	iidINotificationActivationCallback = MustParseGUID("{53E31837-6600-4A81-9395-75CFFE746F94}")

	clsidShellLink    = MustParseGUID("{00021401-0000-0000-C000-000000000046}")
	iidIShellLinkW    = MustParseGUID("{000214F9-0000-0000-C000-000000000046}")
	iidIPersistFile   = MustParseGUID("{0000010B-0000-0000-C000-000000000046}")
	iidIPropertyStore = MustParseGUID("{886D8EEB-8CF2-4446-8D02-CDBA1DBDCF99}")

	iidIXmlDocument                     = MustParseGUID("{F7F3A506-1E87-42D6-BCFB-B8C809FA5494}")
	iidIXmlDocumentIO                   = MustParseGUID("{6CD0E74E-EE65-4489-9EBF-CA43E87BA637}")
	iidIToastNotificationFactory        = MustParseGUID("{04124B20-82C6-4229-B109-FD9ED4662B53}")
	iidIToastNotification2              = MustParseGUID("{9DFB9FD1-143A-490E-90BF-B9FBA7132DE7}")
	iidIToastNotificationManagerStatics = MustParseGUID("{50AC103F-D235-4598-BBEF-98FE4D1A3AD4}")
	iidIToastNotificationManagerStatic2 = MustParseGUID("{7AB93C52-0E48-4750-BA9D-1A4113981847}")

	pkeyAppUserModelID = propertyKey{
		fmtid: MustParseGUID("{9F4C2855-9F79-4B39-A8D0-E1D42DE1D5F3}"),
		pid:   5,
	}
	pkeyToastActivatorCLSID = propertyKey{
		fmtid: MustParseGUID("{9F4C2855-9F79-4B39-A8D0-E1D42DE1D5F3}"),
		pid:   26,
	}
)

// propertyKey 与 Windows PROPERTYKEY（20 字节）内存布局一致。
type propertyKey struct {
	fmtid GUID
	pid   uint32
}

// propVariant 与 Windows PROPVARIANT（64 位 24 字节 / 32 位 16 字节）内存布局一致。
type propVariant struct {
	vt        uint16
	reserved1 uint16
	reserved2 uint16
	reserved3 uint16
	val       unsafe.Pointer
	pad       uintptr
}

// comIface 是标准 COM/WinRT 接口对象指针视图，首字段指向虚函数表。
type comIface struct {
	vtbl *[32]uintptr
}

type hstring uintptr

type winProcs struct {
	setProcessAUMID uintptr

	coInitializeEx        uintptr
	coUninitialize        uintptr
	coCreateInstance      uintptr
	coRegisterClassObject uintptr
	coRevokeClassObject   uintptr
	propVariantClear      uintptr

	roInitialize           uintptr
	roUninitialize         uintptr
	roGetActivationFactory uintptr
	roActivateInstance     uintptr
	windowsCreateString    uintptr
	windowsDeleteString    uintptr

	regCreateKeyExW uintptr
	regSetValueExW  uintptr
}

var (
	procLoadLibraryExW = syscall.NewLazyDLL("kernel32.dll").NewProc("LoadLibraryExW")

	procsOnce sync.Once
	procs     winProcs
	procsErr  error
)

func loadWinProcs() (*winProcs, error) {
	procsOnce.Do(func() {
		shell32, err := loadSystemDLL("shell32.dll")
		if err != nil {
			procsErr = err
			return
		}
		ole32, err := loadSystemDLL("ole32.dll")
		if err != nil {
			procsErr = err
			return
		}
		combase, err := loadSystemDLL("combase.dll")
		if err != nil {
			procsErr = err
			return
		}
		advapi32, err := loadSystemDLL("advapi32.dll")
		if err != nil {
			procsErr = err
			return
		}

		var p winProcs
		if p.setProcessAUMID, err = getProc(shell32, "SetCurrentProcessExplicitAppUserModelID"); err != nil {
			procsErr = err
			return
		}
		if p.coInitializeEx, err = getProc(ole32, "CoInitializeEx"); err != nil {
			procsErr = err
			return
		}
		if p.coUninitialize, err = getProc(ole32, "CoUninitialize"); err != nil {
			procsErr = err
			return
		}
		if p.coCreateInstance, err = getProc(ole32, "CoCreateInstance"); err != nil {
			procsErr = err
			return
		}
		if p.coRegisterClassObject, err = getProc(ole32, "CoRegisterClassObject"); err != nil {
			procsErr = err
			return
		}
		if p.coRevokeClassObject, err = getProc(ole32, "CoRevokeClassObject"); err != nil {
			procsErr = err
			return
		}
		if p.propVariantClear, err = getProc(ole32, "PropVariantClear"); err != nil {
			procsErr = err
			return
		}
		if p.roInitialize, err = getProc(combase, "RoInitialize"); err != nil {
			procsErr = err
			return
		}
		if p.roUninitialize, err = getProc(combase, "RoUninitialize"); err != nil {
			procsErr = err
			return
		}
		if p.roGetActivationFactory, err = getProc(combase, "RoGetActivationFactory"); err != nil {
			procsErr = err
			return
		}
		if p.roActivateInstance, err = getProc(combase, "RoActivateInstance"); err != nil {
			procsErr = err
			return
		}
		if p.windowsCreateString, err = getProc(combase, "WindowsCreateString"); err != nil {
			procsErr = err
			return
		}
		if p.windowsDeleteString, err = getProc(combase, "WindowsDeleteString"); err != nil {
			procsErr = err
			return
		}
		if p.regCreateKeyExW, err = getProc(advapi32, "RegCreateKeyExW"); err != nil {
			procsErr = err
			return
		}
		if p.regSetValueExW, err = getProc(advapi32, "RegSetValueExW"); err != nil {
			procsErr = err
			return
		}
		procs = p
	})
	if procsErr != nil {
		return nil, procsErr
	}
	return &procs, nil
}

func loadSystemDLL(name string) (syscall.Handle, error) {
	u, err := syscall.UTF16PtrFromString(name)
	if err != nil {
		return 0, err
	}
	h, _, callErr := procLoadLibraryExW.Call(uintptr(unsafe.Pointer(u)), 0, loadLibrarySearchSystem32)
	runtime.KeepAlive(u)
	if h == 0 {
		return 0, fmt.Errorf("wintoast: load %s: %w", name, callErr)
	}
	return syscall.Handle(h), nil
}

func getProc(h syscall.Handle, name string) (uintptr, error) {
	addr, err := syscall.GetProcAddress(h, name)
	if err != nil {
		return 0, fmt.Errorf("wintoast: proc %s: %w", name, err)
	}
	return addr, nil
}

func hrFailed(hr uintptr) bool {
	return int32(hr) < 0
}

func hrErr(op string, hr uintptr) error {
	return fmt.Errorf("wintoast: %s failed (HRESULT 0x%08X)", op, uint32(hr))
}

func comRelease(obj *comIface) {
	if obj != nil {
		_, _, _ = syscall.SyscallN(obj.vtbl[2], uintptr(unsafe.Pointer(obj)))
	}
}

func comQueryInterface(obj *comIface, iid *GUID) (*comIface, error) {
	var out *comIface
	hr, _, _ := syscall.SyscallN(obj.vtbl[0], uintptr(unsafe.Pointer(obj)), uintptr(unsafe.Pointer(iid)), uintptr(unsafe.Pointer(&out)))
	if hrFailed(hr) {
		return nil, hrErr("QueryInterface", hr)
	}
	if out == nil {
		return nil, hrErr("QueryInterface(nil)", eNoInterface)
	}
	return out, nil
}

func newHString(p *winProcs, s string) (hstring, error) {
	var hs hstring
	if s == "" {
		hr, _, _ := syscall.SyscallN(p.windowsCreateString, 0, 0, uintptr(unsafe.Pointer(&hs)))
		if hrFailed(hr) {
			return 0, hrErr("WindowsCreateString", hr)
		}
		return hs, nil
	}
	u, err := syscall.UTF16FromString(s)
	if err != nil {
		return 0, fmt.Errorf("wintoast: encode UTF-16: %w", err)
	}
	// len(u)-1 排除末尾 NUL，符合 WindowsCreateString 约定。
	hr, _, _ := syscall.SyscallN(p.windowsCreateString, uintptr(unsafe.Pointer(&u[0])), uintptr(len(u)-1), uintptr(unsafe.Pointer(&hs)))
	runtime.KeepAlive(u)
	if hrFailed(hr) {
		return 0, hrErr("WindowsCreateString", hr)
	}
	return hs, nil
}

func deleteHString(p *winProcs, hs hstring) {
	if hs != 0 {
		_, _, _ = syscall.SyscallN(p.windowsDeleteString, uintptr(hs))
	}
}

func propVariantClear(p *winProcs, pv *propVariant) {
	if pv != nil && pv.vt != 0 {
		_, _, _ = syscall.SyscallN(p.propVariantClear, uintptr(unsafe.Pointer(pv)))
	}
}

func utf16PtrToString(p *uint16) string {
	if p == nil {
		return ""
	}
	const maxUnits = 4096
	buf := unsafe.Slice(p, maxUnits)
	n := 0
	for n < maxUnits && buf[n] != 0 {
		n++
	}
	return syscall.UTF16ToString(buf[:n])
}
