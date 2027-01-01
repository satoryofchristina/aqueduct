package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"syscall"
	"unsafe"
)

const (
	mountReadOnly = 0x1        // MNT_RDONLY
	fileDataless  = 0x40000000 // SF_DATALESS: contents are only in the cloud.

	renameAtX       = 488 // SYS_renameatx_np
	renameExclusive = 0x4 // RENAME_EXCL
)

func driveFacts(folder string) (*driveReport, error) {
	var stat syscall.Statfs_t
	if err := syscall.Statfs(folder, &stat); err != nil {
		return nil, err
	}
	format := make([]byte, 0, len(stat.Fstypename))
	for _, c := range stat.Fstypename {
		if c == 0 {
			break
		}
		format = append(format, byte(c))
	}
	return &driveReport{
		Format:     string(format),
		TotalBytes: stat.Blocks * uint64(stat.Bsize),
		FreeBytes:  stat.Bavail * uint64(stat.Bsize),
		ReadOnly:   stat.Flags&mountReadOnly != 0,
	}, nil
}

func isCloudOnly(info fs.FileInfo) bool {
	stat, ok := info.Sys().(*syscall.Stat_t)
	return ok && stat.Flags&fileDataless != 0
}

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
	return betweenFolders(root, from, to, func(fromFolder, toFolder *os.File, fromName, toName string) error {
		old, err := syscall.BytePtrFromString(fromName)
		if err != nil {
			return err
		}
		fresh, err := syscall.BytePtrFromString(toName)
		if err != nil {
			return err
		}
		if _, _, failed := syscall.Syscall6(renameAtX, fromFolder.Fd(), uintptr(unsafe.Pointer(old)),
			toFolder.Fd(), uintptr(unsafe.Pointer(fresh)), renameExclusive, 0); failed != 0 {
			return failed
		}
		return nil
	})
}
