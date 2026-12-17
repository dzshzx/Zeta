//go:build windows

package wintoast

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"unsafe"
)

// SetProcessAUMID 设置当前进程的显式 AppUserModelID，供 Windows 通知中心与开始菜单快捷方式关联。
func SetProcessAUMID(aumid string) error {
	if strings.TrimSpace(aumid) == "" {
		return fmt.Errorf("wintoast: empty AUMID")
	}
	p, err := loadWinProcs()
	if err != nil {
		return err
	}
	u, err := syscall.UTF16PtrFromString(aumid)
	if err != nil {
		return err
	}
	hr, _, _ := syscall.SyscallN(p.setProcessAUMID, uintptr(unsafe.Pointer(u)))
	runtime.KeepAlive(u)
	if hrFailed(hr) {
		return hrErr("SetCurrentProcessExplicitAppUserModelID", hr)
	}
	return nil
}

// ensureRegistration 写入 HKCU COM LocalServer32、HKCU AppUserModelId 并按需创建/更新用户开始菜单快捷方式。
// 仅写当前用户（HKCU 与 %APPDATA%），不需要管理员权限。
func ensureRegistration(p *winProcs, id Identity, exePath string) error {
	cmd, err := LocalServerCommand(exePath)
	if err != nil {
		return err
	}
	clsidKey := `Software\Classes\CLSID\` + id.CLSID + `\LocalServer32`
	if err := regSetSZ(p, clsidKey, "", cmd); err != nil {
		return fmt.Errorf("wintoast: register LocalServer32: %w", err)
	}

	// 同时写入 HKCU AppUserModelId（Windows 10 1903+ 原生支持，作为开始菜单受限时的双保险）。
	aumidKey := `Software\Classes\AppUserModelId\` + id.AUMID
	_ = regSetSZ(p, aumidKey, "DisplayName", id.AppName)
	_ = regSetSZ(p, aumidKey, "CustomActivator", id.CLSID)

	// 在独立 STA 线程更新开始菜单快捷方式的 AUMID 与 ToastActivatorCLSID。
	if err := ensureStartMenuShortcutSTA(p, id, exePath); err != nil {
		return err
	}
	return nil
}

func regSetSZ(p *winProcs, subKey, valueName, data string) error {
	keyPtr, err := syscall.UTF16PtrFromString(subKey)
	if err != nil {
		return err
	}
	var hKey syscall.Handle
	r1, _, _ := syscall.SyscallN(
		p.regCreateKeyExW,
		uintptr(syscall.HKEY_CURRENT_USER),
		uintptr(unsafe.Pointer(keyPtr)),
		0,
		0,
		0,
		uintptr(syscall.KEY_QUERY_VALUE|syscall.KEY_SET_VALUE|keyCreateSubKey),
		0,
		uintptr(unsafe.Pointer(&hKey)),
		0,
	)
	runtime.KeepAlive(keyPtr)
	if r1 != 0 {
		return fmt.Errorf("RegCreateKeyExW(%s): %w", subKey, syscall.Errno(r1))
	}
	defer syscall.RegCloseKey(hKey)

	var valPtr *uint16
	if valueName != "" {
		valPtr, err = syscall.UTF16PtrFromString(valueName)
		if err != nil {
			return err
		}
	}
	u, err := syscall.UTF16FromString(data)
	if err != nil {
		return err
	}
	byteLen := uint32(len(u) * 2)
	if regValueEqualsSZ(hKey, valPtr, u) {
		return nil
	}
	r2, _, _ := syscall.SyscallN(
		p.regSetValueExW,
		uintptr(hKey),
		uintptr(unsafe.Pointer(valPtr)),
		0,
		uintptr(syscall.REG_SZ),
		uintptr(unsafe.Pointer(&u[0])),
		uintptr(byteLen),
	)
	runtime.KeepAlive(valPtr)
	runtime.KeepAlive(u)
	if r2 != 0 {
		return fmt.Errorf("RegSetValueExW(%s\\%s): %w", subKey, valueName, syscall.Errno(r2))
	}
	return nil
}

func regValueEqualsSZ(hKey syscall.Handle, valPtr *uint16, want []uint16) bool {
	wantBytes := uint32(len(want) * 2)
	var typ uint32
	n := wantBytes
	buf := make([]uint16, len(want))
	if err := syscall.RegQueryValueEx(hKey, valPtr, nil, &typ, (*byte)(unsafe.Pointer(&buf[0])), &n); err != nil {
		return false
	}
	if typ != syscall.REG_SZ || n != wantBytes {
		return false
	}
	for i := range want {
		if buf[i] != want[i] {
			return false
		}
	}
	return true
}

func ensureStartMenuShortcutSTA(p *winProcs, id Identity, exePath string) error {
	done := make(chan error, 1)
	go func() {
		// 保持锁定直到 goroutine 退出，让 Go 运行时回收专用 STA 线程。
		runtime.LockOSThread()
		hr, _, _ := syscall.SyscallN(p.coInitializeEx, 0, coinitApartmentThreaded)
		needUninit := hr == sOK || hr == sFalse
		if hrFailed(hr) && uint32(hr) != rpcEChangedMode {
			done <- hrErr("CoInitializeEx(STA)", hr)
			return
		}
		if needUninit {
			defer syscall.SyscallN(p.coUninitialize)
		}
		done <- ensureStartMenuShortcut(p, id, exePath)
	}()
	return <-done
}

func ensureStartMenuShortcut(p *winProcs, id Identity, exePath string) error {
	appData, err := os.UserConfigDir()
	if err != nil || strings.TrimSpace(appData) == "" {
		appData = os.Getenv("APPDATA")
	}
	if strings.TrimSpace(appData) == "" {
		return nil
	}
	startMenuDir := filepath.Join(appData, "Microsoft", "Windows", "Start Menu")
	if st, err := os.Stat(startMenuDir); err != nil || !st.IsDir() {
		// 开发态/受限容器环境没有开始菜单目录时安静跳过。
		return nil
	}
	programsDir := filepath.Join(startMenuDir, "Programs")
	if err := os.MkdirAll(programsDir, 0o755); err != nil {
		return fmt.Errorf("wintoast: mkdir start menu programs: %w", err)
	}
	shortcutPath := filepath.Join(programsDir, id.ShortcutName)

	var shellLink *comIface
	hr, _, _ := syscall.SyscallN(
		p.coCreateInstance,
		uintptr(unsafe.Pointer(&clsidShellLink)),
		0,
		clsctxInprocServer,
		uintptr(unsafe.Pointer(&iidIShellLinkW)),
		uintptr(unsafe.Pointer(&shellLink)),
	)
	runtime.KeepAlive(&clsidShellLink)
	runtime.KeepAlive(&iidIShellLinkW)
	if hrFailed(hr) || shellLink == nil {
		return hrErr("CoCreateInstance(ShellLink)", hr)
	}
	defer comRelease(shellLink)

	persistFile, err := comQueryInterface(shellLink, &iidIPersistFile)
	if err != nil {
		return err
	}
	defer comRelease(persistFile)

	propStore, err := comQueryInterface(shellLink, &iidIPropertyStore)
	if err != nil {
		return err
	}
	defer comRelease(propStore)

	shortcutUTF16, err := syscall.UTF16PtrFromString(shortcutPath)
	if err != nil {
		return err
	}

	if _, statErr := os.Stat(shortcutPath); statErr == nil {
		loadHR, _, _ := syscall.SyscallN(persistFile.vtbl[5], uintptr(unsafe.Pointer(persistFile)), uintptr(unsafe.Pointer(shortcutUTF16)), stgmReadWrite)
		if !hrFailed(loadHR) && shortcutMatches(p, shellLink, propStore, id, exePath) {
			return nil
		}
	}

	exeUTF16, err := syscall.UTF16PtrFromString(exePath)
	if err != nil {
		return err
	}
	dirUTF16, err := syscall.UTF16PtrFromString(filepath.Dir(exePath))
	if err != nil {
		return err
	}
	descUTF16, err := syscall.UTF16PtrFromString(id.AppName)
	if err != nil {
		return err
	}
	aumidUTF16, err := syscall.UTF16PtrFromString(id.AUMID)
	if err != nil {
		return err
	}

	// IShellLinkW: SetPath(20), SetWorkingDirectory(9), SetDescription(7), SetIconLocation(17)
	if hr, _, _ := syscall.SyscallN(shellLink.vtbl[20], uintptr(unsafe.Pointer(shellLink)), uintptr(unsafe.Pointer(exeUTF16))); hrFailed(hr) {
		return hrErr("IShellLinkW.SetPath", hr)
	}
	_, _, _ = syscall.SyscallN(shellLink.vtbl[9], uintptr(unsafe.Pointer(shellLink)), uintptr(unsafe.Pointer(dirUTF16)))
	_, _, _ = syscall.SyscallN(shellLink.vtbl[7], uintptr(unsafe.Pointer(shellLink)), uintptr(unsafe.Pointer(descUTF16)))
	_, _, _ = syscall.SyscallN(shellLink.vtbl[17], uintptr(unsafe.Pointer(shellLink)), uintptr(unsafe.Pointer(exeUTF16)), 0)

	// IPropertyStore: SetValue(6), Commit(7)
	pvAUMID := propVariant{vt: vtLPWSTR, val: unsafe.Pointer(aumidUTF16)}
	hr, _, _ = syscall.SyscallN(propStore.vtbl[6], uintptr(unsafe.Pointer(propStore)), uintptr(unsafe.Pointer(&pkeyAppUserModelID)), uintptr(unsafe.Pointer(&pvAUMID)))
	runtime.KeepAlive(aumidUTF16)
	if hrFailed(hr) {
		return hrErr("IPropertyStore.SetValue(AUMID)", hr)
	}

	clsid := id.CLSIDBytes
	pvCLSID := propVariant{vt: vtCLSID, val: unsafe.Pointer(&clsid)}
	hr, _, _ = syscall.SyscallN(propStore.vtbl[6], uintptr(unsafe.Pointer(propStore)), uintptr(unsafe.Pointer(&pkeyToastActivatorCLSID)), uintptr(unsafe.Pointer(&pvCLSID)))
	runtime.KeepAlive(&clsid)
	if hrFailed(hr) {
		return hrErr("IPropertyStore.SetValue(ToastActivatorCLSID)", hr)
	}

	if hr, _, _ := syscall.SyscallN(propStore.vtbl[7], uintptr(unsafe.Pointer(propStore))); hrFailed(hr) {
		return hrErr("IPropertyStore.Commit", hr)
	}

	// IPersistFile: Save(6)
	hr, _, _ = syscall.SyscallN(persistFile.vtbl[6], uintptr(unsafe.Pointer(persistFile)), uintptr(unsafe.Pointer(shortcutUTF16)), 1)
	if hrFailed(hr) {
		return hrErr("IPersistFile.Save", hr)
	}
	return nil
}

func shortcutMatches(p *winProcs, shellLink, propStore *comIface, id Identity, exePath string) bool {
	buf := make([]uint16, 1024)
	hr, _, _ := syscall.SyscallN(shellLink.vtbl[3], uintptr(unsafe.Pointer(shellLink)), uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)), 0, 0)
	if hrFailed(hr) {
		return false
	}
	gotPath := syscall.UTF16ToString(buf)
	if !strings.EqualFold(filepath.Clean(gotPath), filepath.Clean(exePath)) {
		return false
	}

	var pvAUMID propVariant
	hr, _, _ = syscall.SyscallN(propStore.vtbl[5], uintptr(unsafe.Pointer(propStore)), uintptr(unsafe.Pointer(&pkeyAppUserModelID)), uintptr(unsafe.Pointer(&pvAUMID)))
	defer propVariantClear(p, &pvAUMID)
	if hrFailed(hr) || pvAUMID.vt != vtLPWSTR || pvAUMID.val == nil {
		return false
	}
	if utf16PtrToString((*uint16)(pvAUMID.val)) != id.AUMID {
		return false
	}

	var pvCLSID propVariant
	hr, _, _ = syscall.SyscallN(propStore.vtbl[5], uintptr(unsafe.Pointer(propStore)), uintptr(unsafe.Pointer(&pkeyToastActivatorCLSID)), uintptr(unsafe.Pointer(&pvCLSID)))
	defer propVariantClear(p, &pvCLSID)
	if hrFailed(hr) || pvCLSID.vt != vtCLSID || pvCLSID.val == nil {
		return false
	}
	return (*GUID)(pvCLSID.val).Equal(id.CLSIDBytes)
}
