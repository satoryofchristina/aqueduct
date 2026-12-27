package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Claude's ordinary tools could change someone's files without the helper's
// checks, so every skill has to switch them off.
var blockedTools = []string{
	"Bash", "PowerShell", "Monitor", "REPL", "Read", "Write", "Edit",
	"NotebookEdit", "Glob", "Grep", "LSP", "Agent", "Workflow",
}

const boundaryHeading = "\n## Stay inside Aqueduct\n"

func TestEverySkillStaysInsideAqueduct(t *testing.T) {
	files, err := filepath.Glob(filepath.Join("..", "..", "plugins", "*", "skills", "*", "SKILL.md"))
	if err != nil {
		t.Fatal(err)
	}
	if len(files) == 0 {
		t.Fatal("found no skills")
	}
	var shared string
	for _, file := range files {
		name := filepath.Base(filepath.Dir(file))
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		text := strings.ReplaceAll(string(data), "\r\n", "\n")
		parts := strings.SplitN(text, "---\n", 3)
		if len(parts) != 3 {
			t.Errorf("%s: no settings at the top", name)
			continue
		}
		blocked := map[string]bool{}
		for _, line := range strings.Split(parts[1], "\n") {
			if list, ok := strings.CutPrefix(line, "disallowed-tools:"); ok {
				for _, tool := range strings.Fields(list) {
					blocked[tool] = true
				}
			}
		}
		for _, tool := range blockedTools {
			if !blocked[tool] {
				t.Errorf("%s: does not switch off %s", name, tool)
			}
		}
		_, rules, ok := strings.Cut(parts[2], boundaryHeading)
		if !ok {
			t.Errorf("%s: has no %q section", name, strings.TrimSpace(boundaryHeading))
			continue
		}
		if shared == "" {
			shared = rules
		} else if rules != shared {
			t.Errorf("%s: its rules differ from the other skills", name)
		}
	}
}
