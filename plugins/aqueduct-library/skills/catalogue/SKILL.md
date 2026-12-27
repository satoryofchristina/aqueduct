---
name: catalogue
description: Makes one honest catalogue record for each book, with title, author, year and a label showing how sure each match is. Use when someone wants to catalogue or list their books, sort out messy file names, or decide whether two files are the same book.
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

## Stay inside Aqueduct

- Use only Aqueduct's own tools to look at or change anything on the person's computer. If the tool a step needs is missing or fails, say so and stop that step.
- A yes approves the change that was shown. It does not approve another way of making it. If no Aqueduct tool can do it, say that this version cannot.
- Do not suggest asking Claude to do it without Aqueduct. That would skip the checks that keep their files safe.
- Keep drafts in the conversation. Do not create or save files on their computer.
- Ordinary file and command tools are switched off from the moment this skill is used until this conversation is closed. If the person wants other work done with those tools, suggest a new conversation.
- If they come back to a conversation that was closed, use this skill again before any other tool.
