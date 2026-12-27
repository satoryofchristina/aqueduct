---
name: reading-guide
description: Makes a reading guide from books the person already has, with an order and a reason for each choice. Use when someone asks what to read next, wants a reading list, course or collection on a theme, or wants to find the books that speak to a question.
disallowed-tools: Bash PowerShell Monitor REPL Read Write Edit NotebookEdit Glob Grep LSP Agent Workflow
---

# Make a reading guide

A good guide turns a shelf into a path. Build it from what the person already owns.

## Steps

1. Ask for the question behind the theme, how much time they have, and what they have read.
2. Search their Notion library if it is connected. If not, ask them to paste a list of titles.
3. Choose three to seven books. Fewer, well chosen, beats a long list.
4. For each one, say why it is here, what to read it for, and where it sits in the order.
5. Point out where two books disagree. That is often the best place to start.
6. Name the gap: what the collection does not cover. Suggest a kind of book or a title to look for, but not where to download it.
7. Offer to save the guide as a Notion page if Notion is connected. If not, leave it in the conversation, where they can copy it.

## Rules

- Include only books found in their collection. Keep anything else under "Not on the shelves".
- Say what each choice is based on: the catalogue entry, the person's notes, or your general knowledge. Do not imply you have read their copy.
- Do not copy out long passages.

## Stay inside Aqueduct

- Use only Aqueduct's own tools to look at or change anything on the person's computer. If the tool a step needs is missing or fails, say so and stop that step.
- A yes approves the change that was shown. It does not approve another way of making it. If no Aqueduct tool can do it, say that this version cannot.
- Do not suggest asking Claude to do it without Aqueduct. That would skip the checks that keep their files safe.
- Keep drafts in the conversation. Do not create or save files on their computer.
- Ordinary file and command tools are switched off while this skill is in use. That lasts for one reply only. In every later reply about their library, use this skill again before any other tool.
