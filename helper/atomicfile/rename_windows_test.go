//go:build windows

package atomicfile

import (
	"os"
	"testing"

	"golang.org/x/sys/windows"
)

func TestIsTransientWindowsRenameErr(t *testing.T) {
	for _, errno := range []error{
		windows.ERROR_ACCESS_DENIED,
		windows.ERROR_SHARING_VIOLATION,
		windows.ERROR_LOCK_VIOLATION,
	} {
		wrapped := &os.LinkError{Op: "rename", Old: "a", New: "b", Err: errno}
		if !isTransientWindowsRenameErr(wrapped) {
			t.Errorf("isTransientWindowsRenameErr(%v) = false, want true", errno)
		}
	}
	nonTransient := &os.LinkError{Op: "rename", Old: "a", New: "b", Err: windows.ERROR_FILE_NOT_FOUND}
	if isTransientWindowsRenameErr(nonTransient) {
		t.Error("ERROR_FILE_NOT_FOUND should not be retryable")
	}
}
