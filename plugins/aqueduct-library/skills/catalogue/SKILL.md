---
name: catalogue
description: Makes one honest catalogue record for each book, with title, author, year and a label showing how sure each match is. Use when someone wants to catalogue or list their books, sort out messy file names, or decide whether two files are the same book.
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

# Catalogue the books

A file name is a clue, not a fact. Give each book one record that says what is known and how it is known.

## One book, one record

- The same book as an EPUB and a PDF is one record with two formats.
- A different translation gets its own record. So does an edition the person treats as separate.
- Keep titles in their original script.

## What goes in a record

Title, author, year, language, series, publisher, ISBN, formats, shelf, file location, where the details came from, and how sure the match is. Leave out what is not known.

Trust sources in this order:

1. What the person confirms.
2. A matching ISBN.
3. Details stored inside the file, if an Aqueduct tool reports them.
4. The file name.

| Label | When to use it |
| --- | --- |
| Confirmed | The person confirmed it, or an ISBN matches the title |
| Check this | It looks right, but rests on the file name or on details nobody has checked |
| Unknown | The title or author cannot be told |

## Steps

1. Agree on a small batch of up to 25 books. If no Aqueduct tool can list or read them, work from the file names the person pastes.
2. Draft the records as a table.
3. List what needs a look, with the reason and what would settle it.
4. Ask for corrections, then apply the same correction to similar records.
5. Leave the finished table in the conversation, where they can copy it, and offer to continue with `connect`.

## Rules

- Never invent a description, author, year or ISBN. If you recognize a book, you may suggest a detail, but label it "Check this".
- Ask before looking anything up online, and say that titles or ISBNs would be sent.
- When two records may be the same book, show both and ask. Do not merge them yourself.
- Finish with counts: confirmed, check this, unknown.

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
