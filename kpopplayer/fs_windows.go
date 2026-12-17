//go:build windows

package main

import (
	"os"
	"syscall"
	"unsafe"
)

var (
	k32fs          = syscall.NewLazyDLL("kernel32.dll")
	pDiskFree      = k32fs.NewProc("GetDiskFreeSpaceExW")
	pLogicalDrives = k32fs.NewProc("GetLogicalDrives")
	pDriveType     = k32fs.NewProc("GetDriveTypeW")
	pVolInfo       = k32fs.NewProc("GetVolumeInformationW")
)

func diskFree(dir string) uint64 {
	p, err := syscall.UTF16PtrFromString(dir)
	if err != nil {
		return 0
	}
	var free uint64
	if r, _, _ := pDiskFree.Call(uintptr(unsafe.Pointer(p)), uintptr(unsafe.Pointer(&free)), 0, 0); r == 0 {
		return 0
	}
	return free
}

func listDrives() []driveInfo {
	var out []driveInfo
	mask, _, _ := pLogicalDrives.Call()
	for i := 0; i < 26; i++ {
		if mask&(1<<uint(i)) == 0 {
			continue
		}
		root := string(rune('A'+i)) + ":\\"
		p, _ := syscall.UTF16PtrFromString(root)
		t, _, _ := pDriveType.Call(uintptr(unsafe.Pointer(p)))
		kind := map[uintptr]string{2: "usb", 3: "disk", 4: "net"}[t]
		if kind == "" {
			continue
		}
		label := make([]uint16, 128)
		pVolInfo.Call(uintptr(unsafe.Pointer(p)), uintptr(unsafe.Pointer(&label[0])), 128, 0, 0, 0, 0, 0)
		var free, total uint64
		pDiskFree.Call(uintptr(unsafe.Pointer(p)), uintptr(unsafe.Pointer(&free)), uintptr(unsafe.Pointer(&total)), 0)
		name := syscall.UTF16ToString(label)
		if name == "" {
			name = map[string]string{"usb": "이동식 디스크", "disk": "로컬 디스크", "net": "네트워크 드라이브"}[kind]
		}
		out = append(out, driveInfo{Path: root, Name: name + " (" + root[:2] + ")", Kind: kind, Free: free, Total: total})
	}
	return out
}

func isHiddenEntry(fi os.FileInfo) bool {
	if d, ok := fi.Sys().(*syscall.Win32FileAttributeData); ok {
		return d.FileAttributes&(syscall.FILE_ATTRIBUTE_HIDDEN|syscall.FILE_ATTRIBUTE_SYSTEM) != 0
	}
	return false
}
