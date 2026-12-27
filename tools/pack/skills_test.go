package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// Claude's ordinary tools could change someone's files without the helper's
// checks, so every skill has to switch them off. The disallowed-tools setting
// covers one reply. The hook covers the rest of the conversation.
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
	var shared, sharedLock string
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
		_, lock, ok := strings.Cut(parts[1], "\nhooks:\n")
		if !ok {
			t.Errorf("%s: has no lock for later replies", name)
			continue
		}
		if want := `- matcher: "` + strings.Join(blockedTools, "|") + `"`; !strings.Contains(lock, want) {
			t.Errorf("%s: its lock does not cover every blocked tool", name)
		}
		if !strings.Contains(lock, "onFailure: block") {
			t.Errorf("%s: its lock opens if it fails", name)
		}
		if sharedLock == "" {
			sharedLock = lock
			checkLock(t, lock)
		} else if lock != sharedLock {
			t.Errorf("%s: its lock differs from the other skills", name)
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

// checkLock runs the lock the way Claude would on this computer and makes sure
// the answer is a clear no.
func checkLock(t *testing.T, lock string) {
	t.Helper()
	var command string
	for _, line := range strings.Split(lock, "\n") {
		if line = strings.TrimSpace(line); strings.HasPrefix(line, "echo ") {
			command = line
		}
	}
	if command == "" {
		t.Fatal("the lock has no command")
	}
	shells := [][]string{{"sh", "-c"}}
	if runtime.GOOS == "windows" {
		// Claude uses Git Bash when it is installed and PowerShell when not.
		shells = [][]string{{"powershell", "-NoProfile", "-Command"}}
		gitBash := filepath.Join(os.Getenv("ProgramFiles"), "Git", "bin", "bash.exe")
		if _, err := os.Stat(gitBash); err == nil {
			shells = append(shells, []string{gitBash, "-c"})
		}
	}
	for _, shell := range shells {
		out, err := exec.Command(shell[0], append(shell[1:], command)...).Output()
		if err != nil {
			t.Errorf("%s: the lock failed to run: %v", shell[0], err)
			continue
		}
		var answer struct {
			Output struct {
				Event    string `json:"hookEventName"`
				Decision string `json:"permissionDecision"`
				Reason   string `json:"permissionDecisionReason"`
			} `json:"hookSpecificOutput"`
		}
		if err := json.Unmarshal(out, &answer); err != nil {
			t.Errorf("%s: the lock gave an answer Claude cannot read: %q", shell[0], out)
			continue
		}
		if answer.Output.Event != "PreToolUse" || answer.Output.Decision != "deny" || answer.Output.Reason == "" {
			t.Errorf("%s: the lock did not refuse: %s", shell[0], out)
		}
	}
}
