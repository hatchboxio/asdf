# Hatchbox fork of asdf

This is [asdf](https://github.com/asdf-vm/asdf) (the Go version) with the
additions Hatchbox servers rely on. The `hatchbox` branch is always an upstream
release tag plus a few commits on top, and releases are tagged
`<upstream tag>-hatchbox.N` (for example `v0.20.2-hatchbox.1`).

## Additions

### `.asdf-vars`

Every shim (`asdf exec`) loads environment variables from
`$ASDF_DATA_DIR/vars` and then each `.asdf-vars` from the outermost parent
directory down to the working directory, so inner files win. `asdf vars` prints
the same variables as a script for `eval "$(asdf vars)"`.

```
SECRET_KEY_BASE=abc123      sets the variable
RAILS_ENV?=production       only sets it when it's unset or empty
PRIVATE_KEY=-----BEGIN-----
MIIE...                     lines that don't start a variable continue the value above
-----END-----
```

Values are literal: no quoting, no `$` expansion. Lines are trimmed of
surrounding spaces and tabs, and lines before the first variable are ignored.
This ports `asdf vars` from the bash fork
([excid3/asdf](https://github.com/excid3/asdf)). `TestMatchesBashFork` runs
that fork's script (vendored in `internal/vars/testdata`) on the same files and
checks the output is identical.

Code: `internal/vars`, hooked into `execCommand` and the `vars` command in
`internal/cli/cli.go`.

### Precompiled Rubies

`asdf install ruby <version>` downloads a prebuilt release from
[hatchboxio/precompiled-ruby](https://github.com/hatchboxio/precompiled-ruby)
on Linux x86_64 and arm64, before the ruby plugin compiles from source. It falls
back to compiling when there's no release, the download fails, or the build
doesn't run on the machine. 1.8.7, 1.9.3 and 2.0.0 map to their final patch
level releases.

| Variable | Effect |
| --- | --- |
| `ASDF_RUBY_PRECOMPILED=false` | Always compile |
| `RUBY_CONFIGURE_OPTS` set | Always compile (custom build options) |
| `ASDF_RUBY_PRECOMPILED_URL` | Download releases from somewhere else |

Precompiled installs skip the ruby plugin entirely, including its
`.default-gems` support.

Code: `internal/precompiled`, hooked into `InstallOneVersion` in
`internal/versions/versions.go`.

### Shims without asdf on PATH

Upstream shims run `exec asdf exec ...`, which fails from crontabs and scripts
that call a shim by its full path with a bare PATH. Each shim gets one more
line that appends the directory of the asdf binary that wrote it to PATH when
`asdf` isn't already on it.

Code: `internal/shims/hatchbox.go`, one line in `encode` in
`internal/shims/shims.go`.

### `asdf update`

Upstream removed `asdf update` and exits 1. Here it prints a message and
exits 0, so older Hatchbox code that runs `asdf update --head` on every deploy
keeps working on servers that already switched to this asdf. That keeps
rolling back the Hatchbox change that installs it an option.

Code: the `update` command in `internal/cli/cli.go`.

### `asdf current --json`

Prints each installed plugin that has a version set in the current directory,
keyed by plugin name, for Hatchbox to record without parsing the table.
Plugins with no version set are left out, and `asdf current --json ruby` prints
only that plugin. With `resolve_partial_versions = yes`, a partial version is
reported as the release `asdf install` resolved it to.

```json
{"nodejs":{"versions":["22.12.0"],"source":"/home/deploy/app/current/.tool-versions","installed":true},"ruby":{"versions":["3.4.7"],"source":"/home/deploy/app/current/.ruby-version","installed":true}}
```

Code: `internal/cli/hatchbox_current.go`, a flag on the `current` command in
`internal/cli/cli.go`.

### `asdf install` adds missing plugins

`asdf install` with no arguments first adds the plugin for each tool named in
the nearest `.tool-versions` or mise config file (in the current directory or
its closest parent) from the plugin index, as `asdf plugin add <name>` would. A tool the
index doesn't know fails the install with `unable to add plugin <name>`.
A tool that only the mise config names, like a dev tool the index doesn't
have, is skipped with a warning instead. Plugins that are already installed
aren't updated.

Code: `internal/versions/hatchbox.go`, one line in `InstallAll` in
`internal/versions/versions.go`.

### `mise.toml`

asdf reads versions from the `[tools]` table of a `mise.toml` (or, failing
that, `.mise.toml`), so an app that uses mise doesn't need a `.tool-versions`
too. Unlike mise, it's checked last in each directory, after `.tool-versions`
and legacy files like `.ruby-version`. A version that resolved before this
change still resolves the same, and an exact version Hatchbox pins in
`.tool-versions` wins over a partial one in `mise.toml`.

```toml
[tools]
ruby = "3.4.7"
node = ["22.12.0", "20.18.1"]  # mise's "node" is asdf's "nodejs"
go = { version = "1.26.3" }    # and "go" is "golang"
"npm:prettier" = "latest"      # other mise backends are skipped
```

Everything outside `[tools]` (`[env]`, `[tasks]`, settings) is ignored, and so
are `mise.local.toml` and config in `.config/mise/`. A file that isn't valid
TOML, or a tool table without a `version`, fails with an error naming the file.

Code: `internal/resolve/hatchbox.go`, the last check in `findVersionsInDir` in
`internal/resolve/resolve.go`.

### Partial versions

With `resolve_partial_versions = yes` in `.asdfrc`, `asdf install` resolves a
partial version like `nodejs 24`, `ruby 3.4` or `latest` to the newest stable release in
the plugin's `list-all` that it's a prefix of, up to a `.` or `-`. So `3.1`
matches `3.1.7` but not `3.10.0`, `2.0.0` matches `2.0.0-p648`, and release
candidates and previews are skipped. It prints `resolved nodejs 24 to 24.11.1`.
nodejs's `lts`, `lts/*`, `lts/jod` and `lts-jod` resolve to the newest release
nodejs.org's `index.json` marks with that LTS line (honoring
`NODEJS_ORG_MIRROR`, like asdf-nodejs), so they install as an exact release
instead of into an `installs/nodejs/lts` folder that never moves on.
asdf-nodejs's own `resolve` command only knows the codenames it lists by hand
and lagged a new LTS line by weeks. An unknown codename or an unreachable index
fails the install.

A version that's installed, released as written, or otherwise doesn't start
with a digit (`system`, `ref:...`) is installed as written, as is one that
matches nothing.

Resolution only happens at install. Shims and `asdf exec` still use the
version as written, so an app's release should record the exact version
`asdf current --json` reports (the newest installed release the partial
version matches). Without the setting asdf installs versions as written, which
the upstream tests rely on.

Code: `resolvePartialVersion` and `InstalledMatch` in
`internal/versions/hatchbox.go`, one line in `Install` in
`internal/versions/versions.go`.

## Testing

```sh
scripts/hatchbox/test.bash
```

Runs `go vet`, the Go tests and upstream's bats integration tests plus
`test/hatchbox.bats`. It installs bats into `tmp/` if it isn't on PATH.

## Keeping up with upstream

The **Hatchbox sync** workflow runs daily. When upstream publishes a new
release, it rebases the `hatchbox` branch onto the new tag, runs the tests,
force-pushes and runs **Hatchbox release**, which tags the branch and publishes
`asdf-<tag>-<os>-<arch>.tar.gz` for Linux and macOS plus `checksums.txt`.
A conflict or test failure opens an issue and leaves the branch alone.

Repository setup the workflows need:

- `hatchbox` is the default branch (scheduled workflows only run there)
- Actions and Issues are enabled (forks start with both off)
- A `HATCHBOX_SYNC_TOKEN` secret: a fine-grained token for this repository
  with Contents and Workflows write access. Upstream releases usually edit
  `.github/workflows`, and `GITHUB_TOKEN` can't push those changes.
- Upstream's own workflows (`release.yml`, `release-build.yml`,
  `documentation.yml`, `semantic-pr.yml`) disabled with `gh workflow disable`

To rebase by hand:

```sh
git fetch --no-tags https://github.com/asdf-vm/asdf.git '+refs/tags/v*:refs/tags/v*'
git rebase --onto <new tag> "$(git describe --tags --abbrev=0 --exclude '*-hatchbox*')" hatchbox
scripts/hatchbox/test.bash
git push --force-with-lease origin hatchbox
gh workflow run "Hatchbox release"
```

The patch stays small on purpose: new code lives in its own packages and
files, and upstream files only gain a few lines, so rebases rarely conflict.
Publishing a release doesn't touch any server, because Hatchbox pins the
version it installs.
