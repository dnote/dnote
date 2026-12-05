# Commands

- [add](#dnote-add)
- [view](#dnote-view)
- [edit](#dnote-edit)
- [remove](#dnote-remove)
- [find](#dnote-find)
- [sync](#dnote-sync)
- [login](#dnote-login)
- [logout](#dnote-logout)
- [config](#dnote-config)
- [workspace](#dnote-workspace)
- [Configuration](#configuration)

## dnote add

_alias: a, n, new_

Add a new note to a book.

```bash
# Launch a text editor to add a new note to the specified book.
dnote add linux

# Write a new note with a content to the specified book.
dnote add linux -c "find - recursively walk the directory"

# Pipe content in.
echo "find - recursively walk the directory" | dnote add linux

# Print the added note as JSON
dnote add linux -c "find - recursively walk the directory" --json
```

## dnote view

_alias: v_

- List books or notes.
- View a note detail.

```bash
# List all books.
dnote view

# List all notes in a book.
dnote view golang

# See details of a note
dnote view 12

# View a note or a book by uuid
dnote view 5ab7d8bd-11da-42ed-af75-cf1db8f46f8b

# List the 10 newest notes in a book added or edited since a time
dnote view golang --sort newest --limit 10 --since 2026-01-02T00:00:00Z

# Print books, notes, or a note as JSON
dnote view --json
dnote view golang --json
dnote view 12 --json

# Browse books, notes, and search in a web browser
dnote view --browser
dnote view golang --browser
dnote view 12 --browser
```

`--browser` serves your books, notes, search, and an About page with your
database path, config, and sync status on localhost until you press Ctrl+C. Reload the page to see edits. To link to another note, use its uuid as the link
target, like `[setup notes](5ab7d8bd-11da-42ed-af75-cf1db8f46f8b)`.

## dnote edit

_alias: e_

Edit a note or a book.

```bash
# Launch a text editor to edit a note with the given id.
dnote edit 12

# Edit a note with the given id in the specified book with a content.
dnote edit 12 -c "New Content"

# Add a line to the end of a note.
dnote edit 12 --append -c "Another line"

# Launch a text editor to edit a book name.
dnote edit js

# Edit a book name by using a flag.
dnote edit js -n "javascript"

# Pipe the new note content or book name in.
echo "New Content" | dnote edit 12
echo "javascript" | dnote edit js
echo "Another line" | dnote edit 12 --append

# Print the edited note or book as JSON
dnote edit 12 -c "New Content" --json
dnote edit js -n "javascript" --json
```

## dnote remove

_alias: rm, d_

Remove either a note or a book.

```bash
# Remove a note with an id.
dnote remove 1

# Remove a book with the `book name`.
dnote remove js

# Remove without confirming, and print the removed note or book as JSON
dnote remove 1 -y --json
dnote remove js -y --json
```

## dnote find

_alias: f_

Find notes by keywords. A note must contain every keyword. Keywords also match part of a word, so `book` finds `notebook` and `work` finds `homework`. Notes that match whole words are listed first. A keyword shorter than three characters matches whole words only.

```bash
# find notes by a keyword
dnote find rpoplpush

# find notes by multiple keywords
dnote find "building a heap"

# find notes within a book
dnote find "merge sort" -b algorithm

# find the 5 newest matching notes added or edited since a time
dnote find "merge sort" --sort newest --limit 5 --since 2026-01-02T00:00:00Z

# print matching notes as JSON
dnote find "merge sort" --json
```

`view <book>` and `find` accept these flags:

- `--limit <n>`: list at most n notes.
- `--since <time>`: list notes added or edited since an RFC 3339 time, like `2026-01-02T15:04:05Z`.
- `--sort <order>`: the order of the notes.
  - `view`: `oldest` (default, first added first) or `newest` (last added first).
  - `find`: `relevance` (default, best match first), `newest`, or `oldest`.

### JSON output

`view`, `find`, `add`, `edit`, and `remove` accept `--json` for machine-readable output. Notes always include the full body:

```json
{
  "id": 12,
  "uuid": "5ab7d8bd-11da-42ed-af75-cf1db8f46f8b",
  "book": "golang",
  "body": "full note content",
  "added_on": "2026-11-28T18:41:47.044281Z",
  "edited_on": null
}
```

Books are `{"uuid", "label", "note_count"}`. `--json` combines with the other flags: `dnote view --name-only --json` prints an array of book names, and `dnote view 12 --content-only --json` prints the note body as a JSON string. `find` results add a plain-text `"snippet"` of the match. Lists are always arrays, and an empty result is `[]`.

`add`, `edit`, and `remove` print the note or book they changed: `remove` prints it as it was before removal.

With `--json`, errors are printed to stderr as `{"error": "..."}`.

### Exit codes

- `0` - success
- `1` - error
- `2` - unknown command, or invalid arguments or flags
- `3` - note or book not found

### Non-interactive use

When dnote isn't running in a terminal, it never opens a text editor. `add` and `edit` read piped input instead, and fail with a hint if nothing is piped and no `-c` / `-n` is given. `login` takes the email from `-u` and the password from `--password-stdin`.

`remove` and `sync` can ask for confirmation, for example before `sync` uploads local data to an empty server. Pass `-y` to answer yes to any prompt. Without `-y`, the answer is read from stdin (`echo y | dnote remove 1` works), and the command fails with a hint to pass `-y` if stdin ends without an answer.

Only command output (notes, search results, book lists, JSON) goes to stdout. Messages such as successes, warnings, errors, progress, and prompts go to stderr, so `dnote view --json > notes.json` and similar commands produce clean output.

## dnote sync

_alias: s_

Sync notes with Dnote server.

```bash
dnote sync

# Do a full sync instead of syncing only what changed
dnote sync --full

# Sync without asking for confirmation
dnote sync -y

# Sync every workspace on this device
dnote sync --all
```

`sync` syncs only the current [workspace](#dnote-workspace). `sync --all` syncs each workspace in turn, keeps going after one fails, and exits with `1` if any failed. It can't be used with `--workspace`, `DNOTE_WORKSPACE`, or a token that only works in one workspace.

If a note or book could not be sent, `sync` keeps everything else it synced and exits with `1`. The unsent changes are retried on the next sync. A note whose book no longer exists is never sent: `sync` lists it with its id, and `dnote edit <id> -b <book>` moves it to a book.

## dnote login

Log in to the Dnote server. Without flags, it prompts for your email and password.

```bash
dnote login

# Log in without prompts, reading the password from stdin
printf '%s' "$PASSWORD" | dnote login -u me@example.com --password-stdin
```

`--password-stdin` requires `-u` and reads the password up to the end of stdin, ignoring a trailing newline. `-p` also works, but the password then shows up in your shell history and in the process list, so prefer `--password-stdin`. Without a terminal, `login` doesn't prompt: it fails with a hint if the email or password is missing. A wrong email or password exits with `1`.

All workspaces share one login, so you log in once.

## dnote logout

Log out of Dnote.

## dnote config

Read and change settings.

```bash
# Connect to your own server
dnote config set apiEndpoint https://your.server/api

# Print a setting
dnote config get editor

# Use a workspace by default
dnote config set workspace work
```

`set` checks the value before saving it. An unknown setting or an invalid value exits with `2`.

`config get workspace` prints the current workspace and where it was chosen: `flag`, `env`, `config`, or `default`. `config set workspace` always changes the global config file. It can't be used with `--workspace`, `DNOTE_WORKSPACE`, or a token that only works in one workspace.

## dnote workspace

List, add, and remove workspaces. Each workspace has its own books and notes, and syncs on its own. Every account has a `default` workspace.

```bash
# List the workspaces on this device and on the server
dnote workspace list
dnote workspace list --json

# Add a workspace on this device and on the server
dnote workspace add work

# Remove a workspace from this device, or also from the server
dnote workspace remove work --yes
dnote workspace remove work --yes --server
```

A command runs in the workspace from `--workspace`, then the `DNOTE_WORKSPACE` environment variable, then the `workspace` setting, then `default`. Commands that change notes name the workspace when it isn't `default`, for example `added to tasks (workspace: work)`.

```bash
dnote add tasks -c "first task" --workspace work
DNOTE_WORKSPACE=work dnote view tasks
```

Workspace names use lowercase letters, digits, `-` and `_`, start with a letter, and have at most 64 characters. Using a workspace that doesn't exist on this device is an error. `--dbPath` can't be used with `--workspace` or `DNOTE_WORKSPACE`.

If the server has a workspace with the same name, `workspace add` syncs with it. Syncing a workspace that was removed from the server fails until you remove it from this device.

## Configuration

The CLI reads its settings from a YAML file:

- Linux, macOS, FreeBSD: `$XDG_CONFIG_HOME/dnote/dnoterc`, or `~/.config/dnote/dnoterc` if `XDG_CONFIG_HOME` isn't set.
- Windows: `%USERPROFILE%\.dnote\dnote\dnoterc`.
- If `~/.dnote/dnoterc` exists from an older version, that file is used instead.

```yaml
editor: vim
apiEndpoint: https://your.server/api
enableUpgradeCheck: false
```

- `editor` - command used to write and edit notes.
- `apiEndpoint` - the Dnote server to sync with. Point it at your own server if you self-host.
- `workspace` - the workspace that commands run in. See [workspace](#dnote-workspace).
- `enableUpgradeCheck` - when `true`, `add` and `sync` ask about once every 8 weeks whether to check GitHub for a newer release. Off by default, because the check contacts GitHub. Dnote never asks when it isn't running in a terminal.

Each workspace other than `default` can have its own settings in `workspaces/<name>.yaml` next to `dnoterc`. They override `dnoterc` in that workspace. `dnote config set` in a workspace writes there.
