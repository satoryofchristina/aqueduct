package main

import (
	"archive/zip"
	"bytes"
	"debug/macho"
	"debug/pe"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func bundled(t *testing.T, name string) []byte {
	t.Helper()
	archive, err := zip.OpenReader(filepath.Join("..", "..", bundleFile))
	if err != nil {
		t.Fatal(err)
	}
	defer archive.Close()
	file, err := archive.Open(name)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	data, err := io.ReadAll(file)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestBundleHoldsBothSystems(t *testing.T) {
	mac, err := macho.NewFatFile(bytes.NewReader(bundled(t, macPath)))
	if err != nil {
		t.Fatal(err)
	}
	if len(mac.Arches) != 2 || mac.Arches[0].Cpu != macho.CpuAmd64 || mac.Arches[1].Cpu != macho.CpuArm64 {
		t.Errorf("the Mac program should run on Intel and Apple silicon: %v", mac.Arches)
	}
	if _, err := pe.NewFile(bytes.NewReader(bundled(t, winPath))); err != nil {
		t.Errorf("the Windows program is not valid: %v", err)
	}
}

// This runs the exact program people receive, on a real Mac or Windows
// computer. It is skipped anywhere else.
func TestShippedProgramAnswers(t *testing.T) {
	name := map[string]string{"darwin": macPath, "windows": winPath}[runtime.GOOS]
	if name == "" {
		t.Skip("needs a Mac or Windows computer")
	}
	program := filepath.Join(t.TempDir(), filepath.Base(name))
	if err := os.WriteFile(program, bundled(t, name), 0o755); err != nil {
		t.Fatal(err)
	}
	command := exec.Command(program)
	command.Stdin = strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"check_computer"}}` + "\n")
	output, err := command.Output()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(output), `\"supported\": true`) {
		t.Errorf("unexpected answer: %s", output)
	}
}
