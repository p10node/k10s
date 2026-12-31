# Plugins

k10s supports the core k9s `plugins.yaml` format: scope a command to one or
more resource views, assign a shortcut, and run it against the selected row.
Applicable plugins appear in the Actions pane and can also be clicked.

## Locations

k10s loads these at startup, in order:

1. `~/.config/k10s/plugins.yaml` (`$XDG_CONFIG_HOME/k10s/` when set)
2. every `.yaml` or `.yml` file recursively under `~/.config/k10s/plugins/`

Files in the directory override an earlier plugin with the same name. Use
`K10S_PLUGINS` and `K10S_PLUGIN_DIR` to override the two locations. When
`K10S_CONFIG` points elsewhere, the default plugin locations move beside that
config file too, which keeps tests and portable installations isolated.

Restart k10s after editing a plugin file. A malformed plugin is skipped and the
status bar reports its filename and validation error; the TUI still starts.

## Example

```yaml
plugins:
  pod-logs:
    shortCut: Ctrl-L
    description: Pod logs via kubectl
    scopes:
      - po
    command: kubectl
    background: false
    args:
      - logs
      - -f
      - $NAME
      - -n
      - $NAMESPACE
      - --context
      - $CONTEXT

  restart-deployment:
    shortCut: Shift-R
    description: Rollout restart
    scopes: [deploy]
    command: kubectl
    confirm: true
    dangerous: true
    args:
      - rollout
      - restart
      - deployment/$NAME
      - -n
      - $NAMESPACE
      - --context
      - $CONTEXT
```

The complete installable example is at `examples/plugins.yaml`.

## Fields

| Field         | Meaning                                                                               |
|---------------|---------------------------------------------------------------------------------------|
| `shortCut`    | k9s notation such as `Ctrl-L`, `Shift-R`, `Alt-X`, or `x`                             |
| `description` | label shown in the Actions pane and confirmation dialog                               |
| `scopes`      | resource aliases such as `po`, `deploy`, `svc`; `all` matches every view              |
| `command`     | executable to run directly                                                            |
| `args`        | argument list, with variables expanded before execution                               |
| `background`  | start detached and return to k10s immediately                                         |
| `confirm`     | show a confirmation dialog before running                                             |
| `dangerous`   | render the plugin and confirmation with danger styling; not a security classification |
| `override`    | let the plugin replace a built-in keybinding                                          |

All external plugins are blocked in `--readonly` mode, including definitions
with `dangerous: false`. External processes do not inherit k10s's read-only
HTTP transport, and no unsafe-plugin opt-in is provided.

Without `override: true`, built-in k10s keys win. For shell syntax, pipes, or
redirection, explicitly run a shell just as in k9s:

```yaml
command: sh
args:
  - -c
  - kubectl get pod "$NAME" -n "$NAMESPACE" -o json | jq .status
```

k10s does not paste values into the script a shell runs with `-c`. When the
command is `sh`, `bash`, `zsh`, `dash` or `ksh`, run directly or through
`env` or `busybox`, the script reads `$NAME`, `$NAMESPACE` and the other
variables from the environment, and `$COL-STATUS` becomes
`${K10S_COL_<hex>}`, so a value is never read as shell syntax. Quote them as
any shell variable: `"$NAME"`, not `'$NAME'`, which the shell leaves as it is.
Options such as `-x` or `-o pipefail` may come before or after `-c`, and `--`
may end them. Arguments after the script, which the shell passes as `$0`,
`$1` and so on, get the values as text. When k10s cannot tell which argument
is the script, for an option it does not read such as bash's `-O`, every
argument reads the values from the environment. `env -S` is not a way to a
shell: it builds a command line of its own from a string and expands
`${VAR}` in it, so k10s fills values into that string as text, as it does
for `python3 -c`.

Foreground commands temporarily leave the alternate screen and inherit the
terminal, so interactive tools such as `fzf` work. Background commands have no
attached terminal or visible output.

## Variables

Arguments support the following k9s-compatible variables:

- `$NAME` — selected object name; with a log, describe or other view of an
  object open, that object's
- `$NAMESPACE` — selected row namespace (including rows in the all-namespaces view)
- `$CONTEXT` — active kube context; `$CLUSTER` — that context's kubeconfig cluster
- `$RESOURCE_NAME` — current k10s resource key, such as `pods`
- `$FILTER` — current table filter
- `$KUBECONFIG`, `$USER`, and `$GROUPS` — active kubeconfig path and context identity
- `$COL-<COLUMN>` — value from a displayed column, for example `$COL-STATUS`
- `$RESOURCE_GROUP`, `$RESOURCE_VERSION`, `$CONTAINER`, and `$POD` — accepted for
  compatibility; currently empty because the table model does not expose them

Unknown variables such as `$HOME` are preserved, so a configured `sh -c`
command can expand them normally.

## Supported file shapes

Like current k9s releases, k10s accepts:

- a complete `plugins:` document;
- a map of plugin names (useful in files under `plugins/`); or
- one plugin snippet, named after its filename.

The newer k9s-only fields `pipes`, `inputs`, and `overwriteOutput` are not yet
implemented. Unknown YAML fields are ignored, but they have no effect in k10s.
