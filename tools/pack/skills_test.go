package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
)

// Claude's ordinary tools could change someone's files without the helper's
// checks, so every skill has to switch them off. The disallowed-tools setting
// covers one reply and names the tools known today. The lock covers the rest
// of the conversation and refuses everything that is not in allowedTools, so a
// tool that Claude gains later is refused too.
var blockedTools = []string{
	"Bash", "PowerShell", "Monitor", "REPL", "Read", "Write", "Edit",
	"NotebookEdit", "Glob", "Grep", "LSP", "Agent", "Workflow",
	"SendMessage", "EnterWorktree", "ExitWorktree",
}

// Skill is allowed because Aqueduct's skills hand over to each other. Another
// skill could run with its own file tools, so the lock asks the person first.
var allowedTools = []string{
	"Skill", "ToolSearch", "AskUserQuestion", "ExitPlanMode", "WebSearch",
	"WebFetch", "mcp__.*(aqueduct|[Nn]otion).*",
}

const limitsHeading = "\n## What this version leaves out\n"
const boundaryHeading = "\n## Stay inside Aqueduct\n"

// lockPattern is the whole lock. Only the two messages may vary. The lock is
// compared in full because a change to any line of it, such as running after
// the tool instead of before, can switch it off without an error.
var lockPattern = regexp.MustCompile("^" +
	regexp.QuoteMeta("  PreToolUse:\n    - matcher: '^(?!("+strings.Join(allowedTools, "|")+")$)'\n") +
	lockAnswer("deny") +
	regexp.QuoteMeta("    - matcher: \"Skill\"\n") +
	lockAnswer("ask") + "$")

func lockAnswer(decision string) string {
	return regexp.QuoteMeta("      hooks:\n        - type: command\n          onFailure: block\n          command: >-\n"+
		`            echo '{"hookSpecificOutput": {"hookEventName": "PreToolUse", "permissionDecision": "`+
		decision+`", "permissionDecisionReason": "`) + `[A-Za-z ,.-]+"}}'` + "\n"
}

// checkSkill lists what is wrong with one skill's text.
func checkSkill(text string) []string {
	parts := strings.SplitN(text, "---\n", 3)
	if len(parts) != 3 {
		return []string{"no settings at the top"}
	}
	var problems []string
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
			problems = append(problems, "does not switch off "+tool)
		}
	}
	if !lockPattern.MatchString(lockOf(text)) {
		problems = append(problems, "its lock for later replies is missing or changed")
	}
	if rulesOf(text) == "" {
		problems = append(problems, "does not end with the limits and the rules every skill shares")
	}
	return problems
}

func lockOf(text string) string {
	settings, _, _ := strings.Cut(strings.TrimPrefix(text, "---\n"), "\n---\n")
	_, lock, _ := strings.Cut(settings+"\n", "\nhooks:\n")
	return lock
}

func rulesOf(text string) string {
	_, rules, ok := strings.Cut(text, limitsHeading)
	if !ok || !strings.Contains(rules, boundaryHeading) {
		return ""
	}
	return rules
}

func readSkills(t *testing.T) map[string]string {
	t.Helper()
	files, err := filepath.Glob(filepath.Join("..", "..", "plugins", "*", "skills", "*", "SKILL.md"))
	if err != nil {
		t.Fatal(err)
	}
	if len(files) == 0 {
		t.Fatal("found no skills")
	}
	skills := map[string]string{}
	for _, file := range files {
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		skills[filepath.Base(filepath.Dir(file))] = strings.ReplaceAll(string(data), "\r\n", "\n")
	}
	return skills
}

func TestEverySkillStaysInsideAqueduct(t *testing.T) {
	skills := readSkills(t)
	start, ok := skills["start"]
	if !ok {
		t.Fatal("found no start skill")
	}
	for name, text := range skills {
		for _, problem := range checkSkill(text) {
			t.Errorf("%s: %s", name, problem)
		}
		if lockOf(text) != lockOf(start) {
			t.Errorf("%s: its lock differs from the start skill", name)
		}
		if rulesOf(text) != rulesOf(start) {
			t.Errorf("%s: its shared rules differ from the start skill", name)
		}
	}
	checkLock(t, lockOf(start))
}

// Each of these changes would weaken or switch off a skill's limits.
func TestAWeakenedSkillIsCaught(t *testing.T) {
	good := readSkills(t)["start"]
	if problems := checkSkill(good); len(problems) != 0 {
		t.Fatalf("the unchanged skill has problems: %v", problems)
	}
	for _, change := range []struct{ what, old, new string }{
		{"the lock runs after the tool", "  PreToolUse:", "  PostToolUse:"},
		{"the lock allows", `"permissionDecision": "deny"`, `"permissionDecision": "allow"`},
		{"other skills run without asking", `"permissionDecision": "ask"`, `"permissionDecision": "allow"`},
		{"the lock opens if it fails", "          onFailure: block\n", ""},
		{"the lock lets a file tool through", "(Skill|", "(Skill|Write|"},
		{"the lock is not a command", "- type: command", "- type: prompt"},
		{"the lock is gone", "\nhooks:\n", "\nnotes:\n"},
		{"a tool is left on for the first reply", " EnterWorktree", ""},
		{"the limits are gone", limitsHeading, "\n## Notes\n"},
		{"the rules are gone", boundaryHeading, "\n## Notes\n"},
	} {
		weak := strings.Replace(good, change.old, change.new, 1)
		if weak == good {
			t.Errorf("%s: the change did not apply", change.what)
		} else if len(checkSkill(weak)) == 0 {
			t.Errorf("%s: not caught", change.what)
		}
	}
}

func TestTheLockAllowsOnlyWhatAqueductNeeds(t *testing.T) {
	allowed := regexp.MustCompile("^(" + strings.Join(allowedTools, "|") + ")$")
	for _, tool := range append([]string{
		"CronCreate", "SendUserFile", "TaskCreate", "SkillWriter", "mcp__filesystem__write_file",
	}, blockedTools...) {
		if allowed.MatchString(tool) {
			t.Errorf("the lock lets %s through", tool)
		}
	}
	for _, tool := range []string{
		"mcp__plugin_aqueduct-library_aqueduct__scan_folder", "mcp__Notion__notion-search",
		"mcp__0a1b__notion-update-page", "AskUserQuestion", "WebSearch",
	} {
		if !allowed.MatchString(tool) {
			t.Errorf("the lock refuses %s", tool)
		}
	}
}

// checkLock runs both parts of the lock the way Claude would on this computer
// and makes sure the answers are a clear no and a question to the person.
func checkLock(t *testing.T, lock string) {
	t.Helper()
	var commands []string
	for _, line := range strings.Split(lock, "\n") {
		if line = strings.TrimSpace(line); strings.HasPrefix(line, "echo ") {
			commands = append(commands, line)
		}
	}
	want := []string{"deny", "ask"}
	if len(commands) != len(want) {
		t.Fatalf("the lock has %d commands, not %d", len(commands), len(want))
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
		for i, command := range commands {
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
			if answer.Output.Event != "PreToolUse" || answer.Output.Decision != want[i] || answer.Output.Reason == "" {
				t.Errorf("%s: the lock should answer %s: %s", shell[0], want[i], out)
			}
		}
	}
}
