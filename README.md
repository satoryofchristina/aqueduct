# Aqueduct

**Turn your personal library into a place you can find your way around.**

Aqueduct is being built to turn a personal library into a navigable ecosystem, using Claude and Notion. It starts with the folders you already have, on your computer or synced from the cloud.

The plan is a clear folder tree, where every book has one home, connected to a context graph: a map of how your books, authors, subjects and notes relate, and why. Today, Aqueduct takes inventory of an ebook folder, and Claude helps you draft the shelves, the catalogue and the connections. The catalogue is saved in a file you own. Moving books onto their shelves is the work ahead.

No terminal. Nothing to install beyond the Claude desktop app. No afternoon spent inventing a filing system before you can begin.

> **Development preview.** Aqueduct is ready to try, but has not yet been tested by hand in the Claude desktop app. Today it takes inventory, helps you plan and saves a catalogue; sorting, copying, renaming, and undo come later. To try it, make a copy of one small folder of books and use only that copy.

**Your books stay yours.** Aqueduct never deletes a person's books. This version does not open, move, copy or rename them, and it does not follow shortcuts out of the chosen folder. It does not find or download books, or remove copy protection.

## First, a little reconnaissance

Perhaps your books live in three folders called “Books,” a fourth called “Books New,” and a drive you have been meaning to sort.

Start with a copy of one small folder of books. Keep the originals where they are. Aqueduct can help you answer:

- How many ebook files are here, and in which formats?
- What do the recorded file sizes add up to?
- Are any files empty or stored only in the cloud?
- Are there names or long paths that may cause trouble on Windows?
- Was any part of the folder unavailable to the scan?

The inventory uses names, sizes, and dates. It does not read the pages of your books. A file's extension is a clue about its format, not proof that the book opens correctly.

Cloud folders can be checked today only when they are synced to your computer. Direct connections to cloud storage are later work.

If something cannot be counted, the report should say so. A partial answer should look like a partial answer.

## Start with a copy. We'll bring the guide.

You need:

- A **paid Claude plan** for the desktop app's Code tab.
- A **Mac or Windows computer** with the [Claude desktop app](https://claude.com/download).

The plugin includes its helper for both systems. You do not need to install Go or set up a programming environment.

1. In Claude, open **Plugins** in the sidebar, or **Customize → Plugins** if your sidebar shows Customize.
2. Choose **Add → Add marketplace**.
3. Paste `https://github.com/satoryofchristina/aqueduct`.
4. Add **Aqueduct Library**.
5. In the desktop app's **Code** tab, start a new session and choose your computer under **Local**. Then open the folder menu beside it, choose **Open folder…**, and select your **copied book folder**.
6. Type **`/aqueduct-library:start`**.

Claude will ask which folder to look at. Point it to that same copy.

> These steps describe the intended first-release flow. Installing the plugin through Claude Desktop on Mac and Windows still needs hands-on testing.

## Who does what?

```text
You choose the folder
        ↓
Claude guides the conversation
        ↓
The Aqueduct helper reads the folder's inventory
        ↓
Claude explains the report
```

The helper runs on your computer and has no networking code. Its report goes back to Claude, including examples of file and folder names. Choose a folder whose names you are comfortable including in the conversation.

A separate check can test whether a new folder can be created on the drive. It asks first, then creates and removes an empty test folder. It does not test writing a book, and taking inventory does not need it.

## Claude becomes your librarian

Once Aqueduct has looked at your folder, Claude can help with what comes next. Ask in your own words, or type **`/aqueduct-library:librarian`**.

- **Plan the shelves.** Draft a folder tree where every book has one home.
- **Catalogue the books.** Make one record for each book, marking what is confirmed, what to check and what is unknown. Save it in your library folder.
- **Connect them.** Link books to authors, subjects, notes and each other, with a reason for every link.
- **Look after the library.** Find loose ends, such as likely duplicates or overlapping subjects, and suggest fixes.

The catalogue is one plain file in your library folder. You see every change before it is saved, and every earlier version is kept. It opens in any text editor, with or without Aqueduct. [How the file works](docs/catalogue-format.md).

Everything else is a draft in the conversation. This version cannot carry out a shelf plan on your files, and it does not save to Notion yet.

While Aqueduct is in use, Claude is limited to Aqueduct, reading in Notion, web search and questions to you in that conversation. For other work, start a new one.

> The librarian has been tried only with made-up books. It has not been used on a real library or with a real Notion workspace.

Claude suggests. You decide.

## Notion is the first reading room

Notion is part of Aqueduct's planned library: a place to browse books, authors, subjects and notes together. It will show a copy of your catalogue file, which stays the record that counts. Your own folders remain the foundation, and the folder tree should still be useful without Notion.

Aqueduct also leaves room for other products to connect. Calibre, Obsidian, Readwise and Kindle highlights are early candidates, not built integrations.

## One stretch at a time

1. **Look around.** Understand a folder and see what needs attention.
2. **Try one test folder.** Review a proposed structure, then copy only after approval, with a way to undo.
3. **Organize a whole library.** Expand once the small trial works, keeping one home for each book.
4. **Connect the library.** Build the context graph and a Notion reading room for books, authors, subjects and notes.

The first stretch is in this version. Claude can also help you draft shelves and save a catalogue with its connections, but copying books, undoing changes and a ready-made Notion library are still ahead.

## Why “Aqueduct”?

Roman aqueducts made something valuable easier to carry from one place to another.

Aqueduct borrows that ambition for your digital library: give a growing collection a useful structure, and make the next step easier to find.

## Building with us

Aqueduct is open source. Its first responsibility is to the person's files.

The architecture keeps four jobs distinct:

- **The helper** performs the offline file work.
- **The Claude plugin** explains the choices and guides the person.
- **The packaging tool** puts the right helper inside the plugin.
- **The tests** check the promises on Mac and Windows.

Contributor rules live in [AGENTS.md](AGENTS.md). Every change starts with an issue and gets its own branch and focused pull request. One agent builds; the other reviews. The project owner decides every merge.

For contributors with the project's Go toolchain, run the checks in [AGENTS.md](AGENTS.md):

```sh
gofmt -l .
go vet ./...
go test ./...
go run ./tools/pack
```

These commands check the code and rebuild the bundled helper. They are for development; people using Aqueduct do not need them.

## License

[MIT](LICENSE).
