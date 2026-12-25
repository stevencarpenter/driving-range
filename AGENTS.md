# driving-range

Driving Range is a local-first terminal app named `golf` for short practice exercises in Vim, BusyBox vi, search, shell, awk, sed, find, fd, fzf, zsh, Git, jj, and Python. The player works in their own Neovim or shell on the host, except in the `vi` track, which runs BusyBox `vi` in the isolated container. The app sets up fixtures and checks the result in isolated Docker containers, and keeps attempt history in SQLite. The exercise catalog and the Docker build context are embedded in the binary. `README.md` covers the product and the CLI. `CONTRIBUTING.md` has the full check matrix, the exercise contract, and the release flow. Read it before you change exercises, the runner, or the release workflows.

`CLAUDE.md` is a symlink to this file. Edit `AGENTS.md` only. `just check` fails when the symlink is missing or wrong.

## Commands

    just build            # build ./golf from the checkout
    just test             # go test -count=1 ./...
    just check            # tests, go vet, catalog audit, install and commit-title script tests; no Docker, about 35 s
    just hooks            # install the Lefthook commit-msg hook
    go test -race ./...   # run for concurrency changes

These recipes need a trusted local Docker engine:

    just setup                         # build ./golf and the checker image; needs network
    just integration [shard]           # Docker integration tests; shards: base, vim, search, shell, awk, ancillary
    just audit-solutions [shard]       # each starter must fail; each reference and alternative must pass
    ./golf audit --solutions --track jj  # audit one track after just build
    just smoke                         # terminal handoff smoke test; needs Python 3, nvim, bash, zsh

Track IDs and shard names differ. `jj` belongs to the `ancillary` shard and is not a valid shard argument. Runtime tests skip unless `GOLF_INTEGRATION=1`. `just integration` sets it. A passing `just check` does not verify Docker isolation or reference solutions.

`just VERSION=v0.1.0 release` builds archives and `SHA256SUMS` in a new `dist/<version>` directory. It does not publish.

## Layout

- `cmd/golf/`: CLI entry point and `golf update`.
- `internal/app/`: attempt lifecycle and recovery. `internal/runner/`: Docker fixture setup and validators. `internal/store/`: SQLite history and the writer lock. `internal/tui/`: Bubble Tea interface. `internal/pane/`: embedded terminal pane.
- `internal/catalog/data/catalog.json`: every exercise, revision, and daily assignment. `internal/catalog/catalog.go` embeds and validates it. `walkthroughs.json` and `alternatives.json` beside it hold the answers players read; they are not part of a revision.
- `runtime/`: the checker image `Dockerfile` and the `golf-*` scripts, embedded by `runtime/embed.go`. `runtime/README.md` lists the sandbox limits.
- `scripts/`: shard dispatch (`verify-runtime.sh`), release packaging, the commit-title check, and the smoke test.
- `docs/AUTHORING.md`, `docs/CURRICULUM.md`, `docs/SOURCES.md`: exercise authoring, curriculum targets, and source rights policy.
- `site/`: static files that `.github/workflows/pages.yml` publishes to GitHub Pages from `main`. `site/index.html` is the Vim key cheat sheet.
- `IMPLEMENTATION.md`, `PRODUCT_PLAN.md`, and `PLAN_REVIEW.html` are historical snapshots, not current specs. `DESIGN.md` describes the current interface.

## Rules

- An exercise ID and revision pair is immutable once released. Fix a released exercise with a new revision. Do not replace an existing daily assignment.
- Keep exercise data synthetic and deterministic. Never add network dependencies, secrets, personal shell history, or host paths to an exercise.
- Do not weaken Docker isolation, workspace ownership checks, durable writes, crash recovery, terminal restoration, or the 80x24 and `plain` theme support to reduce code.
- Match the checks to the change. Runner or validator changes need `just integration` and the affected `audit-solutions` shards. Terminal handoff changes need `just smoke`. Report skipped checks as skipped, not as passed.
- Commit titles and PR titles use Conventional Commits. The squash-merge title drives the Release Please version bump. The local hook does not check PR titles.
- Release Please owns `CHANGELOG.md` and `.release-please-manifest.json`. Do not edit them by hand. Never move or reuse a release tag.
- When you change dependencies, update `THIRD_PARTY_NOTICES.md` from the module licenses of `go list -deps` on each release target.

## Code style

Prefer existing code, then the Go standard library (`maps.Equal`, `slices.Contains`). Add a dependency only for a need the existing code cannot meet. Implement supported behavior only, and keep catalog validation and runner behavior consistent.
