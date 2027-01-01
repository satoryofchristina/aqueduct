package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
)

func tools() []tool {
	return append(lookingTools(), catalogueTools()...)
}

func lookingTools() []tool {
	readOnly := map[string]any{"readOnlyHint": true, "destructiveHint": false, "openWorldHint": false}
	folder := map[string]any{
		"type":                 "object",
		"additionalProperties": false,
		"required":             []string{"folder"},
		"properties": map[string]any{
			"folder": map[string]any{
				"type":        "string",
				"description": "Full path of the folder, for example /Volumes/Books or D:\\Books.",
			},
		},
	}
	return []tool{
		{
			Name:        "check_computer",
			Title:       "Check this computer",
			Description: "Reports the operating system, processor and helper version. Changes nothing.",
			InputSchema: map[string]any{"type": "object", "properties": map[string]any{}, "additionalProperties": false},
			Annotations: readOnly,
			run: func(json.RawMessage) (any, error) {
				return map[string]any{
					"system":         systemName(runtime.GOOS),
					"processor":      runtime.GOARCH,
					"helper_version": version,
					"supported":      runtime.GOOS == "darwin" || runtime.GOOS == "windows",
				}, nil
			},
		},
		{
			Name:        "check_drive",
			Title:       "Check a drive",
			Description: "Reports the format, size, free space and read-only status of the drive holding a folder. Changes nothing.",
			InputSchema: folder,
			Annotations: readOnly,
			run: func(raw json.RawMessage) (any, error) {
				path, err := folderArgument(raw)
				if err != nil {
					return nil, err
				}
				return inspectDrive(path)
			},
		},
		{
			Name:        "scan_folder",
			Title:       "Scan a folder of books",
			Description: "Counts the books in a folder and lists anything that could cause trouble later. Reads names, sizes and dates only. It never opens, moves, renames or deletes a file.",
			InputSchema: folder,
			Annotations: readOnly,
			run: func(raw json.RawMessage) (any, error) {
				path, err := folderArgument(raw)
				if err != nil {
					return nil, err
				}
				return scan(path)
			},
		},
		{
			Name:        "test_drive_write",
			Title:       "Test writing to a drive",
			Description: "Creates one empty test folder inside the folder, then removes it. It cannot delete a file. Ask the user before calling this.",
			InputSchema: folder,
			Annotations: map[string]any{"readOnlyHint": false, "destructiveHint": false, "idempotentHint": true, "openWorldHint": false},
			run: func(raw json.RawMessage) (any, error) {
				path, err := folderArgument(raw)
				if err != nil {
					return nil, err
				}
				return testWrite(path), nil
			},
		},
	}
}

func systemName(goos string) string {
	switch goos {
	case "darwin":
		return "macOS"
	case "windows":
		return "Windows"
	default:
		return goos
	}
}

// folderArgument accepts only a full path to a folder that exists, so a typo
// or a relative path can never point the helper somewhere unexpected.
func folderArgument(raw json.RawMessage) (string, error) {
	var args struct {
		Folder string `json:"folder"`
	}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &args); err != nil {
			return "", errors.New("the folder could not be read from the request")
		}
	}
	if args.Folder == "" {
		return "", errors.New("no folder was given")
	}
	if !filepath.IsAbs(args.Folder) {
		return "", fmt.Errorf("a full folder path is needed, but got %q", args.Folder)
	}
	path := filepath.Clean(args.Folder)
	info, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		return "", fmt.Errorf("%s was not found. If it is on an external drive, check that the drive is connected", path)
	}
	if err != nil {
		return "", fmt.Errorf("%s could not be opened: %w", path, err)
	}
	if !info.IsDir() {
		return "", fmt.Errorf("%s is a file, not a folder", path)
	}
	// A shortcut to a folder is followed once, here, because the scan itself
	// never follows shortcuts.
	if itself, err := os.Lstat(path); err == nil && !itself.IsDir() {
		if target, err := filepath.EvalSymlinks(path); err == nil {
			path = target
		}
	}
	return path, nil
}
