// Command pack builds the helper for every supported computer and writes the
// single bundle that the plugin ships.
//
//	go run ./tools/pack          build the bundle
//	go run ./tools/pack -check   fail if the committed bundle is out of date
//
// The same source and Go version always give the same bytes, so anyone can
// confirm that the program people download matches the code in this repository.
package main

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

const (
	pluginFile = "plugins/aqueduct-library/.claude-plugin/plugin.json"
	bundleFile = "plugins/aqueduct-library/servers/aqueduct-helper.mcpb"
	macPath    = "server/aqueduct-helper"
	winPath    = "server/aqueduct-helper.exe"
)

func main() {
	check := flag.Bool("check", false, "compare with the committed bundle instead of writing it")
	flag.Parse()
	if err := run(*check); err != nil {
		fmt.Fprintln(os.Stderr, "pack:", err)
		os.Exit(1)
	}
}

func run(check bool) error {
	bundle, err := build()
	if err != nil {
		return err
	}
	if check {
		committed, err := os.ReadFile(bundleFile)
		if err != nil {
			return err
		}
		if !bytes.Equal(committed, bundle) {
			return fmt.Errorf("%s does not match the source; run: go run ./tools/pack", bundleFile)
		}
		fmt.Println("The bundle matches the source.")
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(bundleFile), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(bundleFile, bundle, 0o644); err != nil {
		return err
	}
	fmt.Printf("Wrote %s (%.1f MB).\n", bundleFile, float64(len(bundle))/1e6)
	return nil
}

func build() ([]byte, error) {
	raw, err := os.ReadFile(pluginFile)
	if err != nil {
		return nil, err
	}
	var plugin struct{ Version, Description string }
	if err := json.Unmarshal(raw, &plugin); err != nil {
		return nil, fmt.Errorf("%s: %w", pluginFile, err)
	}

	temp, err := os.MkdirTemp("", "aqueduct-pack-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(temp)

	intel, err := compile(temp, "darwin", "amd64", plugin.Version)
	if err != nil {
		return nil, err
	}
	apple, err := compile(temp, "darwin", "arm64", plugin.Version)
	if err != nil {
		return nil, err
	}
	windows, err := compile(temp, "windows", "amd64", plugin.Version)
	if err != nil {
		return nil, err
	}
	manifest, err := manifest(plugin.Version, plugin.Description)
	if err != nil {
		return nil, err
	}

	var out bytes.Buffer
	archive := zip.NewWriter(&out)
	for _, file := range []struct {
		name string
		mode os.FileMode
		data []byte
	}{
		{"manifest.json", 0o644, manifest},
		{macPath, 0o755, universal(intel, apple)},
		{winPath, 0o755, windows},
	} {
		header := &zip.FileHeader{Name: file.name, Method: zip.Deflate}
		header.SetMode(file.mode)
		header.Modified = time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)
		entry, err := archive.CreateHeader(header)
		if err != nil {
			return nil, err
		}
		if _, err := entry.Write(file.data); err != nil {
			return nil, err
		}
	}
	if err := archive.Close(); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

func compile(dir, system, processor, version string) ([]byte, error) {
	target := filepath.Join(dir, system+"-"+processor)
	command := exec.Command("go", "build", "-trimpath", "-buildvcs=false",
		"-ldflags", "-s -w -buildid= -X main.version="+version, "-o", target, "./helper")
	// The processor settings are fixed so a contributor's own settings cannot
	// change the result.
	command.Env = append(os.Environ(), "CGO_ENABLED=0", "GOOS="+system, "GOARCH="+processor,
		"GOAMD64=v1", "GOARM64=v8.0", "GOFLAGS=", "GOEXPERIMENT=", "GOFIPS140=off")
	if output, err := command.CombinedOutput(); err != nil {
		return nil, fmt.Errorf("building for %s %s: %w\n%s", system, processor, err, output)
	}
	return os.ReadFile(target)
}

// universal joins the Intel and Apple silicon programs into the one file
// format that macOS runs on both.
func universal(intel, apple []byte) []byte {
	const align = 14 // Each part starts on a 16 KB boundary, as Apple silicon needs.
	parts := []struct {
		cpu, subtype uint32
		data         []byte
	}{
		{0x01000007, 3, intel},
		{0x0100000c, 0, apple},
	}
	var out bytes.Buffer
	put := func(values ...uint32) {
		for _, v := range values {
			_ = binary.Write(&out, binary.BigEndian, v)
		}
	}
	roundUp := func(n int) int { return (n + 1<<align - 1) &^ (1<<align - 1) }

	put(0xcafebabe, uint32(len(parts)))
	offset := roundUp(8 + 20*len(parts))
	for _, p := range parts {
		put(p.cpu, p.subtype, uint32(offset), uint32(len(p.data)), align)
		offset = roundUp(offset + len(p.data))
	}
	for _, p := range parts {
		out.Write(make([]byte, roundUp(out.Len())-out.Len()))
		out.Write(p.data)
	}
	return out.Bytes()
}

func manifest(version, description string) ([]byte, error) {
	data, err := json.MarshalIndent(map[string]any{
		"manifest_version": "0.3",
		"name":             "aqueduct-helper",
		"display_name":     "Aqueduct helper",
		"version":          version,
		"description":      description,
		"author":           map[string]any{"name": "Aqueduct contributors"},
		"license":          "MIT",
		"server": map[string]any{
			"type":        "binary",
			"entry_point": macPath,
			"mcp_config": map[string]any{
				"command": "${__dirname}/" + macPath,
				"args":    []string{},
				"platform_overrides": map[string]any{
					"win32": map[string]any{"command": "${__dirname}/" + winPath},
				},
			},
		},
		"compatibility": map[string]any{"platforms": []string{"darwin", "win32"}},
	}, "", "  ")
	return append(data, '\n'), err
}
