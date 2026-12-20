//go:build !unix

package migratev2

import (
	"os"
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
	return fileIdentity{
		modNano: fi.ModTime().UnixNano(),
		size:    fi.Size(),
	}
}
