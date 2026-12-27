GO := env("GO", "go")
VERSION := env("VERSION", "dev")

build:
    "{{ GO }}" build -trimpath -ldflags '-X main.version={{ VERSION }}' -o golf ./cmd/golf

# Build and install the current checkout, replacing any previously installed version.
install: build
    #!/bin/sh
    set -eu
    install_dir="${GOLF_INSTALL_DIR:-$HOME/.local/bin}"
    mkdir -p "$install_dir"
    install_dir=$(cd "$install_dir" && pwd -P)
    if [ -d "$install_dir/golf" ]; then
        printf 'Cannot replace directory: %s/golf\n' "$install_dir" >&2
        exit 1
    fi
    staged=$(mktemp "$install_dir/.golf.XXXXXX")
    trap 'rm -f "$staged"' 0
    install -m 755 ./golf "$staged"
    mv -f "$staged" "$install_dir/golf"
    printf 'Installed %s\n' "$install_dir/golf"
    "$install_dir/golf" --version
    resolved=$(command -v golf || :)
    if ! [ "$resolved" -ef "$install_dir/golf" ]; then
        printf 'PATH resolves golf to: %s\nPut %s first on PATH to use this installation.\n' "${resolved:-not found}" "$install_dir"
    fi

test:
    "{{ GO }}" test -count=1 ./...

test-install:
    sh scripts/test-install.sh

hooks:
    lefthook install

test-commit-msg:
    sh scripts/test-commit-msg.sh

vet:
    "{{ GO }}" vet ./...

audit:
    "{{ GO }}" run ./cmd/golf audit

check: test vet audit test-install test-commit-msg agents-md

# Fail when a CLAUDE.md is not a symlink to the AGENTS.md beside it.
agents-md:
    git ls-files -- AGENTS.md '*/AGENTS.md' CLAUDE.md '*/CLAUDE.md' | while read -r f; do d=$(dirname "$f"); [ "$(readlink "$d/CLAUDE.md")" = AGENTS.md ] || { echo "$d/CLAUDE.md must be a symlink to AGENTS.md" >&2; exit 1; }; done

setup: build
    ./golf setup

# Eight at a time, because containers do most of the work. GOLF_IMAGE selects the image here too.
integration:
    GOLF_INTEGRATION=1 GOLF_TEST_IMAGE="${GOLF_IMAGE:-${GOLF_TEST_IMAGE:-}}" "{{ GO }}" test -v -count=1 -parallel=8 -timeout=5m ./...

audit-solutions track="": build
    ./golf audit --solutions --track "{{ track }}"

smoke: build
    python3 scripts/smoke.py

release:
    GO="{{ GO }}" ./scripts/release.sh "{{ VERSION }}"
