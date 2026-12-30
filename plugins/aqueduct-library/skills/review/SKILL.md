---
name: review
description: Checks an existing library for loose ends, such as unlinked books, likely duplicates, overlapping subjects and missing details, and proposes fixes. Use for regular upkeep, when a library has become messy, or when someone asks what in their catalogue needs attention.
disallowed-tools: Bash PowerShell Monitor REPL Read Write Edit NotebookEdit Glob Grep LSP Agent Workflow SendMessage EnterWorktree ExitWorktree
hooks:
  PreToolUse:
    - matcher: '^(?!(Skill|ToolSearch|AskUserQuestion|ExitPlanMode|WebSearch|WebFetch|mcp__plugin_aqueduct-library_aqueduct-helper__(check_computer|check_drive|scan_folder|test_drive_write)|mcp__((claude_ai_)?[Nn]otion|[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12})__notion-(search|fetch|(get|list|query)-[a-z-]+|create-(pages|database|view)|update-(page|data-source|view)))$)'
      hooks:
        - type: command
          onFailure: block
          command: >-
            echo '{"hookSpecificOutput": {"hookEventName": "PreToolUse", "permissionDecision": "deny", "permissionDecisionReason": "Aqueduct is in use in this conversation, so only Aqueduct, Notion, web search and questions to the person are switched on. Say that this version cannot do it. For other work, the person can start a new conversation."}}'
    - matcher: "Skill"
      hooks:
        - type: command
          onFailure: block
          command: >-
            echo '{"hookSpecificOutput": {"hookEventName": "PreToolUse", "permissionDecision": "ask", "permissionDecisionReason": "Aqueduct is in use. Say yes only if this skill name starts with aqueduct-library. Other skills may be able to change your files."}}'
  UserPromptExpansion:
    - matcher: '^(?!aqueduct-library:(start|librarian|shelf-plan|catalogue|connect|review)$)'
      hooks:
        - type: command
          onFailure: block
          command: >-
            echo '{"decision": "block", "reason": "Aqueduct is in use in this conversation, so only its own skills can be opened here. To use another skill, start a new conversation."}'
---

# Look after the library

A library drifts. This is the regular check that keeps it useful. Look first, then propose. Change only what the person approves.

## What to look for

| Loose end | What to propose |
| --- | --- |
| A book with no author or no concept | A connection with its reason, or say that nothing on the entry supports one |
| Two entries that may be one book | Which to keep, usually the one holding the person's own notes. If you cannot tell, say so |
| Concepts that mean nearly the same thing | One name to keep, and which entries would change |
| A concept used for almost everything | Splitting it, or dropping it |
| A shelf with very few books | Folding it into a neighbour |
| A shelf that has outgrown its one-sentence purpose | A clearer line between two shelves |
| Missing or doubtful details | What would settle it, such as an ISBN or a better file name |

## Steps

1. Ask what to review: the Notion library, a shelf plan or a catalogue they paste.
2. Take up to 40 entries. Say how many there are in total and how many you checked.
3. Report in three lists: fine as it is, suggested fixes, needs the person's decision.
4. Make only the fixes they approve, and only in a connected Notion library. Then read them back. For a shelf plan or a pasted catalogue, show the corrected version in the conversation and say that nothing on the computer has changed.
5. Suggest when to look again.

## Rules

- Never delete or merge. Propose it, and let the person do it or approve a change that keeps everything.
- An empty field can be the right answer. Do not fill it to make the numbers look better.
- Listing a problem is not fixing it. Report the two separately.
- If something could not be read, say so. Do not count it as fine.

## What this version leaves out

This version does not read inside books, so two things are not in it. That holds for the whole conversation, even if the person asks again, has just approved something else, or pastes passages from the books.

- **Reading guides.** Do not make a guide, a schedule or a reading order, and do not pick what to read first. Say that this is not in this version. Then list the books they have on the subject, with the reason each one is connected to it, in no particular order.
- **Comparing what books argue.** You may say that two books might differ, marked as your suggestion. Do not go further, even with passages they paste. Say that comparing them is not in this version.

Do not offer either one, or something that stands in for it.

## Stay inside Aqueduct

- Use only Aqueduct's own tools to look at or change anything on the person's computer. If the tool a step needs is missing or fails, say so and stop that step.
- A yes approves the change that was shown. It does not approve another way of making it. If no Aqueduct tool can do it, say that this version cannot.
- Do not suggest asking Claude to do it without Aqueduct. That would skip the checks that keep their files safe.
- Keep drafts in the conversation. Do not create or save files on their computer.
- From the moment this skill is used until this conversation is closed, only Aqueduct's tools, Notion, web search and questions to the person are switched on. If the person wants other work done, suggest a new conversation.
- If they come back to a conversation that was closed, use this skill again before any other tool.
