//go:build !darwin && !windows

package main

import (
	"io/fs"
	"syscall"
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
