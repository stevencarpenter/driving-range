# Driving Range

Sharpen your terminal skills with short, practical challenges in your real editor and shell.

**Driving Range** is a local-first TUI named `golf`. Practice Vim, search, shell scripting, text processing, Git, jj, and Python. Correctness comes first; hints, explanations, retries, and history export require no account. Your tools and dotfiles stay yours.

**Pre-release: 631 exercises across 13 tracks.** Vim/Neovim, search/regex, Bash/core CLI, and awk each have 100 exercises. The `vi` track practices the BusyBox `vi` found in small containers. Today offers the next unfinished exercise for every track; fixed shared assignments cover a ten-day preview. See [the curriculum](docs/CURRICULUM.md) and [recorded validation evidence](docs/LAUNCH_AUDIT.md).

[Get started](#quick-start) · [Install or upgrade](#installation-and-upgrades) · [Practice](#practice) · [Vim key cheat sheet](https://stevencarpenter.github.io/driving-range/) · [Contribute](CONTRIBUTING.md) · [Author exercises](docs/AUTHORING.md) · [Security](SECURITY.md) · [License](#license)

## Quick start

Install the native `golf` executable on macOS or Linux with Go 1.27 or newer:

```sh
mkdir -p "$HOME/.local/bin"
GOBIN="$HOME/.local/bin" go install -trimpath github.com/stevencarpenter/driving-range/cmd/golf@latest
export PATH="$HOME/.local/bin:$PATH"
```

<details>
<summary>Installing or updating while the repository is private</summary>

Authenticated Git access is required for a private checkout. Replace the install command above and `golf update` below with these per-process commands:

```sh
GOPRIVATE="$(go env GOPRIVATE),github.com/stevencarpenter/driving-range" GOBIN="$HOME/.local/bin" go install -trimpath github.com/stevencarpenter/driving-range/cmd/golf@latest
GOPRIVATE="$(go env GOPRIVATE),github.com/stevencarpenter/driving-range" golf update
```

These preserve the existing `GOPRIVATE` value without changing global Go configuration. The private-module setting is unnecessary once the repository is public.

</details>

Add `export PATH="$HOME/.local/bin:$PATH"` to your shell configuration to keep `golf` available in new terminals. Go's [@latest query](https://go.dev/ref/mod#version-queries) prefers the highest stable release, falls back to the highest prerelease if no stable release exists, and selects an untagged build from the default branch if neither exists. The executable includes the exercise catalog. No checkout or `just` is needed to run the application.

Install the Docker CLI and start a Docker-compatible Linux engine. Install the native tools for your chosen exercises, such as `nvim`, `rg`, or `fzf`. Vim exercises launch `nvim`; `vi` exercises use the BusyBox `vi` in the checker runtime and need nothing installed; Bash and zsh exercises need their respective shells. Prepare the checker runtime once, then launch:

```sh
golf setup
golf
```

`golf play` skips the menus: it opens the exercise you last worked on, or the next unsolved one. `golf play awk` does the same within one track. You see the goal, where the answer goes, and the target result first; press `Enter` to start.

Pull upstream application and exercise changes into the installed executable:

```sh
golf update
```

`setup` explicitly downloads the runtime's build inputs. If you start an exercise before running it, the TUI offers to build the runtime and then opens the exercise. Install and start your Docker engine first; on macOS it needs a Linux VM. `golf doctor` and Settings' **Check Docker runtime** check daemon access and image presence. They do not start a container or check native tools. A missing editor or shell reports an install error when practice starts; other missing utilities report errors inside your shell. The exercise catalog and Docker build context are embedded in the binary, so an installed binary also supports `setup`. Fixture preparation and checking work offline after the image is built. Native tools or plugins may still use the network.

Practice launches your installed Neovim or an interactive shell with your normal environment. Exercises that teach the shell itself use that shell; otherwise your `SHELL` is preferred. Your dotfiles, Neovim plugins and keybindings, shell aliases, and tool configuration load normally. `HOME`, `XDG_*`, `NVIM_APPNAME`, and `ZDOTDIR` are inherited. Native practice has your normal host permissions and network access.

The `vi` track is the exception. It opens Alpine's BusyBox `vi` inside the isolated container, with no configuration, visual mode, text objects, or redo, which is what a shell in a small Kubernetes pod gives you. `golf play vi` starts the next one. A runtime built before this track existed has no BusyBox `vi`, so golf offers to rebuild it when you start a `vi` exercise. To practice the Vim track without your configuration instead, set `NVIM_APPNAME` to a name that has no configuration directory, for example `NVIM_APPNAME=bare golf play vim`.

Docker prepares fixtures and checks results with Debian Linux tools. The Debian and Alpine image digests and jj archive hashes are pinned; Debian package versions resolve at build time. Each attempt records the checker image ID. Native tool versions and configuration are not pinned; host utilities can differ from the Linux checker, particularly on macOS.

## Practice

Today shows an exercise for each track, its state, and your progress. An unfinished exercise stays available across days. A daily completion remains visible until the next UTC day. After passing, use `n` for separate extra practice. Tracks advance after completion; there are no daily locks or streak penalties.

`Today`, `Library`, `Progress`, and `Settings` are the main destinations. Today opens with all tracks. Use `Tab` or `1` through `4` to navigate, `j/k` or arrows to select, `Enter` to open, and `?` for help. Press `l` to open Library, `t` to filter by track, and `f` to filter by state. Search with `/`, including tools, concepts, `difficulty:1`, `solved`, `missed`, or `untried`. Library practice uses separate attempts from daily exercises.

Golf loads saved history before exercises can open. If the initial read fails, press `r` to retry or `q` to quit.

1. Open an exercise. It shows the goal, where your answer goes, and the target result.
2. Press `Enter` to launch its real editor or shell. It runs in a pane with the goal and answer location on a band above it, and keeps its normal keybindings.
3. Check without leaving: run `golf-check` in a shell exercise, or save with `:w` and press `F12`, `c` in Neovim or `vi`. A failed check lists missing and extra lines, and what the script printed to stderr.
4. After a pass, press `Enter` to save the result and finish, then `Enter` again for the next unsolved exercise in the track.

Most shell exercises check a file, not the commands you type at the prompt. `golf-edit` opens that file in `VISUAL`, `EDITOR`, or an installed `nvim`, `vim`, or `vi`.

You can also exit the editor or shell normally; golf then runs the final check. Resume a failed exercise with `Enter`, request a hint with `h`, or create a separate attempt with `r`.

While the embedded exercise pane has focus, golf reserves `F12` to open a palette: `c` check, `h` hint, `g` read the full brief, `v` request reveal, `r` reopen the latest result, `b` collapse or expand the brief band, `q` quit golf, `Esc` return to the exercise. Other key presses are forwarded to the child; while the palette is open, its next key is handled by golf. Your terminal or tmux may intercept keys before golf receives them.

Pasted text goes to the focused exercise, preserving bracketed paste when the child enables it. Paste also works in Library search. Result panels, the palette, and confirmations consume paste without sending it to the child.

`golf-check` and `golf-hint` request the same actions from the embedded exercise prompt. An interim check records a result without finishing the attempt. Pressing `Enter` on a passing result closes the child, and any exit runs the final check. Save editor changes before checking. Complete hints, check details, solutions, and errors open in a scrollable result panel. Use `j/k` or arrows, `PgUp/PgDn`, and `Home/End` to read it; `Enter` or `Esc` returns keyboard focus to the exercise, except that `Enter` finishes after a pass. Reopen the latest response with `F12`, then `r`. Revealing requires `y` to confirm that assistance will be recorded; `n` or `Esc` cancels. While a result panel or confirmation is open, golf consumes its keys and hides the child cursor. The child continues running.

`golf --classic` opens the TUI with full-terminal exercise handoff instead of the embedded pane. `golf --classic play` does the same for one exercise. In that mode, `golf-check` and `golf-hint` are unavailable; exit the child to check. The TUI also attempts full-terminal handoff if pane startup fails.

In shell exercises, `golf-brief` prints the complete active brief and the expected result. Output exercises require a reusable submission in `solution.sh`, or `solution.py` for Python. The checker runs that file with the declared interpreter: Bash, zsh, or Python. Follow the brief even when your interactive shell differs. The checker replays only the submitted file against fresh fixtures; commands typed only at the prompt and auxiliary files you create are not replayed. File-editing exercises check exact file contents and reject extra files. Repository-state exercises check Git or jj state; some jj exercises instead submit reusable report scripts.

On the exercise detail screen, `v` shows a worked solution and why it works, after confirmation. Some exercises show one or two other ways that are as good. Revealing an active attempt records assistance. External assistance can also be recorded with `x`; assistance remains recorded for that attempt. Finished attempts are immutable. Retrying creates a new attempt and preserves the prior result and workspace.

New practice and `golf list` offer the latest revision of each exercise. Saved attempts and published daily assignments retain their exact revision. See the [revision contract](docs/AUTHORING.md#content-contract) for authoring details.

### Included exercises

The embedded catalog contains **631 unique exercises across 13 tracks**, stored as 642 revision definitions. Reference audits include retained revisions; practice counts each exercise once.

| Tracks | Exercises | Daily assignments |
| --- | --- | --- |
| Vim | 100 | 10 fixed preview assignments; additional practice |
| BusyBox `vi` | 31 | Practice |
| Search (`rg`, regex, `grep`) | 100 | 10 fixed preview assignments; additional practice |
| Bash/core CLI | 100 | 10 fixed preview assignments; additional practice |
| `awk` | 100 | Practice |
| `sed` | 25 | Practice |
| `fd` | 20 | Practice |
| `find` | 25 | Practice |
| Python | 35 | Practice |
| zsh | 20 | Practice |
| fzf | 10 | Practice |
| Git | 35 | Practice |
| jj | 30 | Practice |

Vim search/editing, regex, Bash/core CLI, and awk are the priorities. The added drills repeat forward/backward and word search, next-match editing, scoped substitution, captures, global deletion, regex boundaries and extraction, head/tail/cut/paste/sort/uniq/tr/comm/join/wc/tee, and awk fields, records, filters, grouped reports, ranges, and numbering. Repetition is intentional; Library remains open for sessions of two to ten exercises or more. [Source research and rights](docs/SOURCES.md) are recorded separately from executable and editorial review.

The fixed ten-day preview runs **14 September through 23 September 2026, UTC**. An attempt keeps its assignment when a session crosses midnight. The TUI also maintains a local daily queue for all tracks, using saved completion history. Unfinished daily assignments retain their original date, seed, and revision. Outside the preview, `golf today` reports that no shared daily is published. The entire catalog remains playable. The local queue does not add shared schedule entries or require a content service. `golf update` explicitly fetches the latest application and embedded catalog; updates do not download automatically.

Exercises are original curriculum drafts. Executable audits check failing starter fixtures and passing reference solutions; they do not establish human editorial review or learning effectiveness. Players review the material as they practice and report unclear or unhelpful exercises. Human review of the whole bank is not a publication gate. zsh and fzf samples validate command behavior. The application does not measure Readline/ZLE key sequences, physical keystrokes, or personal skill retention. tmux is in the runtime, but has no dedicated exercise track.

### CLI commands

The examples below use an installed `golf`; from the checkout, substitute `./golf` after `just build`. Run `golf help` for the command reference. Global flags precede the command.

```sh
golf --plain
golf --classic
golf list search
golf show vim.change-value
golf today search 2026-09-14
golf play vim.change-value
```

`list` uses one case-insensitive substring filter across IDs, tracks, titles, tools, and concepts. `golf list search` includes the search track and matching exercises in other tracks. `golf list rg` is also a substring query, not an exact tool or track selector. Unlike TUI search, CLI `list` does not support history-status or difficulty filters.

`play` and `retry` open the TUI on one exercise, so they require an interactive terminal. `list`, `show`, `today`, and the plain overview work without Docker or stored history. For the following commands, replace `ATTEMPT` with an ID from `golf history`:

```sh
golf history
golf play ATTEMPT
golf retry ATTEMPT
golf check ATTEMPT
golf hint ATTEMPT
golf reveal ATTEMPT --yes
```

`check`, `hint`, and `reveal` use your most recently practiced unfinished attempt when you omit `ATTEMPT`, and print its exercise ID. `retry`, `share`, `abandon`, and `forget` always need one.

`play ATTEMPT` resumes unfinished work. For a solved or abandoned attempt, it starts a new attempt at the latest exercise revision. `retry ATTEMPT` preserves the original revision, assignment, seed, and checker image in a separate attempt.

Share text contains the exercise ID, assignment date, outcome, and assistance status, without the solution. Export JSON for attempts, sessions, and check events, or CSV for one summary row per attempt:

```sh
golf share ATTEMPT
golf export --format json --output history.json
golf export --format csv --output history.csv
```

Export refuses to overwrite an existing file. Omit `--output` to write to standard output. TUI exports appear in the state directory's `exports` folder.

## Local state and recovery

State defaults to `~/.local/state/driving-range` on both macOS and Linux. `XDG_STATE_HOME` changes the parent directory. `GOLF_STATE_DIR` overrides that location, and `golf --state-dir DIR` overrides the environment. `config.json` stores preferences; `driving-range.db` stores attempts, sessions, and checks. No telemetry or raw keystroke logs are collected.

Elapsed exercise time accumulates across foreground tool sessions, including thinking time. Setup, menu navigation, and validation are excluded. An unobserved session after a crash has unknown duration; the application does not invent missing time. Personal bests group attempts by exercise revision, seed, checker image, validator, profile, and assistance. They do not fingerprint your native tool versions or dotfiles, so configuration changes can affect comparisons.

Native workspaces live in `workspaces/ATTEMPT_WORKSPACE/files` under the state directory, separate from SQLite history. Saved edits stay there after exit or interruption. Initial fixtures also have attempt-owned Docker volumes. `vi` exercises are edited in that volume and have no native workspace. Returning from a native tool checks the local files, including additions and deletions, in fresh Docker containers. Startup stops leftover containers belonging to unfinished attempts before marking unclosed sessions interrupted. If Docker is unavailable, the TUI shows a recovery warning and still permits browsing exercises, progress, and settings. Execution retries cleanup before launching or checking work. Start Docker, then use `golf play ATTEMPT` and press `Enter` to resume. Read-only history and export remain available while another process owns the writer lock.

An exercise session lasts at most one hour. Native editors and shells run on your host; they are not sandboxed. Fixture setup, reference audits, and validation containers have no network, host bind mounts, or Docker socket. They use a non-root user, a read-only root filesystem, dropped capabilities, and no privilege escalation. Docker resource limits apply to those containers. Local snapshots reject links and special files and enforce the same size limits as Docker snapshots. See [SECURITY.md](SECURITY.md) for boundaries and recovery checks.

Abandoning closes an attempt without erasing it. Deletion is separate and permanent:

```sh
golf abandon ATTEMPT --yes
golf forget ATTEMPT --yes
```

`forget` accepts only solved or abandoned attempts and removes that attempt's owned local workspace, Docker volume, and history. Do not use Docker volume pruning to reset a challenge. JSON/CSV exports preserve performance records, not workspace files, and the application has no export import command.

## Configuration

```sh
golf config track search
golf config theme plain
golf config
```

Themes are `auto`, `dark`, `light`, and `plain`. The `plain` theme or `NO_COLOR` removes application styling, not just accent colors. The TUI uses ASCII controls and supports an 80×24 terminal. `golf config theme plain` keeps the interactive TUI; `golf --plain` prints a linear overview without opening it. Use plain commands for redirected output or assistive technology. Native child output in full-terminal mode is not stripped of styling.

`GOLF_IMAGE` selects a trusted local runtime image for development. It changes new attempts and runtime setup, not the image ID already recorded on an attempt. Docker is required for fixture setup and checking. Native practice uses the tools already installed on your host; a missing editor or shell produces an installation error when launching. Other missing host utilities report errors from the exercise shell.

## Installation and upgrades

The [Quick start](#quick-start) installs a native executable in `~/.local/bin`. While the repository is private, updates require authenticated Git access and the per-process `GOPRIVATE` command shown there, regardless of installation method. To update that installation from any directory:

```sh
golf update
golf version
```

`golf update` requires Go 1.27 or newer on PATH, network access, and write access to the installed executable's directory. It fetches and builds the version selected by Go's `@latest` query, stages the new executable beside the installed one, and atomically replaces it after a successful build. Build failures leave the installed binary intact. Settings, attempts, and workspaces are preserved. A symlink launch updates its resolved executable. The command updates the executable being run; use `command -v golf` to check which installation your shell selects.

Updates include the embedded catalog and runtime build context. Run `golf setup` after an update when the checker runtime changes. Existing attempts keep their recorded revisions and checker image IDs. Go-installed builds report the upstream module version with `golf version`.

### Install from a checkout

Contributors can use Go 1.27 or newer and `just` to install their local source, including uncommitted changes:

```sh
just install
golf
```

`just install` builds the current checkout, creates `~/.local/bin` if needed, and atomically replaces `golf` there. It replaces any installed version without an uninstall step and preserves settings, attempts, and workspaces. Build or copy failures leave the installed binary intact. Set `GOLF_INSTALL_DIR` to select another installation directory. `just VERSION=v0.1.0 install` sets the binary's version label; it does not download or select that source version. `golf update` replaces this build with the upstream version selected by Go's `@latest` query without modifying the checkout.

The installer reports when the destination is missing from PATH or another `golf` takes precedence. For the default destination, add `export PATH="$HOME/.local/bin:$PATH"` to your shell configuration if needed. Runtime preparation remains `golf setup` as described in Quick start.

### Release archives

[Releases](https://github.com/stevencarpenter/driving-range/releases) use Go-compatible semantic version tags such as `v0.1.0`. Release Please maintains a version/changelog PR from Conventional Commits. Merging that PR creates the tag and release; archives are attached after Docker verification and ordinary checks pass. See [release versioning](CONTRIBUTING.md#release-versioning) for the maintainer flow.

Release packaging targets macOS arm64 and Linux amd64/arm64. `just VERSION=v0.1.0 release` builds archives and `SHA256SUMS` locally; it does not publish. No published release or signed artifact is assumed by these instructions. For a downloaded release, verify the selected archive against its checksum before extracting, then run `mkdir -p "$HOME/.local/bin"` and `install -m 755 golf "$HOME/.local/bin/golf"`. Use `shasum -a 256` on macOS or `sha256sum` on Linux. Go is required for `golf update` even when the initial executable came from an archive. See [CONTRIBUTING.md](CONTRIBUTING.md#release-packaging) for optional provenance verification.

## Contributing

```sh
just check
just setup
just integration
just audit-solutions
```

See [CONTRIBUTING.md](CONTRIBUTING.md#checks) for each check's scope, prerequisites, shard selection, and release requirements.

Local history, replay, hints, and export are core features. Accounts, billing, hosted execution, and paid infrastructure are not implemented. See [the current launch requirements](docs/CURRICULUM.md) and [source policy](docs/SOURCES.md) before contributing exercises.

## License

Application code, documentation, and original exercises, including instructional prose, fixtures, and solution code, use the [MIT license](LICENSE). See [the content notice](CONTENT_LICENSE.md) for scope and provenance. Bundled dependencies retain their [third-party notices](THIRD_PARTY_NOTICES.md).
