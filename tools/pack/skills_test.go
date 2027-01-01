package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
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
	"WebFetch", helperTools, notionTools,
}

// Connected tools are allowed by their exact names. Any product can use the
// word "notion" or "aqueduct" in a tool's name, so the word proves nothing.
const helperTools = "mcp__plugin_aqueduct-library_aqueduct-helper__" +
	"(check_computer|check_drive|scan_folder|test_drive_write|open_catalogue|list_books|preview_catalogue|save_catalogue)"

// Claude calls the Notion connection "Notion", "claude_ai_Notion" or a long ID,
// depending on where it runs. Only its tools for looking are allowed: the catalogue
// file is the record that counts, and nothing copies it to Notion yet.
const notionTools = "mcp__((claude_ai_)?[Nn]otion|[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12})__" +
	"notion-(search|fetch|(get|list|query)-[a-z-]+)"

// Saving asks the person every time, even if they allowed the tool for good.
const saveMatcher = "^mcp__plugin_aqueduct-library_aqueduct-helper__save_catalogue$"

// The skills a person may open by typing a name while the lock is on. Another
// skill could run with its own file tools, and typing its name skips the
// question that the lock asks when Claude opens a skill.
const ownSkills = "aqueduct-library:(start|librarian|shelf-plan|catalogue|connect|review)"

const limitsHeading = "\n## What this version leaves out\n"
const boundaryHeading = "\n## Stay inside Aqueduct\n"

// lockPattern is the whole lock. Only the two messages may vary. The lock is
// compared in full because a change to any line of it, such as running after
// the tool instead of before, can switch it off without an error.
var lockPattern = regexp.MustCompile("^" +
	regexp.QuoteMeta("  PreToolUse:\n    - matcher: '^(?!("+strings.Join(allowedTools, "|")+")$)'\n") +
	lockAnswer("deny") +
	regexp.QuoteMeta("    - matcher: \"Skill\"\n") +
	lockAnswer("ask") +
	regexp.QuoteMeta("    - matcher: '"+saveMatcher+"'\n") +
	lockAnswer("ask") +
	regexp.QuoteMeta("  UserPromptExpansion:\n    - matcher: '^(?!"+ownSkills+"$)'\n"+lockCommand+
		`            echo '{"decision": "block", "reason": "`) + `[A-Za-z ,.-]+"}'` + "\n$")

const lockCommand = "      hooks:\n        - type: command\n          onFailure: block\n          command: >-\n"

func lockAnswer(decision string) string {
	return regexp.QuoteMeta(lockCommand+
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
		{"saving does not ask", saveMatcher, "^nothing$"},
		{"the lock lets Notion be written to", "(get|list|query)", "(get|list|query|create|update)"},
		{"the lock opens if it fails", "          onFailure: block\n", ""},
		{"the lock lets a file tool through", "(Skill|", "(Skill|Write|"},
		{"a word in a tool's name opens the lock", helperTools, "mcp__.*aqueduct.*"},
		{"typing a skill's name is not checked", "  UserPromptExpansion:", "  UserPromptSubmit:"},
		{"typing a skill's name is allowed", `"decision": "block"`, `"decision": "approve"`},
		{"typing any skill's name is allowed", "'^(?!" + ownSkills, "'^(?!.*"},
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

// A tool the lock does not name would be refused without a clear reason.
func TestTheLockNamesEveryHelperTool(t *testing.T) {
	files, err := filepath.Glob(filepath.Join("..", "..", "helper", "*tools.go"))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, file := range files {
		code, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		for _, found := range regexp.MustCompile(`(?m)^\s+Name:\s+"([a-z_]+)"`).FindAllSubmatch(code, -1) {
			names = append(names, string(found[1]))
		}
	}
	_, list, _ := strings.Cut(strings.TrimSuffix(helperTools, ")"), "(")
	locked := strings.Split(list, "|")
	slices.Sort(names)
	slices.Sort(locked)
	if !slices.Equal(names, locked) {
		t.Errorf("the lock names %v, but the helper has %v", locked, names)
	}
}

func TestTheLockAllowsOnlyWhatAqueductNeeds(t *testing.T) {
	allowed := regexp.MustCompile("^(" + strings.Join(allowedTools, "|") + ")$")
	for _, tool := range append([]string{
		"CronCreate", "SendUserFile", "TaskCreate", "SkillWriter", "mcp__filesystem__write_file",
		"mcp__filesystem__write_notion_export", "mcp__filesystem__aqueduct_archive",
		"mcp__filesystem__notion-update-page", "mcp__aqueduct__write_file",
		"mcp__plugin_aqueduct-library_aqueduct-helper__delete_file",
		"mcp__notion_files__notion-search", "mcp__Notion__notion-delete-pages",
		"mcp__claude_ai_Notion__notion-create-pages", "mcp__Notion__notion-update-page",
		"mcp__0a1b2c3d-0000-4000-8000-0a1b2c3d4e5f__notion-update-data-source",
	}, blockedTools...) {
		if allowed.MatchString(tool) {
			t.Errorf("the lock lets %s through", tool)
		}
	}
	for _, tool := range []string{
		"mcp__plugin_aqueduct-library_aqueduct-helper__check_computer",
		"mcp__plugin_aqueduct-library_aqueduct-helper__check_drive",
		"mcp__plugin_aqueduct-library_aqueduct-helper__scan_folder",
		"mcp__plugin_aqueduct-library_aqueduct-helper__test_drive_write",
		"mcp__plugin_aqueduct-library_aqueduct-helper__open_catalogue",
		"mcp__plugin_aqueduct-library_aqueduct-helper__list_books",
		"mcp__plugin_aqueduct-library_aqueduct-helper__preview_catalogue",
		"mcp__plugin_aqueduct-library_aqueduct-helper__save_catalogue",
		"mcp__Notion__notion-search", "mcp__claude_ai_Notion__notion-fetch",
		"mcp__0a1b2c3d-0000-4000-8000-0a1b2c3d4e5f__notion-get-comments",
		"mcp__notion__notion-query-data-sources", "AskUserQuestion", "WebSearch",
	} {
		if !allowed.MatchString(tool) {
			t.Errorf("the lock refuses %s", tool)
		}
	}
	own := regexp.MustCompile("^" + ownSkills + "$")
	for name := range readSkills(t) {
		if !own.MatchString("aqueduct-library:" + name) {
			t.Errorf("the lock does not let the person open %s", name)
		}
	}
	for _, name := range []string{"start", "other:start", "aqueduct-library:other", "other:aqueduct-library:start"} {
		if own.MatchString(name) {
			t.Errorf("the lock lets the person open %s", name)
		}
	}
}

// checkLock runs each part of the lock the way Claude would on this computer
// and makes sure the answers are no to a tool, a question to the person before
// Claude opens a skill or saves, and no to a skill whose name the person types.
func checkLock(t *testing.T, lock string) {
	t.Helper()
	var commands []string
	for _, line := range strings.Split(lock, "\n") {
		if line = strings.TrimSpace(line); strings.HasPrefix(line, "echo ") {
			commands = append(commands, line)
		}
	}
	want := []string{"deny", "ask", "ask", "block"}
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
				Decision string `json:"decision"`
				Reason   string `json:"reason"`
				Output   struct {
					Event    string `json:"hookEventName"`
					Decision string `json:"permissionDecision"`
					Reason   string `json:"permissionDecisionReason"`
				} `json:"hookSpecificOutput"`
			}
			if err := json.Unmarshal(out, &answer); err != nil {
				t.Errorf("%s: the lock gave an answer Claude cannot read: %q", shell[0], out)
				continue
			}
			if want[i] == "block" {
				if answer.Decision != "block" || answer.Reason == "" {
					t.Errorf("%s: the lock should answer block: %s", shell[0], out)
				}
				continue
			}
			if answer.Output.Event != "PreToolUse" || answer.Output.Decision != want[i] || answer.Output.Reason == "" {
				t.Errorf("%s: the lock should answer %s: %s", shell[0], want[i], out)
			}
		}
	}
}
