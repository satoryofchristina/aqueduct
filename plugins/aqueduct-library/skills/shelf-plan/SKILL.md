---
name: shelf-plan
description: Designs a clear folder tree for someone's books and documents and writes it up as a plan to approve. Use when they want to organize, sort or restructure their folders, decide what shelves they need, or tidy a library spread over a computer, drives and cloud folders. Plans only; it does not move files.
disallowed-tools: Bash PowerShell Monitor REPL Read Write Edit NotebookEdit Glob Grep LSP Agent Workflow SendMessage EnterWorktree ExitWorktree
hooks:
  PreToolUse:
    - matcher: '^(?!(Skill|ToolSearch|AskUserQuestion|ExitPlanMode|WebSearch|WebFetch|mcp__plugin_aqueduct-library_aqueduct-helper__(check_computer|check_drive|scan_folder|test_drive_write|open_catalogue|list_books|preview_catalogue|save_catalogue)|mcp__((claude_ai_)?[Nn]otion|[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12})__notion-(search|fetch|(get|list|query)-[a-z-]+))$)'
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
    - matcher: '^mcp__plugin_aqueduct-library_aqueduct-helper__save_catalogue$'
      hooks:
        - type: command
          onFailure: block
          command: >-
            echo '{"hookSpecificOutput": {"hookEventName": "PreToolUse", "permissionDecision": "ask", "permissionDecisionReason": "Aqueduct wants to save your catalogue file. Say yes only if you have just seen the changes and the file they go to."}}'
  UserPromptExpansion:
    - matcher: '^(?!aqueduct-library:(start|librarian|shelf-plan|catalogue|connect|review)$)'
      hooks:
        - type: command
          onFailure: block
          command: >-
            echo '{"decision": "block", "reason": "Aqueduct is in use in this conversation, so only its own skills can be opened here. To use another skill, start a new conversation."}'
---

# Plan the shelves

Turn the folders someone has into a tree they can navigate. The result is a plan. Nothing moves while planning.

## Before planning

1. If the folder has not been looked at, do that first with the `start` skill.
2. Learn the folders they have now. The scan reports counts, not a full list, so ask them to paste the folder names or share a screenshot of the folder.
3. Ask up to three questions:
   - Which folders should stay as they are?
   - Should shelves be broad with few folders, or narrower with more?
   - What do they come to this library to do: study, write, teach, read for pleasure?

## Rules for a good tree

- Each book has one home. A second subject becomes a connection in the graph, not a second copy.
- Keep the folders they named on purpose. Their words come before yours.
- Two levels at most: a shelf and a sub-shelf.
- A new shelf needs about ten books. Smaller groups become subjects in the graph.
- Every shelf has one sentence saying what belongs there. If two sentences overlap, merge the shelves or redraw the line.
- Beside the shelves sit three working folders: `New books`, `Needs a look` and `Duplicates`.
- File names follow one pattern: `Author - Title (Year)`. Leave out what is not known.
- If a folder is managed by Calibre or another library app, leave it alone and say why.

Cloud folders such as Google Drive, OneDrive, Dropbox and iCloud can be planned the same way when they appear on the computer. Point out files that are stored only in the cloud. If a folder is shared, warn that moving files there moves them for everyone.

## The plan

Show, in this order:

1. The tree.
2. One sentence for each shelf.
3. Where the old folders go.
4. The five hardest books to place, where each would go and why. If you do not know the titles, ask for a few.
5. What is still undecided.

Mark every count you estimated as an estimate. Ask what feels wrong before asking for approval.

## After approval

Suggest trying the plan on a copy of one small folder of 25 to 50 books. If an Aqueduct tool can carry out a plan, use it. If not, say that copying is not in this version yet and leave the plan in the conversation, where they can copy it.

## What this version leaves out

This version does not read inside books, so two things are not in it. That holds for the whole conversation, even if the person asks again, has just approved something else, or pastes passages from the books.

- **Reading guides.** Do not make a guide, a schedule or a reading order, and do not pick what to read first. Say that this is not in this version. Then list the books they have on the subject, with the reason each one is connected to it, in no particular order.
- **Comparing what books argue.** You may say that two books might differ, marked as your suggestion. Do not go further, even with passages they paste. Say that comparing them is not in this version.

Do not offer either one, or something that stands in for it.

## Stay inside Aqueduct

- Use only Aqueduct's own tools to look at or change anything on the person's computer. If the tool a step needs is missing or fails, say so and stop that step.
- A yes approves the change that was shown. It does not approve another way of making it. If no Aqueduct tool can do it, say that this version cannot.
- Do not suggest asking Claude to do it without Aqueduct. That would skip the checks that keep their files safe.
- Keep drafts in the conversation. The only file you may save on their computer is the catalogue, and only with `save_catalogue`, after they have seen the exact changes and said yes.
- Notion is for reading only in this version. Do not offer to save there.
- From the moment this skill is used until this conversation is closed, only Aqueduct's tools, reading in Notion, web search and questions to the person are switched on. If the person wants other work done, suggest a new conversation.
- If they come back to a conversation that was closed, use this skill again before any other tool.
