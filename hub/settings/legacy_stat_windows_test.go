//go:build windows

package settings

import (
	"os"

	"golang.org/x/sys/windows"
)

type fileIdentity struct {
	dev uint64
	ino uint64
}

func statFileIdentity(path string) (fileIdentity, os.FileInfo, error) {
	info, err := os.Stat(path)
	if err != nil {
		return fileIdentity{}, nil, err
	}
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return fileIdentity{}, info, err
	}
	h, err := windows.CreateFile(p, windows.FILE_READ_ATTRIBUTES,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
		nil, windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS, 0)
	if err != nil {
		return fileIdentity{}, info, err
	}
	defer windows.CloseHandle(h)
	var data windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(h, &data); err != nil {
		return fileIdentity{}, info, err
	}
	ino := (uint64(data.FileIndexHigh) << 32) | uint64(data.FileIndexLow)
	return fileIdentity{dev: uint64(data.VolumeSerialNumber), ino: ino}, info, nil
}
