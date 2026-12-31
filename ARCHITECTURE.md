# How Aqueduct is built, and why

This page explains the thinking behind Aqueduct in plain English. It is for anyone deciding whether to trust it, use it or help build it. No technical background is needed.

Aqueduct is young. This page describes the whole design, and most of it is not built yet. [What exists today](#what-exists-today) says which parts are.

## The thesis

**A personal library becomes useful when every book has one home and many connections.**

People already build libraries. They do it with folders: *Philosophy*, *To read*, *Books New*, a drive from an old laptop. Those folders hold real decisions about what matters, so Aqueduct starts there and does not ask anyone to begin again.

Folders have one limit. A book can sit in only one place, while its ideas belong in many. A book about attention might sit under *Psychology* and still matter to a shelf on meditation, an essay in progress and three other books that disagree with it.

Aqueduct gives each job to the thing that does it best:

- **The folder tree gives each book one home.** It answers "Where is it?"
- **The context graph holds its connections.** It answers "What does it belong with, and why?"

A **context graph** is a map of how things relate. Each book, author, subject and note is a point on the map. Each line between two points says how they are related and what that is based on. A person can walk it by clicking from one page to the next. Claude can walk it too, which is how it can answer from someone's own library instead of from general knowledge.

## The layers

Each layer rests on the one below it. Take away the top and what is underneath still works.

```mermaid
flowchart BT
    A["<b>1. Folders</b><br/>The person's own files, on a computer,<br/>a drive or a synced cloud folder"]
    B["<b>2. Folder tree</b><br/>Every book has one home"]
    C["<b>3. Catalogue</b><br/>One honest record for each book"]
    D["<b>4. Context graph</b><br/>Books linked to authors, subjects,<br/>notes and each other"]
    E["<b>5. Places to use it</b><br/>Notion first, others later"]
    A --> B --> C --> D --> E
```

| Layer | The question it answers | If it is all someone has |
| --- | --- | --- |
| Folders | What do I own? | Their files, untouched |
| Folder tree | Where is it? | A tidy library that works without Aqueduct |
| Catalogue | What is it, exactly? | A list they can search and sort |
| Context graph | What does it belong with? | A library they can explore by idea |
| Places to use it | Where do I think with it? | A reading room in a tool they already use |

The order matters. A connection is only as good as the record it points to, and a record is only as good as the file it describes.

## Who does what

Four parts share the work. Each has one job, and the lines between them are there for safety.

| Part | Its job | What it must never do |
| --- | --- | --- |
| **The person** | Decides what matters, approves every change | Be asked to use a terminal or build anything |
| **The librarian** (Claude, with Aqueduct's skills) | Asks questions, suggests shelves and connections, explains | Present a guess as a fact, or touch files by any route except the helper |
| **The helper** (a small program on the computer) | Does the exact work: counting, and later copying, checking and undoing | Use the internet, or decide anything |
| **The reading room** (Notion first) | Shows the catalogue and the graph | Become the only copy of the library |

Claude is good at judgment and can be wrong. The helper is exact and has no judgment. Keeping them apart means a mistaken suggestion stays a suggestion until a person agrees to it.

The helper never goes online, but its report goes to Claude, and that includes some file and folder names. Anything saved to Notion is stored by Notion. People should know both before they start.

### The words we use

- A **tool** does one exact thing, such as counting the files in a folder.
- A **skill** is a written method that Claude follows, such as how to plan shelves.
- The **librarian** is the role that brings the skills together and picks the next step.
- A **connection to another product** lets the library appear in something like Notion.
- A **rule** is a promise that holds for all of them. The shared rules are in [AGENTS.md](AGENTS.md).

## The library improves by being used

```mermaid
%%{init: {"flowchart": {"nodeSpacing": 15, "rankSpacing": 22, "padding": 6}}}%%
flowchart LR
    L["Look"] --> S["Shelve"] --> K["Catalogue"] --> N["Connect"] --> U["Use"] --> R["Review"]
    R -. "what was missing" .-> L
```

The dotted line is the important one. When someone asks their library a question and the answer is thin, that shows what is missing: a book with no subject, two subjects that mean the same thing, a shelf that has outgrown its name. Review turns those gaps into suggestions, and the person chooses which to accept.

Without that return path, a library is tidy for a month.

## Trust is given one step at a time

Two questions are easy to mix up, so Aqueduct keeps them apart:

- **Does it work?** Has this part been built, tested and seen working on a real computer?
- **What is it allowed to do?** Even a part that works well may act only as far as the person has agreed.

| Level | What happens | Where it applies |
| --- | --- | --- |
| **Look** | Reads and reports. Changes nothing | Taking stock of a folder |
| **Suggest** | Shows a plan or a draft | Shelves, records, connections, reviews |
| **Act after a yes** | Makes the change the person saw and approved | Saving the catalogue. Later, copying files and writing to Notion |
| **Act alone** | Makes changes without asking | Not part of Aqueduct |

A part may not act on files until it has been tested on both Mac and Windows. Working well does not move it up a level. Only the person can do that.

## Principles

1. **Begin with what people have.** Their folders and their names for things come first. A new structure has to earn its place.
2. **No book is ever lost.** Aqueduct does not delete anyone's files. Any change needs an approved plan, a check that every file arrived whole, and a way back.
3. **Say how you know.** Every detail carries a label: confirmed, check this, or unknown. A file name is a clue, not proof.
4. **Every connection needs a reason.** It might be words in the description, or something the person said. An idea from Claude is welcome as long as it is marked as one.
5. **An empty space is honest.** A missing author is better than an invented one.
6. **Good sense is not the same as evidence.** A neat explanation can still be wrong. When two sources disagree, show both.
7. **The library belongs to the person.** It should stay readable if they stop using Aqueduct, Claude or Notion.
8. **Ask for little.** A few good questions, small batches, and only the decisions that matter.

## Where the truth lives

Once a library exists in several places, something has to win when they disagree.

| Kind of information | The copy that counts |
| --- | --- |
| The book itself | The file in the person's folder |
| Where the book lives | The folder tree |
| Title, author, year and other details | The catalogue, including the person's corrections |
| Subjects and connections | The context graph |
| Notes and thoughts | Wherever the person wrote them. Aqueduct never writes over them |

Book files stay in the person's folders. Only the records about them may be copied to Notion.

**Where the catalogue and graph are kept:** in a plain, open file inside the person's own library, described in [the catalogue file](docs/catalogue-format.md). Notion may show a copy later, and the file wins if they disagree. That way no single product holds the only version. It also has a cost: edits made in Notion would have to find their way back, and that needs careful design before anyone builds it.

## Local folders and cloud folders

A folder tree can span a computer, an external drive and cloud storage.

- **Today**, Aqueduct can look at any folder that appears on the computer. That includes Google Drive, OneDrive, Dropbox and iCloud folders that are set to sync. Files kept only in the cloud are counted and pointed out, not downloaded.
- **Later**, it may connect to cloud storage directly. That would send requests over the internet, so it would be a separate part that the person turns on. The helper stays offline.

## Making room for other products

Notion is the first reading room, not the only one. Someone might prefer to read in Calibre, write in Obsidian, or collect highlights in Readwise.

Each product connects to the catalogue and the graph, never to another product. That keeps every connection separate: adding one does not disturb the rest, and removing one loses nothing.

A new connection has to answer five questions before it is built:

1. What does it read, and what does it change?
2. What leaves the person's computer, and do they know?
3. If it disagrees with the catalogue, which one wins?
4. Can it be run twice without making doubles?
5. What is left if the person turns it off?

Calibre, Obsidian, Readwise and Kindle highlights are the first candidates. None is built.

## What exists today

| Part | State |
| --- | --- |
| Looking at a folder and reporting what is there | Built. Automatic tests pass on Mac and Windows. Not yet installed by anyone through the Claude desktop app |
| The librarian skills: shelves, catalogue, connections, review | Built. Automatic tests check their safety limits on Mac and Windows. Tried in live conversations with made-up books. Not yet used on a real library, with a real Notion workspace or in the Claude desktop app |
| Copying files into a new folder tree, with checks and undo | Planned |
| Reading titles and authors from inside the files | Planned |
| A ready-made Notion library | Planned |
| An open file holding the catalogue and graph | Built. Tried only with made-up books. Not yet used on a real library or in the Claude desktop app |
| Direct cloud connections, and products besides Notion | Later |

"Built" means the tests pass. "Working" is a word we save for something a person has used on their own computer.

## Changing this page

This page is a set of decisions, so it changes the way decisions do: through a pull request that says what changed and why, approved by the project owner. When something is built, its line in the table above changes in the same pull request.
