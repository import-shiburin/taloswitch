# taloswitch

Per-shell Talos context and node switching, inspired by
[kubeswitch](https://github.com/danielfoehrkn/kubeswitch).

```
$ tsw            # pick a context (ctrl-x deletes one)
$ tsw prod       # switch this shell to prod
$ tsw -          # back to the previous context
$ tsn            # multi-select which nodes talosctl targets
$ tsn 10.0.0.11  # target one node
$ tsn all        # target every node the context declares
```

`talosctl config context` rewrites `~/.talos/config`, so switching in one
terminal changes every terminal. taloswitch gives each shell its own
talosconfig, context and node list.

## Install

```sh
go build -o ~/.local/bin/taloswitch .
```

```sh
# ~/.zshrc
eval "$(taloswitch init zsh)"

# ~/.bashrc
eval "$(taloswitch init bash)"

# ~/.config/fish/config.fish
taloswitch init fish | source
```

[fzf](https://github.com/junegunn/fzf) is used if available.

## Commands

| Command | |
| --- | --- |
| `tsw [ctx\|-]` | Switch context. Empty opens the picker, `-` goes back, substrings match. `ctrl-x` deletes. |
| `tsn [node...\|all\|-]` | Set target nodes. Empty opens a multi-select, `all` is every node, `-` goes back. Arbitrary addresses work. |
| `taloswitch list` | Contexts with endpoint, node count, cert expiry, source file. |
| `taloswitch status` | This shell's context, nodes, session file, cert. |
| `taloswitch gc` | Remove sessions left by shells that exited without their hook. |
| `taloswitch init <shell>` | Print the shell integration. |

## Config

`~/.talos/config` plus anything in `~/.talos/configs/`, merged, neither
modified. On a name collision the primary keeps the plain name and the other
gets its filename as a prefix: `prod` from `staging.yaml` becomes `staging/prod`.

| Variable | Default |
| --- | --- |
| `TALOSWITCH_PRIMARY` | `~/.talos/config` |
| `TALOSWITCH_CONFIG_DIR` | `~/.talos/configs` |
| `TALOSWITCH_EXTRA_CONFIGS` | `:`-separated extra files |

Sessions live in `$TMPDIR/taloswitch-$UID/`, mode `0600` — they hold client
private keys. The shell's exit hook removes them; every run also reaps sessions
whose PID is gone.

## Deleting a context

`ctrl-x` in the picker (`d <n>` in the numbered prompt) removes the context from
its source file.

## Development

```sh
make build
make test
```

Built against `talos/pkg/machinery` v1.13.8.
