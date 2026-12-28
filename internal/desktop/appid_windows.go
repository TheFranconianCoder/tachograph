//go:build windows

package desktop

import (
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var procSetCurrentProcessExplicitAppUserModelID = windows.NewLazySystemDLL("shell32.dll").NewProc("SetCurrentProcessExplicitAppUserModelID")

// SetApplicationUserModelID groups the tray and GUI child processes under the
// same Windows taskbar identity so the GUI window uses the pinned icon.
func SetApplicationUserModelID(appID string) {
	ptr, err := syscall.UTF16PtrFromString(appID)
	if err != nil {
		return
	}
	_, _, _ = procSetCurrentProcessExplicitAppUserModelID.Call(uintptr(unsafe.Pointer(ptr)))
}
