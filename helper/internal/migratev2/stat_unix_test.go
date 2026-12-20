//go:build unix

package migratev2

import (
	"os"
	"syscall"
	"testing"
)

type fileIdentity struct {
	ino     uint64
	modNano int64
	size    int64
}

func statIdentity(t *testing.T, path string) fileIdentity {
	t.Helper()
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat %s: %v", path, err)
	}
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok {
		t.Fatalf("stat %s: unexpected sys type %T", path, fi.Sys())
	}
	return fileIdentity{
		ino:     st.Ino,
		modNano: fi.ModTime().UnixNano(),
		size:    fi.Size(),
	}
}
