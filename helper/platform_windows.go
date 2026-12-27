package main

import (
	"io/fs"
	"syscall"
	"unsafe"
)

const (
	volumeReadOnly     = 0x00080000 // FILE_READ_ONLY_VOLUME
	attrOffline        = 0x00001000
	attrRecallOnOpen   = 0x00040000
	attrRecallOnAccess = 0x00400000
	cloudOnlyMask      = attrOffline | attrRecallOnOpen | attrRecallOnAccess
	volumeBufferLength = 261
)

var (
	kernel32             = syscall.NewLazyDLL("kernel32.dll")
	getDiskFreeSpaceEx   = kernel32.NewProc("GetDiskFreeSpaceExW")
	getVolumePathName    = kernel32.NewProc("GetVolumePathNameW")
	getVolumeInformation = kernel32.NewProc("GetVolumeInformationW")
)

func driveFacts(folder string) (*driveReport, error) {
	path, err := syscall.UTF16PtrFromString(folder)
	if err != nil {
		return nil, err
	}
	root := make([]uint16, len(folder)+volumeBufferLength)
	if ok, _, callErr := getVolumePathName.Call(
		uintptr(unsafe.Pointer(path)),
		uintptr(unsafe.Pointer(&root[0])),
		uintptr(len(root)),
	); ok == 0 {
		return nil, callErr
	}
	report := &driveReport{}
	if ok, _, callErr := getDiskFreeSpaceEx.Call(
		uintptr(unsafe.Pointer(&root[0])),
		uintptr(unsafe.Pointer(&report.FreeBytes)),
		uintptr(unsafe.Pointer(&report.TotalBytes)),
		0,
	); ok == 0 {
		return nil, callErr
	}

	format := make([]uint16, volumeBufferLength)
	var flags uint32
	if ok, _, callErr := getVolumeInformation.Call(
		uintptr(unsafe.Pointer(&root[0])),
		0, 0, 0, 0,
		uintptr(unsafe.Pointer(&flags)),
		uintptr(unsafe.Pointer(&format[0])),
		uintptr(len(format)),
	); ok == 0 {
		return nil, callErr
	}
	report.Format = syscall.UTF16ToString(format)
	report.ReadOnly = flags&volumeReadOnly != 0
	return report, nil
}

func isCloudOnly(info fs.FileInfo) bool {
	data, ok := info.Sys().(*syscall.Win32FileAttributeData)
	return ok && data.FileAttributes&cloudOnlyMask != 0
}

// isLink also covers junctions, which Windows marks as folders but Go reports
// as neither a folder nor a symbolic link.
func isLink(info fs.FileInfo) bool {
	if info.Mode()&fs.ModeSymlink != 0 {
		return true
	}
	data, ok := info.Sys().(*syscall.Win32FileAttributeData)
	return ok && !info.IsDir() && data.FileAttributes&syscall.FILE_ATTRIBUTE_DIRECTORY != 0
}
