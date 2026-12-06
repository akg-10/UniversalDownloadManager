package dialog

import (
	"os/exec"
	"path/filepath"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	dwmapi                  = windows.NewLazySystemDLL("dwmapi.dll")
	procDwmSetWindowAttr    = dwmapi.NewProc("DwmSetWindowAttribute")
	user32                  = windows.NewLazySystemDLL("user32.dll")
	procFindWindowW         = user32.NewProc("FindWindowW")
	procShowWindow          = user32.NewProc("ShowWindow")
	procSetForegroundWindow = user32.NewProc("SetForegroundWindow")
)

const (
	dwmwaUseImmersiveDarkMode = 20
	swRestore                 = 9
)

// EnableDarkTitleBar enables Windows 10/11 dark mode for the native window title bar.
func EnableDarkTitleBar(hwnd uintptr) {
	if hwnd == 0 {
		return
	}
	var dark int32 = 1
	_, _, _ = procDwmSetWindowAttr.Call(
		hwnd,
		dwmwaUseImmersiveDarkMode,
		uintptr(unsafe.Pointer(&dark)),
		unsafe.Sizeof(dark),
	)
}

// AcquireSingleInstance creates a named Windows mutex to ensure only one UDM instance runs.
// If another instance is already running, it brings that window to the foreground and returns false.
func AcquireSingleInstance(windowTitle string) (windows.Handle, bool) {
	name, _ := windows.UTF16PtrFromString("Local\\UniversalDownloadManager_SingleInstance")
	h, err := windows.CreateMutex(nil, false, name)
	if err != nil && err == windows.ERROR_ALREADY_EXISTS {
		if h != 0 {
			_ = windows.CloseHandle(h)
		}
		titlePtr, _ := windows.UTF16PtrFromString(windowTitle)
		hwnd, _, _ := procFindWindowW.Call(0, uintptr(unsafe.Pointer(titlePtr)))
		if hwnd != 0 {
			_, _, _ = procShowWindow.Call(hwnd, swRestore)
			_, _, _ = procSetForegroundWindow.Call(hwnd)
		}
		return 0, false
	}
	return h, true
}

// OpenFolderAndSelect opens Windows Explorer with the given file highlighted, or opens the folder if it is a directory.
func OpenFolderAndSelect(targetPath string) error {
	clean := filepath.Clean(targetPath)
	cmd := exec.Command("explorer.exe", "/select,"+clean)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	return cmd.Start()
}

// OpenFile opens the downloaded file with its default Windows application.
func OpenFile(targetPath string) error {
	clean := filepath.Clean(targetPath)
	cmd := exec.Command("cmd", "/c", "start", "", clean)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	return cmd.Start()
}
