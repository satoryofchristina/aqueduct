package main

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

type driveReport struct {
	Folder     string   `json:"folder"`
	Format     string   `json:"format"`
	TotalBytes uint64   `json:"total_bytes"`
	FreeBytes  uint64   `json:"free_bytes"`
	ReadOnly   bool     `json:"read_only"`
	Notes      []string `json:"notes,omitempty"`
}

func inspectDrive(folder string) (*driveReport, error) {
	report, err := driveFacts(folder)
	if err != nil {
		return nil, err
	}
	report.Folder = folder
	if report.ReadOnly {
		note := "This computer can read the drive but not change it."
		if strings.EqualFold(report.Format, "ntfs") {
			note += " That is normal on a Mac when a drive was formatted for Windows."
		}
		report.Notes = append(report.Notes, note)
	}
	return report, nil
}

type writeReport struct {
	Folder    string `json:"folder"`
	CanWrite  bool   `json:"can_write"`
	CleanedUp bool   `json:"test_folder_removed"`
	Problem   string `json:"problem,omitempty"`
}

// testWrite creates an empty folder and removes it again.
//
// It never deletes a file. syscall.Rmdir is used instead of os.Remove because
// it refuses anything that is not an empty folder. If another program swaps
// something else into place at the wrong moment, that thing is left alone.
func testWrite(folder string) *writeReport {
	report := &writeReport{Folder: folder}
	probe, err := os.MkdirTemp(folder, ".aqueduct-write-test-*")
	if err != nil {
		report.CleanedUp = true
		report.Problem = err.Error()
		return report
	}
	report.CanWrite = true
	removeProbe(probe, report)
	return report
}

func removeProbe(probe string, report *writeReport) {
	if err := syscall.Rmdir(probe); err != nil {
		report.Problem = "the test folder " + filepath.Base(probe) + " could not be removed: " + err.Error()
		return
	}
	report.CleanedUp = true
}
