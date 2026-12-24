<!--
SPDX-FileCopyrightText: 2026 SUSE LLC

SPDX-License-Identifier: Apache-2.0
-->

[![REUSE status](https://api.reuse.software/badge/git.fsfe.org/reuse/api)](https://api.reuse.software/info/git.fsfe.org/reuse/api)

# Tools to help using Uyuni as containers

**These tools are work in progress**

* `mgradm` used to help administer Uyuni servers on Podman
* `mgrctl` used to help managing Uyuni servers mainly through its API
* `mgrpxy` used to help managing Uyuni proxies

# Deployment rolling release

## For Podman deployment for the Server

- Instructions for the Uyuni Stable version: https://www.uyuni-project.org/pages/stable-version.html
- Instructions for the Uyuni Development/Master version: https://www.uyuni-project.org/pages/devel-version.html

**NOTE**: If you want to deploy Development/Master you need to specify `--image systemsmanagement/uyuni/master/containers/uyuni/server` for the server.

Other sub-commands are also available. Explore the tool with the help command.

A tool named `mgrctl` is also available with useful commands.

# Development documentation

## devcontainer

A container with all the tools needed for uyuni-tools development is built on github.com.
In order to use it:

1. install [`devcontainer` CLI](https://github.com/devcontainers/cli),
2. add it to your `PATH`,
3. prepend the `$PWD/env` folder to your path

This provides wrappers for tools to be called inside the devcontainer (`pre-commit`, `go` and `golangci-lint`).

This can even be automated with [`direnv`](https://direnv.net/) and an `.envrc` like the following:

```
# Build with the devcontainer wrappers
export PATH=$PWD/env:$PATH
```

Run `direnv allow` to allow using it and every time you `cd` into this directory, the wrappers will be used.
Add the `.envrc` to the `.git/infos/exclude`.

If using git worktrees, ensure that the `.envrc` is copied into each worktree and run `direnv allow` for each worktree or [add them to the whitelist](https://direnv.net/man/direnv.toml.1.html#whitelist).

Using the wrappers automatically installs the `pre-commit` hooks.

### Cleaning up

The Go module and build caches are stored in the `uyuni-tools-gomod` and `uyuni-tools-gobuild` volumes shared by all the devcontainers of the project.
Use `env/dc-clean` to remove the devcontainer of the current workspace.

> [!IMPORTANT]
> `env/dc-clean` needs to be called before removing git worktree as the worktree path is tied to its devcontainer.
> Removing after the fact is only possible using direct `docker` or `podman` calls.

### Automating the worktree management

> [!NOTE]
> This section is just one way of automating and is not required, but quite nice to show it off.

Using [`wt`](https://github.com/timvw/wt) helps with the worktree automation.
It can copy some files to the worktree and run hooks, combined with [`direnv`](https://direnv.net) it can fully automate the devcontainer management.

1. Prepare a `.envrc` as mentioned above, and optionally white list the worktrees path.
2. Install `wt` and create a `~/.config/wt/config.toml` config file with content like the following:

```toml
[files]
copy = [".envrc"]

[hooks]
pre_remove = [
    'if test -f "$WT_PATH/env/dc-clean"; then pushd "$WT_PATH" && ./env/dc-clean && popd; fi'
]

post_remove = [
    'git br -D $WT_BRANCH'
]
```

Each time `wt create` or `wt co` is called, the `.envrc` file will be copied so the devcontainer will be started when calling the tools from within the worktree folder.

Each time `wt rm` will be called, the devcontainer will be removed before removing the worktree and the branch is automatically removed after.

## Install pre-commit hooks

[pre-commit](https://pre-commit.com) helps validating the code before submitting it.
If not using the wrappers, please install the hooks on your machine to enable them:

```
zypper in python3.XX-pre-commit
./install-hooks.sh
```

There are two kind of hooks used in this project:

* `pre-commit` ones are fast checks that are running on each commit.
* `pre-push` ones are the lengthier ones like builds and unit tests and are only executed when pushing to a remote branch.

The hooks can also all be run manually at any time with `pre-commit run -a`.

## Sign your Git commits

Signing commits with a GPG/SSH key is mandatory for contributing. That way your commits will be marked as verified on GitHub so other people can be confident that the changes come from a trusted source.

If you are not doing it already, check out the [GitHub documentation](https://docs.github.com/en/authentication/managing-commit-signature-verification/about-commit-signature-verification).

## Building

Run the `build.sh` script to build binaries compatible with your platform.
The version will be computed from the last git tag and offset from it.

The binaries and their shell completion files will be created in the `bin` folder and the linters will be executed.

### Building in Open Build Service

In order to adjust the image, tag and chart to the project the package is built in, add the following at the end of the project configuration:

```
Macros:
%_default_tag yourtag
%_default_image theregistry.org/path/to/the/server
%_default_chart oci://theregistry.org/path/to/the/chart
:Macros
```

### Disabling features at build time

To disable features at build time pass the `-tags` parameter with the following values in a comma-separated list:

* `ptf`: will enable ptf support commands build

## Localization

### Developer tricks

For Localization the project uses `gettext`.
There are a few rules to follow to make strings localizable:

Add the following import in the go file and then wrap all the strings that could be localized in the `L()`, `NL()` or `PL()` function.

```
. "github.com/uyuni-project/uyuni-tools/shared/l10n"
```

* `L("my message")`: is the simple form to localize a string and will be used most often
* `NL("my %d message", "my %d messages", count)`: should be used when a message has a plural form
* `PL("some context", "my message")`: should be used if a string is hard to understand without some additional context. Remember that translators don't read the code.

**Global variables and constants are evaluated before running the main function and thus do not take the locale into account.**
Move them in a function to work around this issue.

### Translating

The translation takes place on [Weblate](https://l10n.opensuse.org/projects/uyuni/). Look for the `uyuni-tools-*` components there.
The `pot` and `po` files should not be changed in PRs as the synchronization is part of a semi-automated workflow.
