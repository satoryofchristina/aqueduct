//go:build !darwin && !windows

package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"runtime"
	"syscall"
	"unsafe"
)

// Linux is not a supported system. This file exists so the tests also run on
// Linux build machines.
func driveFacts(folder string) (*driveReport, error) {
	var stat syscall.Statfs_t
	if err := syscall.Statfs(folder, &stat); err != nil {
		return nil, err
	}
	return &driveReport{
		Format:     "unknown",
		TotalBytes: stat.Blocks * uint64(stat.Bsize),
		FreeBytes:  stat.Bavail * uint64(stat.Bsize),
		ReadOnly:   stat.Flags&syscall.MS_RDONLY != 0,
	}, nil
}

func isCloudOnly(fs.FileInfo) bool { return false }

func isLink(info fs.FileInfo) bool { return info.Mode()&fs.ModeSymlink != 0 }

// flushesFolders says whether this system can make a new file name permanent on
// request.
const flushesFolders = true

// lockHistory lets one helper save at a time. The system releases the lock by
// itself if the program stops, so a crash never leaves a catalogue locked.
func lockHistory(root *os.Root) (release func(), err error) {
	folder, err := root.Open(historyFolder)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(folder.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		folder.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, errBusy
		}
		return nil, fmt.Errorf("this drive cannot guard the catalogue against two saves at once, so nothing was saved: %w", err)
	}
	return func() { folder.Close() }, nil
}

// renameNew gives a file a new name only if no file has that name. The system
// checks and renames in one step. A drive that cannot do so gives an error.
func renameNew(root *os.Root, from, to string) error {
	number := map[string]uintptr{"amd64": 316, "arm64": 276}[runtime.GOARCH] // SYS_RENAMEAT2
	if runtime.GOOS != "linux" || number == 0 {
		return errors.ErrUnsupported
	}
	const noReplace = 1 // RENAME_NOREPLACE
	return betweenFolders(root, from, to, func(fromFolder, toFolder *os.File, fromName, toName string) error {
		old, err := syscall.BytePtrFromString(fromName)
		if err != nil {
			return err
		}
		fresh, err := syscall.BytePtrFromString(toName)
		if err != nil {
			return err
		}
		if _, _, failed := syscall.Syscall6(number, fromFolder.Fd(), uintptr(unsafe.Pointer(old)),
			toFolder.Fd(), uintptr(unsafe.Pointer(fresh)), noReplace, 0); failed != 0 {
			return failed
		}
		return nil
	})
}
