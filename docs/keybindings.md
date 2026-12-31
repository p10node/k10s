# Keybindings

## Global

| Key                    | Action                                                                                                                        |
|------------------------|-------------------------------------------------------------------------------------------------------------------------------|
| `ctrl+c`               | quit (always)                                                                                                                 |
| `q`                    | quit (when not typing in a search box or prompt)                                                                              |
| `tab` / `shift+tab`    | cycle panes Resources → Main → command box                                                                                    |
| `←` / `→`              | focus resource list (from the main pane) / main pane (from the list)                                                          |
| `enter` / double-click | open the selected item — logs if it has them, else describe. On the Namespaces table it switches namespace and shows its pods |
| `z`                    | zoom / restore main pane                                                                                                      |
| `esc`                  | clear text selection → clear a log search → close text view → restore zoom, in that order                                     |
| `T` / `ctrl+t`         | next / previous theme                                                                                                         |
| `ctrl+p`               | **search everything** — kinds and objects in one box                                                                          |
| `ctrl+s`               | toggle copy mode — drag-select inside any pane without clicking                                                               |
| `/`                    | commands — namespace, context, theme, settings                                                                                |
| `:`                    | narrowing — search, filter, scale                                                                                             |
| `f`                    | find: focus the main table's row-search box, or search the open log viewer                                                    |
| `ctrl+a`               | show AI unavailable notice (disabled in this build)                                                                          |

## Movement

| Key                               | Action                                                  |
|-----------------------------------|---------------------------------------------------------|
| `↑` `↓`                           | move (all panes)                                        |
| `pgup` `pgdn` / `ctrl+b` `ctrl+f` | page                                                    |
| `g` / `G`                         | first / last                                            |
| wheel                             | scrolls the pane under the pointer; a popup takes it while open |

## Copy & select

Click and drag inside any view — resource tables, describe or YAML, logs,
in-panel shell, or the prompt — to select text strictly inside that panel's
inner box and copy on release via the system clipboard and OSC 52. Panel
borders, log line numbers, and bottom status bars are excluded automatically;
press `esc` to clear the highlight.

Press `ctrl+s` or run `/mouse` to toggle copy mode, indicated by `✂` in the
status bar. Copy mode keeps mouse capture active so selection stays confined to
the started pane across all panels including Resources and Actions while
pausing row clicks and action buttons.

## Search

Four different boxes, deliberately distinct:

| Scope                  | How to open                  | What it searches                     |
|------------------------|------------------------------|--------------------------------------|
| Everything             | `ctrl+p`                     | resource kinds + objects (see below) |
| Rows of the open table | `f`, or `:filter <term>`     | every column of every visible row    |
| The open log           | `f`                          | the loaded lines, as shown on screen |
| The resource list      | just type while it's focused | kind name / short name / group       |

**`ctrl+p` scope caveat:** kinds you have already opened are searched by
object name too. Kinds not yet loaded match by *name only* — searching their
objects would mean starting a cluster-wide watch for every kind, which is
what [performance.md](performance.md) exists to avoid. The palette footer
says how many kinds are in that state.

**On Cmd+K:** it cannot be bound. macOS terminals handle Cmd themselves and
never write it to the TTY, and bubbletea has no Super/Cmd key at all — only
Ctrl, Alt and Shift. In iTerm2, WezTerm or Ghostty you can map Cmd+K to
*send* `\x10` (which is ctrl+p); Terminal.app cannot remap it.

## Focus

`tab` cycles **Resources → Main → command box**, and `shift+tab` goes the
other way. The **Actions pane is not in the cycle**: every action already has
a hotkey and a clickable row, so a tab stop there would lead nowhere. While
the main pane is zoomed, `tab` and `shift+tab` step over the resource list
too, since it is off screen, and zooming from the list moves focus to the
main pane.

`left` in the main pane goes straight to the resource list, and `right` or
`enter` there comes back. While the main pane is zoomed, `left` stays put:
the list is off screen. Held down, `left` stops at the list: its repeats do
not fold the group there, a fresh press a moment later does. A held `enter`
or `right` stops at the main pane the same way: its repeats do not open the
selected row.

Clicking a resource row or an action acts on it without moving focus. The
Resources pane scrolls with the wheel **without changing what is selected**
— scrolling is looking, not picking, so the main panel stays where you left
it. The Actions pane does not scroll; it is never taller than its list.

## Resource list (left pane)

`left` from the main pane, or `tab`, focuses it. Any printable key then
filters the list; `↑↓` moves, `enter` or `→` returns to the table, `esc`
clears. The active filter appears in the panel title, with the match counter
in its top-right tag.

`space` folds or unfolds the group under the cursor and `left` folds it;
clicking a `▾`/`▸` header does either. Config, Storage and RBAC start folded.
While a search is running, `space` is a search character and folding is
ignored — see [ui.md](ui.md#folding-groups).

`:search <term>` and `ctrl+p` filter it without focusing, and a resource
command (`:po`, `:deploy`, `:ns` — see [commands.md](commands.md)) jumps
straight to a kind without touching the filter at all.

The wheel scrolls the pane and nothing else: the selection and the main panel
stay put, and `↑`/`↓` in the panel title say which way there is more. Moving
the selection with `↑↓` drags the window along far enough to keep it visible,
group header included.

## Table row search (`f` from the main pane)

Any printable key filters every visible row (all columns, case-insensitive);
`↑`/`↓` move over the filtered set; `backspace` edits; `esc` clears and
exits; `enter` exits keeping the filter. The box only occupies rows while
it's in use.

Shortcuts keep working while typing: `tab` (to the command box),
`shift+tab` (back to the table), `pgup`/`pgdn`, `ctrl+p`, `ctrl+s`. Only bare
letters go into the search text.

## Actions (main or actions pane focused)

The Actions pane lists **only the actions that apply to the selected kind** —
nothing greyed out.

| Key | Action                                      | Kinds                                 |
|-----|---------------------------------------------|---------------------------------------|
| `d` | Describe                                    | all                                   |
| `y` | YAML                                        | all except events                     |
| `l` | Logs (follows live)                         | pods, workloads, jobs                 |
| `s` | Shell — real interactive exec               | pods                                  |
| `S` | Shell (terminal) — **quits k10s** into it   | pods                                  |
| `p` | Port Forward — real, toggles                | pods, services                        |
| `r` | Rollout Restart                             | deployments, statefulsets, daemonsets |
| `c` | Scale — opens `:scale <n>`                  | deployments, statefulsets, replicasets|
| `e` | Edit — `$EDITOR` on live YAML               | most                                  |
| `m` | Top (metrics-server)                        | pods, nodes                           |
| `o` | Cordon / **Uncordon** (label follows state) | nodes                                 |
| `u` | **Drain** — confirm modal, cordons + evicts | nodes                                 |
| `D` | **Delete** — red confirm modal              | most                                  |

Confirm modals: `enter`/`y` confirm · `esc`/`n` cancel.

A kind with no logs falls back to **describe** instead of erroring.

## No cluster

With nothing connected the main panel is the **No cluster** panel and the
action keys above have nothing to act on, so two of them are rebound while it
is on screen:

| Key       | Action                                                    |
|-----------|-----------------------------------------------------------|
| `r`       | retry the connection (instead of Rollout Restart)         |
| `enter`   | same — retry                                              |
| `:ctx`    | pick another kubeconfig context                           |
| `/setup`  | installing kubectl, getting a `~/.kube/config` — links     |
| `/demo`   | try the UI on k10s's sample cluster (labelled `DEMO`)      |

Everything else still works: the sidebar, the prompt, `/help`, the theme
picker. See [cluster-setup.md](cluster-setup.md) and
[ui.md](ui.md#no-cluster).

Applicable command plugins from `~/.config/k10s/plugins.yaml` are listed after the
built-in actions. Their configured shortcut or a click runs them. Built-in
keys win unless the plugin sets `override: true`; see [plugins.md](plugins.md).

## Shell

| Key                       | Action                                                        |
|---------------------------|---------------------------------------------------------------|
| every other key           | goes to the pod (and snaps back to live if scrolled)          |
| `shift+up` / `shift+down` | scroll back / forward one line in the 2000-line scrollback    |
| `shift+home` / `shift+end`| jump to the top of scrollback / back to live                  |
| mouse wheel               | scroll local history, or forward to mouse / alt-screen apps   |
| `ctrl+]`                  | detach and return to the table                                |

The shell renders inside the main panel, so the rest of k10s stays visible.

`S` on the table is the other way in: it **quits k10s** and runs the same
shell in the terminal you started k10s from. Exit the shell to get your
prompt back. Inside the in-panel shell `S` is just a key for the pod.

## Command box

| Key      | Action                                                        |
|----------|---------------------------------------------------------------|
| `ctrl+z` | grow to half the screen / shrink back                         |
| `esc`    | shrink if grown, otherwise leave the prompt                   |
| `↑↓`     | move through the suggestion popup                             |
| `enter`  | run the highlighted command · `tab` completes it instead      |

Typing anything that is not a `/` or `:` command grows the box on its own.

`/` lists the choosers; `:` lists the k9s-style resource commands (`:po`,
`:deploy`, `:svc`, `:ns` …) plus the ones that act on the open view. Full
reference in [commands.md](commands.md), and `:aliases` prints it in-app.

## Log viewer

| Key            | Action                                                   |
|----------------|-----------------------------------------------------------|
| `↑↓` / wheel   | scroll; going up pauses following                        |
| `pgup`/`pgdn`  | page; nearing the top loads older entries                |
| `End` / `G`    | jump to the newest line and resume following             |
| `f`            | find in the loaded log lines; pauses on a match          |
| `n` / `N`      | next / previous match while a search is active           |
| `esc`          | clear the search, or close when there is no search       |

Newest is line `1` at the bottom, numbers count upward, long lines wrap, and
level tokens are coloured. While logs are open, the Actions pane lists
`↑` pause (or `end` follow once paused), `f` find and `esc` close logs (clear
find while a search is on) above the usual actions; clicking one does the same as its key, except that pause
stops in place instead of scrolling a line.

Find searches the loaded lines only, case-insensitively, as they show on
screen. The log keeps following until there is a match to stop at. While the
box has focus, typing edits the query, `↑`/`↓` step between matching lines,
`enter` leaves the search active, and `esc` clears it without closing logs.
`tab`, `shift+tab`, `pgup`/`pgdn`, `end`, `ctrl+p`, `ctrl+s`, `ctrl+z` and
plugin keys keep working. After exit, `n`/`N` step between matches, `f` or a
click on the box reopens it, and `End`/`G` resumes following while keeping the
search active. The box shows the position of the current match, or how many
lines had none.

## Overlays

| Overlay        | Open with       | Keys                                                            |
|----------------|-----------------|-----------------------------------------------------------------|
| Search palette | `ctrl+p`        | `↑↓` move · `enter` open · `esc` close                          |
| Context picker | `:ctx`          | type to filter · `↑↓` · `enter` · `esc`                         |
| Theme picker   | `/theme`        | `↑↓` previews live · `tab` Save · `enter` apply · `esc` cancels |
| Settings       | `/settings`     | `↑↓` · `enter` select/edit or toggle · `←→` toggle · `tab` Save  |
| Update confirm | `/update`       | `enter` install · `esc` cancel                                   |
| Command popup  | type `/` or `:` | `↑↓` move · `enter` **runs it** · `tab` completes               |

## Mouse

Click: resource rows, table rows, every action, `[ zoom ]`/`[ close ]`, the
`ns …` and `theme …` buttons top-right, the `⇧ X.Y.Z` update badge in the
status bar, prompt row, mode tag, suggestion rows, palette and picker rows,
modal buttons, provider radios, the update-check toggle.

Actions light up under the pointer and **flash** when clicked, so a click is
acknowledged even when the action only produces a toast.

Double-clicking a table row opens it, the same as `enter`.

Clicking blank space in the centre pane focuses it. The wheel scrolls
the centre pane.
