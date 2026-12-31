package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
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

	lockNowOrFail      = 0x1 // LOCKFILE_FAIL_IMMEDIATELY
	lockExclusive      = 0x2 // LOCKFILE_EXCLUSIVE_LOCK
	errorLockViolation = syscall.Errno(33)
	errorIOPending     = syscall.Errno(997)
)

var (
	kernel32             = syscall.NewLazyDLL("kernel32.dll")
	getDiskFreeSpaceEx   = kernel32.NewProc("GetDiskFreeSpaceExW")
	getVolumePathName    = kernel32.NewProc("GetVolumePathNameW")
	getVolumeInformation = kernel32.NewProc("GetVolumeInformationW")
	lockFileEx           = kernel32.NewProc("LockFileEx")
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

// flushesFolders says whether this system can make a new file name permanent on
// request. Windows offers that for the contents of a file only.
const flushesFolders = false

// lockHistory lets one helper save at a time. Windows cannot lock a folder, so
// a small empty file is used and stays there. The system releases the lock by
// itself if the program stops, so a crash never leaves a catalogue locked.
func lockHistory(root *os.Root) (release func(), err error) {
	at := path.Join(historyFolder, "in-use.lock")
	if info, err := root.Lstat(at); err == nil && !isOrdinary(info) {
		return nil, fmt.Errorf("%s is a shortcut or a folder, so nothing was saved", at)
	}
	guard, err := root.OpenFile(at, os.O_RDWR|os.O_CREATE, 0o644)
	if err != nil {
		return nil, err
	}
	var overlapped syscall.Overlapped
	ok, _, callErr := lockFileEx.Call(guard.Fd(), lockExclusive|lockNowOrFail, 0, 1, 0, uintptr(unsafe.Pointer(&overlapped)))
	if ok == 0 {
		guard.Close()
		if errors.Is(callErr, errorLockViolation) || errors.Is(callErr, errorIOPending) {
			return nil, errBusy
		}
		return nil, fmt.Errorf("this drive cannot guard the catalogue against two saves at once, so nothing was saved: %w", callErr)
	}
	return func() { guard.Close() }, nil
}
