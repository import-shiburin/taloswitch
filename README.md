# taloswitch

Per-shell Talos context and node switching, inspired by
[kubeswitch](https://github.com/danielfoehrkn/kubeswitch).

```
$ tsw            # pick a context, with a live preview pane
$ tsw prod       # switch this shell to prod
$ tsw -          # back to the previous context
$ tsn            # multi-select which nodes talosctl targets
$ tsn 10.0.0.11  # target one node
$ tsn all        # target every node the context declares
```

`talosctl config context` rewrites `~/.talos/config`, so a switch in one terminal
hits every terminal, and it covers contexts only while almost every `talosctl`
command takes `-n`. taloswitch leaves `~/.talos/config` alone and gives each shell
its own talosconfig, with its own context and node selection.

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

The shell functions are required: only the calling shell can change its own
`TALOSCONFIG`, so `taloswitch` prints shell code for them to `eval`.
[fzf](https://github.com/junegunn/fzf) is optional, and without it the picker
falls back to a numbered prompt.

## Commands

| Command | Does |
| --- | --- |
| `tsw [ctx\|-]` | Switch context. Empty opens the picker, `-` goes back, substrings match. |
| `tsn [node...\|all\|-]` | Set target nodes. Empty opens a multi-select, `all` is every node, `-` goes back. Arbitrary addresses work. |
| `taloswitch list` | Every context with endpoint, node count, cert expiry and source file. |
| `taloswitch status` | This shell's context, nodes, session file and cert. |
| `taloswitch gc` | Remove sessions left by shells that exited without their hook. |
| `taloswitch init <shell>` | Print the shell integration. |

## Config files

Any talosconfig in `~/.talos/configs/` is merged alongside `~/.talos/config`
without modifying either. On a name collision the primary keeps the bare name and
the other takes its file stem as a prefix, so `prod` from `staging.yaml` becomes
`staging/prod`.

| Variable | Default |
| --- | --- |
| `TALOSWITCH_PRIMARY` | `~/.talos/config` |
| `TALOSWITCH_CONFIG_DIR` | `~/.talos/configs` |
| `TALOSWITCH_EXTRA_CONFIGS` | `:`-separated extra files |

## Sessions

Switching writes `$TMPDIR/taloswitch-$UID/sess-<pid>-<id>.yaml`, `0600` in a
`0700` directory since it holds client private keys, plus a `.json` sidecar for
the previous context and the node selections. The shell's exit hook removes both.
GC on every run reclaims sessions whose PID is gone, and anything older than a
week.

## Development

```sh
make build
make test
```

Built against `talos/pkg/machinery` v1.13.8.
