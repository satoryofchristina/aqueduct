# The catalogue file

Aqueduct keeps a library's catalogue in one file inside the library folder. It belongs to the reader. It opens in any text editor, and it stays readable without Aqueduct, Claude or Notion.

| Name | What it is |
| --- | --- |
| `aqueduct-catalogue.json` | The catalogue. This is the record that counts |
| `aqueduct-catalogue-history` | A folder with a full copy of every saved revision, and each file that a save replaced |

Notion can later show a copy of this file. That is not built. If a copy and the file ever disagree, the file is right.

## Why JSON

The file has to be readable by a person, exact enough for a program to check, and usable without extra software.

| Format | Why it was or was not chosen |
| --- | --- |
| **JSON** (chosen) | Plain text with named entries. An open standard that nearly every tool reads. Go checks it with its own library, so the helper needs nothing added. Two versions can be compared line by line |
| CSV | Opens in a spreadsheet, but one table cannot hold books, editions, files and links without repeating itself. Spreadsheets also rewrite ISBNs and dates |
| SQLite | Strong for large collections, but not readable in a text editor, and it would need added software |
| YAML | Easier to type, but the same text can be read in different ways, and it would need added software |
| Markdown | Pleasant to read, but too loose to check reliably |

The cost is that JSON is fussy to edit by hand. One missing comma stops the file from loading. When that happens, the helper says so, leaves the file as it is and saves nothing. [What happens then](#when-the-catalogue-cannot-be-read)

## What is inside

| Part | What it holds |
| --- | --- |
| `works` | A book in the general sense: title, authors, shelf, subjects |
| `editions` | One published form of it: year, publisher, language, ISBN, series |
| `files` | One file: format, where it is, and whether it could be seen |
| `observations` | The size and date the computer reported for a file. A new one is added when either changes |
| `shelves`, `subjects` | Names, each written once |
| `links` | A connection between two books, with a reason |
| `inventory` | How complete the last look at the folder was |
| `changes` | What this revision changed from the one before it |
| `previous` | The revision before this one, the name of its copy, and a checksum of it |

Every record has an ID that never changes, such as `work_c483b7d3d71d`. Correcting a title does not change the ID, so links and corrections stay attached.

## How sure a detail is

Every detail carries a `status`. A suggestion also carries a `source` and a `reason`.

| Status | Meaning |
| --- | --- |
| `unknown` | There is no value. With `reader` as its source, the reader emptied it on purpose, and a suggestion does not fill it again |
| `suggested` | A proposal. Nobody has checked it |
| `confirmed` | The reader checked it and says it is right |
| `chosen` | The reader wants it this way. It is a preference, not a claim of fact |

Subject labels and links between books use `suggested`, and then `kept`, `rejected` or `revised` once the reader decides. A rejected link stays in the file so that it is not suggested again.

Sources are `file_name`, `folder_name`, `reader`, `web_search`, `claude` and `helper`. When the reader agrees with a suggestion, the original source stays, so it is still clear where the detail came from.

Links are one of `related`, `same_subject`, `continues`, `responds_to`, `same_series` or `translation_of`.

A suggestion never replaces something the reader decided. The helper enforces this, not Claude. A new value for a decided detail is accepted only with `reader` as its source. The helper cannot tell who is really speaking, so every such change is also counted and shown before saving.

## Files that change, move or cannot be found

| `availability` | Meaning |
| --- | --- |
| `available` | It was there at the last look |
| `cloud_only` | It is stored in the cloud and was not downloaded |
| `unavailable` | It could not be seen. The drive may be unplugged. It does not mean deleted |

- A record is never removed because a file cannot be found.
- The same name, size or date does not prove that two files are the same. The helper may say that a missing file is possibly a new one. Only the reader can say that it is.
- Two books with the same title stay two records.

## How a change is saved

1. Claude proposes. The helper works out the exact changes and gives them a one-time code. Nothing is saved.
2. The reader sees the file, the revision and every change, and says yes or no. A long list comes in parts, and the code only comes with the last part. A line that is too long to show stops the preview, because nobody could check it.
3. The helper checks that the catalogue is still the one it compared with. If it has changed, nothing is saved.
4. The earlier version is stored in the history. The new version is written there under a working name, read back and checked.
5. The file in use is moved into the history and compared once more. If another program changed it in the last instant, it is put back and nothing is saved.
6. The new version takes the free place. The computer itself refuses this if a file has appeared there meanwhile. No file in the history is ever replaced either.
7. The saved file is opened again, and the counts come from that.

What is saved is exactly what was shown, so `saved_at` is the moment the change was prepared.

If the program stops partway, the version before is always in the history. Almost always, a whole catalogue is also in place: the old one or the new one. If it stops between steps 5 and 6, there is none in place. The next time Aqueduct is used, it says so and offers to bring the version back. A file ending in `.part` in the history folder is an unfinished copy and is not needed.

A file whose name starts with `replaced-` is the catalogue that was in use before a save. A program that still has it open can go on writing to it, so it is kept apart from the copy of that revision. Normally the two are the same. On Windows, the folder also holds a small empty file called `in-use.lock`, which stays there.

Going back to an earlier revision makes a new revision, so it can be undone too. If the catalogue is gone, going back shows everything in the version that would return.

## When the catalogue cannot be read

A missing comma, an unknown entry or a newer format can make the file unreadable for Aqueduct. Nobody can then say what it holds, so Aqueduct does not replace it, move it or go back to an earlier revision. Saving stops. The reader can:

- look at any earlier revision, which changes nothing, or
- stop and get help with the file.

Aqueduct does not repair the file or pick a revision by itself. Repairing it from within Aqueduct is not built. It would need its own plan, shown in full and approved separately.

## Editing it by hand

The file can be edited in a text editor. The next time Aqueduct is used, it notices, shows what changed and asks. If the reader keeps the edits, they are recorded as the reader's choice.

If an old window is saved over a newer revision, Aqueduct points out the newer one, shows what would be left out, and asks which one to go on from.

- To give an unknown detail a value, also change its `status`, for example to `confirmed`, and add `"source": "reader"`.
- To turn down a link for good, set its `status` to `rejected`. A deleted link may be suggested again.
- To empty a detail for good, remove its `value` and set its `status` to `unknown`.
- IDs, dates and past changes are Aqueduct's own records. Edits to those are not kept.
- Entries the format does not know are refused, not dropped. Keep other notes in another file.

## Before sharing it

Entries marked `local_only` say where files are inside the library folder. Remove them before giving the catalogue to someone else. Reasons and shelf names may also mention folders. The full path of the library on the computer is never stored.

## Known limits

- Records cannot be merged or deleted yet.
- Each revision is a full copy, and none is removed. A book takes about 2 KB, so a library of 5,000 books adds about 10 MB for each revision, and as much again for the file it replaced.
- Drives formatted as FAT or exFAT do not store a time zone. After a clock change or a trip, files on them can look changed when only the date shifted.
- Saving needs a drive that can guard a file against two saves at once. Some network drives cannot. Then nothing is saved, and the helper says why.
- Two computers that change the file at the same time through a sync service can leave two versions. The helper points this out and does not combine them.
- After a save, the helper asks the drive to make it permanent. If the drive reports an error, the helper says so and does not call it saved. Windows and some drives cannot confirm this. Then `drive_confirmed_it_is_permanent` is false in the helper's answer, and it is safest to eject an external drive properly before unplugging it. No test with a real power cut has been done.
- Saving also needs a drive that can name a file and refuse a name that is taken, in one step. Otherwise another program's file could be lost. Macs do not offer this on exFAT drives, a common format for external drives. There, Aqueduct saves nothing and says why. In the automatic checks it worked on FAT32 drives on a Mac, and on both formats on Windows.
- FAT and exFAT also keep no journal, so a power cut during a save can damage more than the file being saved.
- Any difference in size or date counts as a change to a book file, even one of a few milliseconds. Two computers may read dates on the same drive with different precision, so files can look changed after a drive moves between them.
- If a save is cut short after the new file is in place, its spare copy is missing. The helper says so, and until the next save it cannot tell whether the file was edited by hand.
- An accented letter can be stored in two ways that look the same. If a drive moves between computers that use different ways, its accented file names can look missing and new at once. The helper points out the likely match and asks.

## Example

A made-up book, as the helper saves it:

```json
{
  "format": "aqueduct-catalogue",
  "schema_version": 1,
  "about": "This is your library catalogue. It belongs to you and opens in any text editor. Anything marked local_only describes this computer and should not be shared.",
  "library_id": "lib_012fda6b325a",
  "revision": 1,
  "revision_id": "rev_3c497051e425",
  "saved_at": "2026-12-31T17:15:30Z",
  "helper_version": "0.3.0",
  "scope": "8 changes shown before saving",
  "inventory": {
    "checked_at": "2026-12-31T17:15:30Z",
    "complete": true,
    "books_seen": 1,
    "cloud_only": 0,
    "places_not_read": 0,
    "shortcuts_not_followed": 0
  },
  "works": [
    {
      "id": "work_9bb3a4cc33c0",
      "title": {
        "value": "The Made-Up Heron",
        "status": "suggested",
        "source": "file_name",
        "reason": "It is in the file name"
      },
      "authors": {
        "status": "unknown"
      },
      "shelf": {
        "id": "shelf_b2aba18c8928",
        "status": "chosen",
        "source": "reader"
      },
      "subjects": [
        {
          "id": "subj_89ea1c22a34c",
          "status": "kept",
          "source": "file_name",
          "reason": "The word Heron is in the title"
        }
      ]
    }
  ],
  "editions": [
    {
      "id": "ed_0b6c3565ce20",
      "work": {
        "id": "work_9bb3a4cc33c0",
        "status": "suggested",
        "source": "helper",
        "reason": "Proposed together as one book"
      },
      "year": {
        "value": "2009",
        "status": "suggested",
        "source": "file_name",
        "reason": "It is in the file name"
      },
      "publisher": {
        "status": "unknown"
      },
      "language": {
        "status": "unknown"
      },
      "isbn": {
        "status": "unknown"
      },
      "series": {
        "status": "unknown"
      }
    }
  ],
  "files": [
    {
      "id": "file_59f88d914aa9",
      "edition": {
        "id": "ed_0b6c3565ce20",
        "status": "suggested",
        "source": "helper",
        "reason": "Proposed together as one book"
      },
      "format": "epub",
      "availability": "available",
      "local_only": {
        "path": "Birds/Heron, The Made-Up (2009).epub"
      },
      "observations": [
        {
          "id": "obs_f2d6352b4c59",
          "number": 1,
          "bytes": 52000,
          "modified": "2023-11-14T22:13:20Z",
          "first_seen": "2026-12-31T17:15:30Z"
        }
      ]
    }
  ],
  "shelves": [
    {
      "id": "shelf_b2aba18c8928",
      "name": "Birds"
    }
  ],
  "subjects": [
    {
      "id": "subj_89ea1c22a34c",
      "name": "Herons"
    }
  ],
  "links": [],
  "changes": [
    {
      "record": "file_59f88d914aa9",
      "what": "file added",
      "after": "\"Birds/Heron, The Made-Up (2009).epub\" (epub, available, 52000 bytes, dated 2023-11-14T22:13:20Z), for ed_0b6c3565ce20",
      "status": "suggested",
      "source": "helper",
      "reason": "Proposed together as one book",
      "local_only": true
    },
    {
      "record": "shelf_b2aba18c8928",
      "what": "shelf name",
      "after": "Birds"
    },
    {
      "record": "subj_89ea1c22a34c",
      "what": "subject name",
      "after": "Herons"
    },
    {
      "record": "work_9bb3a4cc33c0",
      "what": "title",
      "after": "The Made-Up Heron",
      "status": "suggested",
      "source": "file_name",
      "reason": "It is in the file name"
    },
    {
      "record": "work_9bb3a4cc33c0",
      "what": "shelf",
      "after": "Birds (shelf_b2aba18c8928)",
      "status": "chosen",
      "source": "reader"
    },
    {
      "record": "work_9bb3a4cc33c0",
      "what": "subject subj_89ea1c22a34c",
      "after": "Herons (subj_89ea1c22a34c)",
      "status": "kept",
      "source": "file_name",
      "reason": "The word Heron is in the title"
    },
    {
      "record": "ed_0b6c3565ce20",
      "what": "edition of",
      "after": "The Made-Up Heron (work_9bb3a4cc33c0)",
      "status": "suggested",
      "source": "helper",
      "reason": "Proposed together as one book"
    },
    {
      "record": "ed_0b6c3565ce20",
      "what": "year",
      "after": "2009",
      "status": "suggested",
      "source": "file_name",
      "reason": "It is in the file name"
    }
  ]
}
```
