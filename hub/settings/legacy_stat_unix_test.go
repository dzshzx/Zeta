//go:build !windows

package settings

import (
	"os"
	"syscall"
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
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return fileIdentity{}, info, nil
	}
	return fileIdentity{dev: uint64(st.Dev), ino: uint64(st.Ino)}, info, nil
}
