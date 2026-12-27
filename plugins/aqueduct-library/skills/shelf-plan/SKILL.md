---
name: shelf-plan
description: Designs a clear folder tree for someone's books and documents and writes it up as a plan to approve. Use when they want to organize, sort or restructure their folders, decide what shelves they need, or tidy a library spread over a computer, drives and cloud folders. Plans only; it does not move files.
disallowed-tools: Bash PowerShell Monitor REPL Read Write Edit NotebookEdit Glob Grep LSP Agent Workflow
hooks:
  PreToolUse:
    - matcher: "Bash|PowerShell|Monitor|REPL|Read|Write|Edit|NotebookEdit|Glob|Grep|LSP|Agent|Workflow"
      hooks:
        - type: command
          onFailure: block
          command: >-
            echo '{"hookSpecificOutput": {"hookEventName": "PreToolUse", "permissionDecision": "deny", "permissionDecisionReason": "Aqueduct is in use in this conversation, so the ordinary file and command tools are switched off. Say that this version cannot do it. For other work, the person can start a new conversation."}}'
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

## Stay inside Aqueduct

- Use only Aqueduct's own tools to look at or change anything on the person's computer. If the tool a step needs is missing or fails, say so and stop that step.
- A yes approves the change that was shown. It does not approve another way of making it. If no Aqueduct tool can do it, say that this version cannot.
- Do not suggest asking Claude to do it without Aqueduct. That would skip the checks that keep their files safe.
- Keep drafts in the conversation. Do not create or save files on their computer.
- Ordinary file and command tools are switched off from the moment this skill is used until this conversation is closed. If the person wants other work done with those tools, suggest a new conversation.
- If they come back to a conversation that was closed, use this skill again before any other tool.
