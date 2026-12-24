package main

import (
	"bytes"
	"io"
	"os"
	"strings"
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
	CleanedUp bool   `json:"test_file_removed"`
	Problem   string `json:"problem,omitempty"`
}

// testWrite only ever removes the file it has just created itself.
// os.CreateTemp refuses to reuse a name that already exists.
func testWrite(folder string) *writeReport {
	report := &writeReport{Folder: folder, CleanedUp: true}
	file, err := os.CreateTemp(folder, ".aqueduct-write-test-*")
	if err != nil {
		report.Problem = err.Error()
		return report
	}
	want := []byte("Aqueduct write test. Safe to delete.\n")
	_, err = file.Write(want)
	if err == nil {
		err = file.Sync()
	}
	var got []byte
	if err == nil {
		if _, err = file.Seek(0, io.SeekStart); err == nil {
			got, err = io.ReadAll(file)
		}
	}
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if removeErr := os.Remove(file.Name()); removeErr != nil {
		report.CleanedUp = false
		report.Problem = "the test file could not be removed: " + removeErr.Error()
	}
	if err != nil {
		report.Problem = err.Error()
		return report
	}
	report.CanWrite = bytes.Equal(got, want)
	return report
}
