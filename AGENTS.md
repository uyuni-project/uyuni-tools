<!--
SPDX-FileCopyrightText: 2026 SUSE LLC

SPDX-License-Identifier: Apache-2.0
-->

# Repository Instructions

## Scope and source of truth

These instructions apply to the entire repository. If `AGENTS_CUSTOM.md` exists in the repository root, follow its
local environment instructions as overrides to this file.

`uyuni-tools` is the Go code of `mgradm`, `mgrctl` and `mgrpxy`, which install and manage Uyuni servers and proxies
as containers. Treat code, build files, and CI workflows in the target branch as authoritative; `README.md` has the
developer documentation.

## Repository map

- `mgradm/`: the server administration tool.
- `mgrctl/`: the tool to work with a running server, mainly through its API.
- `mgrpxy/`: the proxy tool.
- `shared/`: the code the three tools share, including the localization in `shared/l10n`.
- `locale/`: the translation files, generated: see [Localization](#localization).
- `uyuni-tools.spec` and `uyuni-tools.changes*`: the package and its changelog.
- `.github/workflows/`: the CI definitions.

## Working practices

- Make the smallest complete change that solves the requested problem. Do not add speculative abstractions, duplicate
  helpers, or unrelated refactors, and do not mix broad formatting with a functional change.
- Prefer straightforward control flow, descriptive names and the patterns of the code around the change. Search for an
  existing helper in `shared/` before adding one.
- Preserve the behavior of the commands, flags and configuration unless the task changes it: administrators run these
  tools on production servers.
- `push.sh`, `setup.sh` and `uyuni-tools.spec` belong to the OBS packaging: change them only when the task is about
  packaging. Do not run them, release or OBS operations, or the tools against a real server unless the user asks for it.
- Do not discard unrelated worktree changes. Avoid destructive Git operations.

## Commits

- Whether to prepare commits is up to the user. Create commits or provide commit commands only when the user asks for
  them. Commits of this project must be signed.
- When git cannot write the repository (for example a sandbox that mounts it read-only), do not work around it: hand
  over the commits (files and messages) for the user to run on the host.
- Keep each commit to one logical change and its message short: what it does and why.
- `fixup!` commits are blocked from merging: squash them before the pull request.
- Never commit credentials, tokens or hostnames from private environments.

## Build and test commands

Run the smallest relevant checks first.

```bash
go build -o ./bin ./...                 # the binaries, version 0.0.0
go test ./...                           # unit tests
go test -tags nok8s,ptf ./...           # unit tests with all the build tags, as CI runs them
golangci-lint run                       # lint, configured by .golangci.yml; build.sh runs it with GOFLAGS="-tags=ptf"
./check_localizable                     # strings that must be localized
pre-commit run --files <files>          # the hooks of .pre-commit-config.yaml on the files you changed
```

`./build.sh [tags]` builds static binaries in `./bin` with the version of the last git tag, writes the shell completion
scripts, then runs `golangci-lint` and `./check_localizable`. Code under the `ptf` build tag only builds with
`-tags ptf`: build, lint and test it too when you change it.

## Localization

Every string a user can read goes through `L()`, `NL()` (plural) or `PL()` (with a context), from
`. "github.com/uyuni-project/uyuni-tools/shared/l10n"`. Global variables and constants are evaluated before the
locale is known: move such strings into a function.

Do not change `.pot` or `.po` files: the maintainers regenerate them with `./extract_strings`, and Weblate holds the
translations.

## Changelogs

A change that users or administrators can see needs a changelog fragment next to the spec file, named
`uyuni-tools.changes.<author>.<topic>`:

```text
- Fix mgradm scale failing to pull images requiring authentication
  (bsc#1271165)
```

Never edit `uyuni-tools.changes`: CI refuses it. For a change without effect for users, tick "No changelog needed" in
the pull request description instead.

## Licensing and copyright years

CI runs `reuse lint`: every new file needs a copyright and a license, either as an SPDX header (copy the one of a
file of the same kind, with Apache-2.0 as the license) or through a `REUSE.toml` annotation.

CI also fails when a changed file does not carry the current year in its copyright line. Before finishing, run
`./update-copyright-year.sh <the changed files>`: it fixes the year when the file has one line, and tells you
when it cannot. `go.mod`, `go.sum`, `.po`, `.pot` and the changelogs are skipped.

## Branches

`main` is the development branch, for Uyuni. The release branches are named `Manager-X.Y` (for example
`Manager-5.2`): confirm the target branch before a change that must be ported, and do not assume `main` is the
destination.

## CI

Pull requests run, among others: the build and the unit tests (`build.yml`), the build with the oldest supported Go
(`mingo_build.yml`), `golangci-lint`, the localizable strings and copyright years (`checks.yml`), the changelogs,
`reuse lint`, the vulnerability check (`vulncheck.yml`) and the block of `fixup!` commits.

Before finishing, inspect the diff for generated output, secrets, unintended formatting and unrelated changes, and
report any check that could not be run and the concrete reason.
