# godoist

godoist is a terminal program for [Todoist](https://todoist.com) in Go. It has a text user interface and a command-line interface (CLI) for scripts.

> This software was developed with the assistance of a LLM.

![godoist: the sidebar, a notebook with sections and sub-notes, and the reader with a markdown note](docs/screenshot.png)

*godoist showing the notebook view with a markdown note*

## Features

- Todoist project colors, and 20 color themes with a live preview. You can add your own themes as files, and a desktop tool like Noctalia can keep them in sync.
- Quick add with Todoist natural-language parsing (dates, `#project`, `/section`, `@label`, `p1`–`p4`), in a dialog with a name and a description. Edit reads `#project`, `/section`, `@label`, and `p1`–`p4`.
- A date dialog with a text field, a month calendar, and a time field. Recurring tasks can move one occurrence.
- Multi-select with bulk actions.
- Markdown everywhere. Descriptions, comments, and notes show formatted headings, lists, checkboxes, links, tables, and code with syntax colors. One editor with a live preview edits them all, with format keys, autosave, find and replace, text selection, and the system clipboard. Checkboxes toggle with a key or a click.
- Notebook view: a project becomes a notebook of markdown notes with sub-notes, a reader, and an inline editor.
- Links in task names are clickable, and `o` opens them in the browser.
- Todoist filter queries and a find in the current view.
- Mouse support: click, double-click, right-click menus, drag to move, drag to select text, and the wheel.
- A local cache: the program starts at once and syncs in the background. Offline, task changes wait in a queue and go to Todoist later.
- CLI commands with aligned columns, TSV, or JSON output.

See the [changelog](CHANGELOG.md) for more details.

## Requirements

- Go 1.27 or later, only to build from the source. Release binaries do not need Go. See [Download and install](https://go.dev/doc/install).
- A Todoist account and its API token.
- A terminal with true color and (optional) mouse support. Most modern terminals have both.

## Installation

### Install a release binary

Each [release](https://github.com/biomassa/godoist/releases) has binaries for Linux and macOS (amd64 and arm64). You do not need Go for them.

The install script downloads the latest release for your system, checks its SHA256 digest, and installs `godoist` in `~/.local/bin`:

```sh
curl -fsSL https://raw.githubusercontent.com/biomassa/godoist/main/install.sh | bash
```

To install in a different directory, set `INSTALL_DIR`:

```sh
curl -fsSL https://raw.githubusercontent.com/biomassa/godoist/main/install.sh | INSTALL_DIR=/usr/local/bin bash
```

If you prefer to read the script before you run it, download it, read it, and run it:

```sh
curl -fsSLO https://raw.githubusercontent.com/biomassa/godoist/main/install.sh
less install.sh
bash install.sh
```

To install without the script, download the archive for your system, then extract `godoist` to a directory in your `PATH`:

```sh
tar -xzf godoist_1.2.1_linux_amd64.tar.gz
install godoist_1.2.1_linux_amd64/godoist ~/.local/bin/
```

On macOS, a binary that you download with a browser can get a quarantine flag. If macOS refuses to start it, remove the flag with `xattr -d com.apple.quarantine ~/.local/bin/godoist`.

### Install with Go

To install the latest release with Go:

```sh
go install -trimpath -ldflags="-s -w" github.com/biomassa/godoist/cmd/godoist@latest
```

The flags remove the debug data, as in the release binaries. The program is then about 7 MB smaller, and it works the same.

Examine the version with `go version`. Some distributions have a Go version that is older than 1.27. Go 1.21 or later can download the necessary version itself. If `go install` fails because the version is too old, add `GOTOOLCHAIN=go1.27.1` before the command:

```sh
GOTOOLCHAIN=go1.27.1 go install -trimpath -ldflags="-s -w" github.com/biomassa/godoist/cmd/godoist@latest
```

Go puts the binary in `$(go env GOPATH)/bin`, usually `~/go/bin`. Make sure that this directory is in your `PATH`:

```sh
echo 'export PATH="$PATH:$(go env GOPATH)/bin"' >> ~/.profile
```

To build from the source:

```sh
git clone https://github.com/biomassa/godoist.git
cd godoist
go build -trimpath -ldflags="-s -w" -o godoist ./cmd/godoist
```

## Configuration

godoist needs your Todoist API token. Get it in Todoist: **Settings → Integrations → Developer**.

Give the token to godoist in one of these two ways:

1. Set the environment variable:

   ```sh
   export TODOIST_TOKEN=your-token
   ```

2. Save the token in the config file:

   ```sh
   godoist login
   ```

   This command asks for the token, makes sure that it works, and writes it to `~/.config/godoist/config.toml` with owner-only permissions.

The environment variable has priority over the config file.

godoist writes these files:

| File | Content |
|---|---|
| `~/.config/godoist/config.toml` | The API token (after `godoist login`), the theme that you keep in the theme picker, and the width of the task list. Add `animations = false` to stop the completion animation. |
| `~/.cache/godoist/sync.json` | The local copy of your account (owner-only permissions). |
| `~/.cache/godoist/queue-*.json` | The task changes that wait for the network (owner-only permissions). |
| `~/.local/state/godoist/state.toml` | The expanded tasks of each overview. |

godoist reads your own themes from `~/.config/godoist/themes/` (see [Theme files](#theme-files)).

## TUI

Start the TUI:

```sh
godoist
```

Push `?` to see all keys. `j` / `k`, `ctrl+d` / `ctrl+u`, `g` / `G`, and the mouse wheel scroll the help, and `esc`, `?`, or `q` close it. The first bottom line shows the keys for the pane that has the focus. You can click a key there to run it. The second bottom line shows the last operation and the sync state.

### Main keys

| Key | Action |
|---|---|
| `tab`, `h` / `l` | Go to the next or previous pane. |
| `j` / `k`, `gg` / `G` | Move down or up, go to the top or the bottom. `ctrl+d` / `ctrl+u` move half a page. In the sidebar, `pgup` / `pgdown` also go to the top or the bottom. |
| `enter` | Open the project, or open the details. |
| `gt` / `gu` / `gi` | Go to Today, Upcoming, or the Inbox. After `g`, a key that is not a jump key works as usual. If the second key does not come in half a second, a box shows the jump keys. |
| `gp` or `ctrl+k` | Go to a view, a project, or a label of the sidebar: type to filter the list, `enter` opens it. Projects under a collapsed project are not in the list. |
| `a` | Add a task. The dialog has a name, which Todoist parses, and a description. |
| `u` | Undo the last change: a completion, a priority, a date, a move with `m` or the mouse, or labels. A moved task goes back to its project, section, or parent task, at the end. Changes that `e` makes from the name (`p1`, `#project`, `@label`), the order keys (`[`, `]`, `>`, `<`), and moving a note under another note have no undo. `ctrl+z` does the same. |
| `x` or `space` | Complete the task. The name flies to **✓ Completed** in the sidebar. A recurring task blinks in its place. `u` (or `ctrl+z`) undoes the last completion of a one-time task, and the name flies back to its project. A sub-task of an open task stays under its task, struck through. `x` on it reopens it. |
| `e` | Edit the name and the description. `#project`, `/section`, `@label`, and `p1`–`p4` in the name change only those fields. Dates in the name are not read: use `t`. |
| `E` | Edit the description in the [markdown editor](#markdown-editor). |
| `t` | Open the date dialog. |
| `p` | Postpone a task: to today (`t`), by 1, 2, or 3 days, a week, or to a date from the date dialog (**Custom...**). The time stays. An overdue task or a task without a date counts from today. A recurring task moves only this date and keeps its repeat. |
| `y` | Copy to the system clipboard: in the task list, the name of the task or note. In the details pane, the selected comment, or the description when no comment is selected. |
| `o` | Open the first link of the task in the browser: a link of the name, or else a link of the description. |
| `O` / `Y` | Open the task in the Todoist web app, or copy its link. |
| `D` | Duplicate the task: the name, description, project, section, parent task, priority, labels, and date. Its sub-tasks and comments do not come along. |
| `1`–`4` | Set the priority. |
| `@` | Select labels. |
| `m` | Move the task to a project or a section. |
| `c` | Add a comment in the [markdown editor](#markdown-editor). godoist adds the comment when you close the editor. |
| `A` | Add a sub-task to the task under the cursor. The dialog has a name and a description. |
| `>` / `<` | Indent the task under the task above it, or outdent it one level. |
| `[` / `]` | Move a task without a due date up or down. At the edge of a section, the task goes into the next section. A sub-task moves with or without a date. |
| `z` | Collapse or expand the sub-tasks. On a section header, collapse or expand the section. |
| `s` / `S` | Select the task, or select all tasks from the last selected task to the cursor. `ctrl+a` selects all tasks that the view shows (not those in a collapsed section or under a collapsed task), and again selects none. |
| `Delete` / `Backspace` | Delete the task. godoist asks first, and `enter` deletes. The task goes away at once, but godoist sends the delete to Todoist only after 10 seconds: `u` in that time brings it back. Quitting sends waiting deletes at once. If godoist is killed or its terminal closes in the 10 seconds, the delete does not go, and the item stays in Todoist. Sections, projects, and comments delete the same way. For a recurring task, the dialog can also skip only the current date: the task moves to its next date and keeps its repeat, and Todoist records no completion. In the details pane, a selected comment is deleted instead (`d` also works there). |
| `v` | Change the project between task view and notebook view. |
| `/` | Find in the current view. |
| `f` | Run a Todoist filter query. Plain words search the task names. |
| `esc` | Clear the find or the filter. |
| `{` / `}` | Make the task list narrower or wider, and the details pane wider or narrower (only when the details pane is next to the list). godoist keeps the width. |
| `r` | Sync now. |
| `q` | Quit. godoist waits until Todoist has all changes. |

### Themes

Push `T` to open the theme picker at the right of the screen. When you move through the list with `↑` / `↓`, the whole screen shows the highlighted theme with your data. `enter` keeps the theme and saves it in `~/.config/godoist/config.toml` for the next start. `esc` goes back to the theme that you had.

The first theme, `todoist`, uses the colors of the Todoist app and the background of your terminal. The other themes set the terminal background while godoist runs: catppuccin-mocha, catppuccin-latte, catppuccin-frappe, catppuccin-macchiato, nord, dracula, gruvbox-dark, gruvbox-light, tokyo-night, tokyo-night-day, rose-pine, rose-pine-moon, rose-pine-dawn, one-dark, magenta-geode, coral-sunset, lavender-fields-forever, vt100, and vt52. In each theme, overdue tasks and p1 use the error color of the theme, and tasks for today use its green. Project colors stay the Todoist colors, adjusted so that you can read them. The markdown colors also follow the theme: the headings use the accent of the theme (strongest for level 1, fainter for lower levels), and links, code, and code blocks use its colors.

To use a theme for one run only, start godoist with `--theme NAME`. The theme palettes come from [tideui](https://github.com/allisonhere/tideui) by Allie Bayless (MIT license).

#### Theme files

You can add your own themes. Each file `~/.config/godoist/themes/NAME.toml` is the theme `NAME`. It shows at the end of the theme picker, and `--theme NAME` works too. A theme file has these colors, as `#RRGGBB`:

```toml
background = "#1e1e2e" # required
foreground = "#cdd6f4" # required: text
accent     = "#89b4fa" # required: focused borders, headings, the cursor in the theme picker
border     = "#6c7086" # unfocused borders
selection  = "#89b4fa" # the selected row, mixed with the background
success    = "#a6e3a1" # today and completed tasks
dimmed     = "#585b70" # secondary text
error      = "#f38ba8" # overdue tasks, p1, errors
```

For an example, copy [docs/themes/everforest-dark.toml](docs/themes/everforest-dark.toml) to `~/.config/godoist/themes/`.

godoist makes the colors that you leave out from the other colors. Like the built-in themes, it moves colors that are too dark or too light so that you can read them. The name of a theme file can't be the name of a built-in theme. godoist reads the theme files when it starts. If a file has an error, the status line shows it.

To read the theme files again while godoist runs, send it `SIGUSR2`, for example with `pkill -USR2 -x godoist`. godoist then shows the new colors of the theme in use, finds the files that you added, and goes back to your theme if its file was missing or broken at the start. A file with an error keeps the colors it had. So a program that makes color schemes from your wallpaper or your desktop can write the file from a template, send the signal after it, and godoist follows it.

For example, for [Noctalia](https://noctalia.dev), copy [docs/themes/noctalia.toml](docs/themes/noctalia.toml) to `~/.config/noctalia/templates/godoist.toml` and add a user template to the Noctalia config:

```toml
[theme.templates.user.godoist]
input_path  = "templates/godoist.toml"
output_path = "~/.config/godoist/themes/noctalia.toml"
post_hook   = "pkill -USR2 -x godoist || true"
```

Then run `noctalia msg templates-apply` once, and select `noctalia` with `T`.

### Task order in a project

In a project, the tasks of each section go in this order:

1. Tasks due today or earlier, the closest to now first: today, then yesterday, then older dates.
2. Tasks due in the future, the nearest date first.
3. Tasks without a due date, in the manual order.

Tasks on the same day go by time. Sub-tasks stay in the manual order under their parent. Notebook view sorts the notes with the same rules.

### Task dialog

The `a`, `e`, and `A` keys open a dialog with two fields: the name and the description. The dialog uses 2/3 of the terminal height. A long description scrolls.

The description field is a [markdown editor](#markdown-editor) with a live preview. While the name has the keys, all lines of the description show formatted. In the description, the line with the cursor shows its source. The editing keys, the format keys, selection, the clipboard, and undo work as in the markdown editor. Find and replace (`ctrl+f`) and the external editor (`ctrl+e`) are not in the dialog. A click puts the cursor at the clicked character, and a drag selects text.

| Key | Action |
|---|---|
| `tab` / `shift+tab` | Go to the other field. A click on a field also goes to it. |
| `enter` | In the name: save. In the description: start a new line. In a list, the new line starts a new item. |
| `ctrl+enter` or `ctrl+s` | Save from the two fields. For `ctrl+enter`, the terminal must send it as a separate key (for example kitty, WezTerm, foot, or Ghostty). macOS Terminal sends it as `enter`, so use `ctrl+s` there. |
| `esc` | Close the dialog without a save. |

In the name, `#`, `@`, and `/` open a list of your projects, labels, and sections. The list shows the names that contain the typed text. The names that start with it come first. `up` and `down` choose a name. `tab` or `enter` puts the name and a space in the text, and `esc` closes the list. A section also adds its `#project`, unless the name has it already. For a new label, the list has a `+ create` row: it creates the label in Todoist. The sub-task dialog lists only labels.

In an add, Todoist parses the name as in quick add. In an edit, godoist reads `#project`, `/section`, `@label`, and `p1`–`p4` in the name, but no dates. godoist saves the description as typed. In notebook view, the dialog has only the name.

### Markdown

godoist shows markdown in descriptions and comments in the details pane, and in notes in the notebook reader:

- Headings use the theme accent. Levels 1 and 2 have a bar to the full width, and levels 3 and 4 a short bar. Levels 5 and 6 have accent text and no bar. The bar of level 1 is the strongest, and its text is in the middle.
- **Bold**, *italic*, `code`, and ~~strike~~ show without their marks, also inside each other.
- Lists show with `•`, and task lists with `☐` / `☑` checkboxes.
- Links show as their text, as terminal hyperlinks.
- Fenced code shows with syntax colors. Quotes also show formatted.
- Tables (GitHub Flavored Markdown) show with lines between the columns. A wide table wraps the text of its widest columns.
- Body text starts one cell to the right of the heading bars, in line with the heading text.

A description, a comment, or a note can have checkboxes (`- [ ] item`). When the details pane has the focus, `tab` and `shift+tab` move between the checkboxes. `space` or a click changes a checkbox and saves it. With no checkbox selected, `space` selects the first checkbox. `x` completes the task.

### Markdown editor

Notes, descriptions (`E`), and comments (`c`, and `e` on a selected comment) use one markdown editor. It opens in the details pane.

- **Live preview.** Each line shows formatted markdown, as the reader does, except the line with the cursor, which shows its source. A fenced code block or a table shows as source while the cursor is in it. While the find box is open, all lines show as source.
- **Autosave.** The editor saves a note, a description, or a changed comment by itself one second after you stop typing. It adds a new comment when you close the editor, and it does not save an empty comment. The pane title shows `saved`, `saving…`, or `unsaved`.
- **Close.** `esc`, `ctrl+enter`, or `ctrl+s` saves and closes the editor. `ctrl+e` opens the text in `$VISUAL` or `$EDITOR`, and the text comes back into the editor.
- **Format keys.** `ctrl+b` bold, `ctrl+i` italic, `ctrl+k` link, `ctrl+t` checkbox. `enter` on a list item starts the next item, and `enter` on an empty item ends the list.
- **Move and undo.** `alt+←` / `alt+→` move word by word, `alt+backspace` deletes a word, and `ctrl+z` / `ctrl+y` undo and redo.
- **Discard.** `esc` saves and closes. `ctrl+q` closes and drops the changes. If autosave already saved them, the old text goes back to Todoist.
- **Selection.** `shift` with the arrows, `home`, or `end` selects text. `alt+shift+←` / `alt+shift+→` (or `ctrl+shift`) select word by word, and `ctrl+a` selects all. A mouse drag also selects (`shift`+drag stays the terminal selection). Typed text, `enter`, `backspace`, `delete`, or a paste replaces the selection.
- **Clipboard.** `ctrl+c` copies and `ctrl+x` cuts to the system clipboard, and `ctrl+v` pastes from it. The terminal sends the clipboard (OSC 52), so kitty can ask you to allow the paste the first time. All text fields have the same keys, and `ctrl+z` / `ctrl+y` undo and redo in them. In the find box, `ctrl+g` selects all, because `ctrl+a` replaces all.
- **Find and replace.** `ctrl+f` opens a find box at the top of the editor, with a replace field and the option **match case**. The box highlights all matches. `enter` goes to the next match and `shift+enter` to the previous match. `ctrl+r` replaces the current match and `ctrl+a` replaces all matches. They use the replace field as it is. Thus an empty field removes the matches (for example, all `**`). `tab` moves between the fields, `space` changes **match case**, and `esc` closes the box.

### Notebook view

Push `v` in a project to show it as a notebook. The list shows the note titles with previews. The right pane shows the note under the cursor as formatted markdown. godoist writes the line `godoist:notes` at the end of the project description in Todoist. Thus the notebook view is the same on all your computers. Todoist shows this line in the project description. Push `v` again to go back to the task view and remove the line.

To edit a note, push `enter` in the reader, push `E`, or double-click the text. The [markdown editor](#markdown-editor) opens in the same pane. `a` adds a note with the title as typed.

A note can have sub-notes, and a sub-note can have its own sub-notes. In the list, sub-notes show under their note with tree lines. A note with sub-notes has `▾`, or `▸` and the number of hidden sub-notes when it is folded.

| Key | Action |
|---|---|
| `A` | Add a sub-note under the note at the cursor, or under the note in the reader. The title is saved as typed. |
| `>` / `<` | Nest the note under the note above it / move it one level up. |
| `[` / `]` | Move the note up or down among the notes at its level. |
| `z` | Fold or unfold the sub-notes. A click on `▾` / `▸` does the same. Todoist keeps the state. |
| `m` | Move the note under another note, to the top level, or to another project or section. |

The sub-notes move with their note. Drag a note onto another note to nest it. Drop it at the left edge of a row to put it at the top level. The right-click menu has the same actions. Delete on a note with sub-notes says how many sub-notes Todoist deletes with it.

The reader of a sub-note shows the path of notes above it. Click a part of the path to open that note. Below the text of a note, the reader lists its sub-notes. `tab` selects a sub-note (after the checkboxes), and `enter` or a click opens it.

### Date dialog

The `t` key opens a dialog with three parts: a text field, a month calendar, and a time field.

1. Type a date in the text field, for example `fri 9am` or `every mon`. Type `no date` to remove the date. The first key you type replaces the old date. To edit the old date, push an arrow key first.
2. Push `tab` to go to the calendar, or push `enter` to save the text. Todoist parses the text when godoist saves it.
3. In the calendar, use the arrow keys, `PgUp` / `PgDn`, `Home`, or the quick picks `1`–`5`.
4. Push `enter`. godoist saves the input that you changed last.

For a recurring task, a date from the calendar asks a question:

- `o` moves only this occurrence. The repeat stays.
- `w` moves the repeat to the new day, for example from every Thursday to every Wednesday, from that date. `w` shows only for a repeat on one weekday or on one day of the month.
- `r` makes the task a one-time task on the date. The repeat stops.

To give a task a new repeat, you can also type it, for example `every wed`, and push `enter`.

### Projects

These keys work in the sidebar, with the cursor on a project:

| Key | Action |
|---|---|
| `A` | Add a project. Type the name, then select a color. The color picker can make the new project a sub-project of the project under the cursor. |
| `e` | Rename the project. |
| `C` | Change the color. |
| `*` | Add the project to Favorites, or remove it. |
| `[` / `]` | Move the project up or down among its siblings. |
| `>` / `<` | Make the project a sub-project of the project above it, or move it one level up. |
| `m` | Move the project under another project, or to the top level. |
| `z` | Collapse or expand the sub-projects. |
| `Delete` / `Backspace` | Delete or archive the project. A dialog asks which. `u` undoes a delete for 10 seconds. |

You can also drag a project onto another project to make it a sub-project, or onto **My Projects** to make it a top-level project. A project moves with its sub-projects. You cannot change the Inbox. The Todoist free plan limits the number of projects. If Todoist refuses a new project, godoist shows the message from Todoist.

### Multi-select

Push `s` to select a task, or `S` to select a range. `ctrl`+click and `shift`+click also select. The title shows the number of selected tasks. With tasks selected, these keys act on all of them: `x`, `t`, `p`, `1`–`4`, `m`, `@`, and `Delete`. The selection stays after a change, so you can do more changes. `esc` clears the selection. One `u` opens again all one-time tasks of a bulk completion.

In the label picker for several tasks, `[x]` shows a label that all tasks have, `[~]` a label that some tasks have, and `[ ]` a label that no task has. `space` changes the state. godoist changes only the labels that you changed.

### Labels

The **Labels** group in the sidebar shows your labels. Select a label to see its tasks, grouped by project and section, as in **All tasks**. These keys work with the cursor on a label:

| Key | Action |
|---|---|
| `A` | Add a label. |
| `e` | Rename the label. Its tasks get the new name. |
| `C` | Change the color. |
| `*` | Mark the label as a favorite, or remove the mark. |
| `[` / `]` | Move the label up or down. |
| `Delete` / `Backspace` | Delete the label. The label goes away from its tasks, and the tasks stay. |

### Completed

The **Completed** item shows the tasks that you completed in the last 30 days, grouped by project. Push `x` to open a task again. Its name flies to its project in the sidebar.

### Sub-tasks in Today, Upcoming, All tasks, labels, and filters

These views show sub-tasks under their parent tasks. At first, a task with sub-tasks shows collapsed. Push `z`, or click `▸`, to expand it. If only a sub-task belongs to the view (for example, only the sub-task is due today), the parent comes into the view, gray and expanded. A parent shows one time, in the group of its earliest date. Each view keeps its own expanded tasks in `~/.local/state/godoist/state.toml`.

### All tasks

The **All tasks** item shows all tasks, grouped by project and then by section. In each project, the tasks without a section come first, then each section in its order, under an indented header. In each group, the tasks with a due date come first, in the order of a project (see [Task order in a project](#task-order-in-a-project)). In this view, `[` and `]` move only tasks without a due date.

### Confirmations

A deletion opens a dialog with buttons. The action button is selected when the dialog opens. Use the arrow keys, `tab`, or `h` / `l` to select a button, then push `enter`. You can also push the key of a button, or click it. `esc` closes the dialog.

### Sections

These keys work in a project:

| Key | Action |
|---|---|
| `A` | Add a section after the section under the cursor (on a section header). |
| `N` | Add a section after the section under the cursor, also on a task. Use it for the first section of a project. |
| `e` | Rename the section under the cursor. |
| `[` / `]` | Move the section up or down. |
| `z` | Collapse or expand the section. |
| `Delete` / `Backspace` | Delete the section and its tasks. godoist asks first. |

### Mouse

- Click to select. Click the `○` circle to complete a task.
- Double-click a task to edit it.
- Links in task names are terminal hyperlinks. Open them with the link key of your terminal, for example `ctrl+shift+click` in kitty or `cmd+click` on macOS.
- Right-click a task, a section header, a sidebar project, or a label to open a menu.
- Click a `▾` or `▸` marker to collapse or expand.
- `ctrl`+click selects a task, and `shift`+click selects a range.
- Drag a task to a sidebar project or a section header to move it.
- In a text field or the markdown editor, click to put the cursor, and drag to select text.
- Double-click a comment in the details pane to edit it.
- Drag the border between the task list and the details pane to change their widths.
- Use the wheel to scroll.

To select text in the terminal, hold `Shift` while you drag.

## CLI

Use the CLI in scripts. On a terminal, the output has aligned columns. In a pipe, the output is TSV. Add `--json` to get JSON.

| Command | Action |
|---|---|
| `godoist ls` | List the active tasks. |
| `godoist ls -p <project>` | List the tasks of one project. |
| `godoist ls -f "<filter>"` | List the tasks that match a Todoist filter. |
| `godoist add "<text>"` | Add a task with natural-language parsing. In a terminal, it prints the name, project, due date, and task ID. In a pipe, it prints only the task ID. |
| `godoist add -p <project> "<text>"` | Add a task to a project. |
| `godoist done <id>...` | Complete tasks. |
| `godoist reopen <id>...` | Open completed tasks again. |
| `godoist rm <id>...` | Delete tasks. |
| `godoist projects` | List the projects. |
| `godoist login` | Save the API token. |
| `godoist version` | Print the version (also `godoist --version`). |

Examples:

```sh
godoist ls -f "today | overdue"
godoist add "Buy cables tomorrow 10am #work p2 @errand"
godoist ls -f "today" --json | jq -r '.[].content'
godoist ls -p work | cut -f1 | xargs godoist done
```

## Sync

godoist keeps a local copy of your account and uses the Todoist Sync API. It syncs:

- when it starts,
- after each change,
- every 60 seconds,
- when the terminal gets the focus,
- when you push `r`.

Each change goes to Todoist at once. Moves are different: `[` `]` `>` `<`, `m`, drags, and `u` of a move wait half a second for the next move, and two seconds at most. Thus a quick row of moves goes to Todoist as one change.

### Offline

If the computer is offline, godoist starts with the local copy, and the bottom line shows `offline`. Task changes go into a queue on your computer, and the list shows them at once:

- Add, complete, reopen, edit the name or the description, date, priority, move, labels, order, sub-tasks, comments, and delete.
- Todoist parses dates, `#project`, and `@label` in a new task and a typed date when the network is back. Until then, the task shows `⏳`.
- The bottom line shows `offline · 3 changes waiting`.

At the next sync with network, godoist sends the queue to Todoist in order. If Todoist refuses a change (for example, because another device deleted the task), the status line shows it. Project, section, and label changes need the network: offline, they show `offline · try again later`. If changes wait when you quit, godoist asks first. The queue stays on disk, and godoist sends it at the next start.

The CLI does not use the queue: offline, its commands fail.

## Versions

godoist uses [Semantic Versioning](https://semver.org). Before version 1.0.0, a minor version (0.2.0) can change keys, commands, and file formats. [CHANGELOG.md](CHANGELOG.md) lists the changes of each version. `godoist --version` and the help screen (`?`) show the version.

## License

[MIT](LICENSE)

## Disclaimer

godoist comes "as is", without a warranty of any kind (see the [MIT license](LICENSE)). The author is not liable for any loss of data or other damage that godoist causes, directly or indirectly. This includes the tasks, notes, comments, projects, labels, and settings in your Todoist account. Keep a backup of the data that is important to you.
