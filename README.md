# Aqueduct

Aqueduct helps people put years of files in order without learning to code. The first tool, **Aqueduct Library**, is for a folder or hard drive full of ebooks. Claude does the talking, and a small program on the computer does the careful work.

> **Early version.** Today it only looks through a book folder and reports what is there. It cannot sort, move, rename or delete a book. It has not yet been tested by people outside the project.

## What is needed

- **A paid Claude plan** (Pro, Max, Team or Enterprise). The free plan will not work, because this tool runs in the Code tab of the Claude desktop app.
- **A Mac or a Windows computer** with the [Claude desktop app](https://claude.com/download).

Nothing else has to be installed.

## How to start

1. In Claude, open **Customize**, then **Plugins**.
2. Choose **Add**, then **Add marketplace**.
3. Paste `https://github.com/satoryofchristina/aqueduct`, then add **Aqueduct Library**.
4. In the Claude desktop app, open the **Code** tab and start a new session that runs on the computer.
5. Type `/aqueduct-library:start`. Claude asks which folder to look at and takes it from there.

A small folder makes a good first try.

## What it does and does not do

| It does | It does not |
| --- | --- |
| Count books by format, and add up their size | Open, move, rename or delete a book |
| Point out empty files, cloud-only files, and names that could cause trouble on Windows | Follow shortcuts out of the chosen folder |
| Say so when part of a folder could not be read | Connect to the internet |
| Create and remove one empty test folder, only after asking | Find or download books, or remove copy protection |

The program on the computer has no networking code. What it reports, including book file names, does go to Claude as part of the conversation.

## What comes next

1. **Look** at a folder and report. *This version.*
2. **Sort one test folder**: suggest a folder tree, show the plan, copy only after approval, and undo on request.
3. **Sort a whole library.**
4. **Match the library with Notion**, using a template with linked books, authors and subjects.

## For contributors

The rules for people and coding agents are in [AGENTS.md](AGENTS.md). With [Go](https://go.dev/dl/) installed:

```bash
go test ./...
```

```bash
go run ./tools/pack
```

The first command runs the tests. The second rebuilds the program that the plugin ships.

## License

[MIT](LICENSE)
