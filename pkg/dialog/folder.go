package dialog

import (
	"errors"
	"runtime"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	ole32               = windows.NewLazySystemDLL("ole32.dll")
	procCoInitializeEx  = ole32.NewProc("CoInitializeEx")
	procCoUninitialize  = ole32.NewProc("CoUninitialize")
	procCoCreateInst    = ole32.NewProc("CoCreateInstance")
	procCoTaskMemFree   = ole32.NewProc("CoTaskMemFree")
)

const (
	coinitApartmentThreaded = 0x2
	coinitDisableOLE1DDE    = 0x4
	clsctxInprocServer      = 0x1

	fosPickFolders        = 0x00000020
	fosForceFileSystem    = 0x00000040
	fosPathMustExist      = 0x00000800
	sigdnFileSysPath      = 0x80058000
	errCanceled           = 0x800704C7 // HRESULT_FROM_WIN32(ERROR_CANCELLED)
)

var (
	clsidFileOpenDialog = windows.GUID{
		Data1: 0xDC1C5A9C,
		Data2: 0xE88A,
		Data3: 0x4dde,
		Data4: [8]byte{0xA5, 0xA1, 0x60, 0xF8, 0x2A, 0x20, 0xAE, 0xF7},
	}
	iidIFileOpenDialog = windows.GUID{
		Data1: 0xd57c7288,
		Data2: 0xd4ad,
		Data3: 0x4768,
		Data4: [8]byte{0xbe, 0x02, 0x9d, 0x96, 0x95, 0x32, 0xd9, 0x60},
	}
)

type comObject struct {
	vtbl *uintptr
}

func (o *comObject) method(index uintptr) uintptr {
	return *(*uintptr)(unsafe.Pointer(uintptr(unsafe.Pointer(o.vtbl)) + index*unsafe.Sizeof(uintptr(0))))
}

func (o *comObject) release() {
	if o != nil {
		_, _, _ = syscall.SyscallN(o.method(2), uintptr(unsafe.Pointer(o)))
	}
}

// SelectFolder opens the modern Windows Explorer folder picker (IFileOpenDialog with FOS_PICKFOLDERS),
// matching the native folder selection dialog used by Google Chrome.
func SelectFolder() (string, error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	hr, _, _ := procCoInitializeEx.Call(0, coinitApartmentThreaded|coinitDisableOLE1DDE)
	// S_OK (0) or S_FALSE (1) mean we should call CoUninitialize.
	if hr == 0 || hr == 1 {
		defer procCoUninitialize.Call()
	}

	var fileOpenDlg *comObject
	hr, _, _ = procCoCreateInst.Call(
		uintptr(unsafe.Pointer(&clsidFileOpenDialog)),
		0,
		clsctxInprocServer,
		uintptr(unsafe.Pointer(&iidIFileOpenDialog)),
		uintptr(unsafe.Pointer(&fileOpenDlg)),
	)
	if int32(hr) < 0 || fileOpenDlg == nil {
		return "", errors.New("failed to initialize Windows FileOpenDialog")
	}
	defer fileOpenDlg.release()

	// GetOptions (vtable index 10)
	var options uint32
	hr, _, _ = syscall.SyscallN(fileOpenDlg.method(10), uintptr(unsafe.Pointer(fileOpenDlg)), uintptr(unsafe.Pointer(&options)))
	if int32(hr) >= 0 {
		options |= fosPickFolders | fosForceFileSystem | fosPathMustExist
		// SetOptions (vtable index 9)
		_, _, _ = syscall.SyscallN(fileOpenDlg.method(9), uintptr(unsafe.Pointer(fileOpenDlg)), uintptr(options))
	}

	// SetTitle (vtable index 17)
	title, err := windows.UTF16PtrFromString("Select Folder")
	if err == nil {
		_, _, _ = syscall.SyscallN(fileOpenDlg.method(17), uintptr(unsafe.Pointer(fileOpenDlg)), uintptr(unsafe.Pointer(title)))
	}

	// Show (vtable index 3)
	hr, _, _ = syscall.SyscallN(fileOpenDlg.method(3), uintptr(unsafe.Pointer(fileOpenDlg)), 0)
	if uint32(hr) == errCanceled {
		return "", nil
	}
	if int32(hr) < 0 {
		return "", errors.New("folder dialog failed")
	}

	// GetResult (vtable index 20)
	var shellItem *comObject
	hr, _, _ = syscall.SyscallN(fileOpenDlg.method(20), uintptr(unsafe.Pointer(fileOpenDlg)), uintptr(unsafe.Pointer(&shellItem)))
	if int32(hr) < 0 || shellItem == nil {
		return "", errors.New("failed to retrieve selected folder")
	}
	defer shellItem.release()

	// IShellItem::GetDisplayName (vtable index 5)
	var pszPath *uint16
	hr, _, _ = syscall.SyscallN(
		shellItem.method(5),
		uintptr(unsafe.Pointer(shellItem)),
		uintptr(sigdnFileSysPath),
		uintptr(unsafe.Pointer(&pszPath)),
	)
	if int32(hr) < 0 || pszPath == nil {
		return "", errors.New("failed to read folder path")
	}
	defer procCoTaskMemFree.Call(uintptr(unsafe.Pointer(pszPath)))

	return windows.UTF16PtrToString(pszPath), nil
}
