//go:build windows

package console

import (
	"runtime"
	"testing"
	"unsafe"
)

func TestWindowsNotifyIconDataStructSize(t *testing.T) {
	if runtime.GOARCH != "amd64" {
		return
	}
	// Official Win32 NOTIFYICONDATAW size on x64 Windows (with guidItem + hBalloonIcon) is 976 bytes.
	if got := unsafe.Sizeof(notifyIconDataW{}); got != 976 {
		t.Fatalf("unsafe.Sizeof(notifyIconDataW) = %d, want 976", got)
	}
}
