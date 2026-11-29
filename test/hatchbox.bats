#!/usr/bin/env bats
# shellcheck disable=SC2016,SC2164
#
# Hatchbox fork: shims load .asdf-vars and find asdf without it on PATH, `asdf
# vars` prints the vars as shell, `asdf current --json` prints versions,
# `asdf install` adds missing plugins and resolves partial versions, and
# versions can come from mise.toml.

load test_helpers

setup() {
  setup_asdf_dir
  install_dummy_plugin

  PROJECT_DIR="$HOME/app/current"
  mkdir -p "$PROJECT_DIR"
  cd "$PROJECT_DIR"

  echo "dummy 1.0" >"$PROJECT_DIR/.tool-versions"
  run asdf install

  cat >"$ASDF_DIR/installs/dummy/1.0/bin/showvar" <<'SCRIPT'
#!/usr/bin/env bash
for name in "$@"; do printf '%s=%s\n' "$name" "${!name}"; done
SCRIPT
  chmod +x "$ASDF_DIR/installs/dummy/1.0/bin/showvar"
  asdf reshim dummy 1.0
}

teardown() {
  clean_asdf_dir
}

@test "shim loads .asdf-vars from the data dir and every parent directory" {
  printf 'GLOBAL=data dir\nA=global\n' >"$ASDF_DATA_DIR/vars"
  printf 'HOME_VAR=home\nA=home\n' >"$HOME/.asdf-vars"
  printf 'APP=app\nA=app\n' >"$HOME/app/.asdf-vars"
  printf 'RELEASE=current\n' >"$PROJECT_DIR/.asdf-vars"

  run showvar GLOBAL HOME_VAR APP RELEASE A
  [ "$status" -eq 0 ]
  [ "$output" = "GLOBAL=data dir
HOME_VAR=home
APP=app
RELEASE=current
A=app" ]
}

@test "shim keeps values literal and supports multi-line values" {
  printf 'KEY=-----BEGIN-----\nabc\n-----END-----\nQUOTED=it'"'"'s $HOME `id`\n' >"$PROJECT_DIR/.asdf-vars"

  run showvar KEY QUOTED
  [ "$status" -eq 0 ]
  [ "$output" = 'KEY=-----BEGIN-----
abc
-----END-----
QUOTED=it'"'"'s $HOME `id`' ]
}

@test "shim only sets conditional vars that are unset or empty" {
  printf 'PRESET?=file\nEMPTY?=file\nUNSET?=file\n' >"$PROJECT_DIR/.asdf-vars"

  PRESET=env EMPTY= run showvar PRESET EMPTY UNSET
  [ "$status" -eq 0 ]
  [ "$output" = "PRESET=env
EMPTY=file
UNSET=file" ]
}

@test "vars override the caller's environment" {
  printf 'FOO=file\n' >"$PROJECT_DIR/.asdf-vars"

  FOO=env run showvar FOO
  [ "$output" = "FOO=file" ]
}

@test "pre-exec hooks see the vars" {
  printf 'FOO=file\n' >"$PROJECT_DIR/.asdf-vars"
  echo 'pre_dummy_showvar = echo "hook FOO=$FOO"' >"$HOME/.asdfrc"

  run showvar FOO
  [ "$output" = "hook FOO=file
FOO=file" ]
}

@test "asdf vars prints an eval-able script" {
  printf 'A=it'"'"'s\nB?=x\n' >"$PROJECT_DIR/.asdf-vars"

  run asdf vars
  [ "$status" -eq 0 ]
  [ "$output" = "# $PROJECT_DIR/.asdf-vars
export A='it'\\''s'
[ -n \"\$B\" ] || export B='x'" ]

  run bash -c 'eval "$(asdf vars)"; echo "$A $B"'
  [ "$output" = "it's x" ]
}

@test "asdf vars prints nothing without vars files" {
  run asdf vars
  [ "$status" -eq 0 ]
  [ -z "$output" ]
}

@test "shim finds asdf when it isn't on PATH" {
  printf 'FOO=file\n' >"$PROJECT_DIR/.asdf-vars"

  run env -i HOME="$HOME" ASDF_DATA_DIR="$ASDF_DATA_DIR" PATH=/usr/bin:/bin \
    "$ASDF_DATA_DIR/shims/showvar" FOO
  [ "$status" -eq 0 ]
  [ "$output" = "FOO=file" ]
}

@test "shim still prefers asdf from PATH" {
  grep -q "^command -v asdf >/dev/null 2>&1 || PATH=\"\$PATH\":'$ASDF_BIN'$" "$ASDF_DATA_DIR/shims/showvar"
  tail -n 1 "$ASDF_DATA_DIR/shims/showvar" | grep -q '^exec asdf exec "showvar" "\$@"$'
}

@test "asdf update --head succeeds, so older Hatchbox deploys keep working" {
  run asdf update --head
  [ "$status" -eq 0 ]
  [ "$output" = "asdf is installed and updated by Hatchbox." ]
}

@test "asdf current --json prints set versions keyed by plugin" {
  install_mock_plugin "unset"

  run asdf current --json
  [ "$status" -eq 0 ]
  [ "$output" = '{"dummy":{"versions":["1.0"],"source":"'"$PROJECT_DIR"'/.tool-versions","installed":true}}' ]
}

@test "asdf current --json marks versions that aren't installed" {
  echo "dummy 2.0" >"$PROJECT_DIR/.tool-versions"

  run asdf current --json dummy
  [ "$status" -eq 0 ]
  [ "$output" = '{"dummy":{"versions":["2.0"],"source":"'"$PROJECT_DIR"'/.tool-versions","installed":false}}' ]
}

@test "asdf install adds missing plugins from the plugin index" {
  setup_repo
  install_mock_plugin_repo "extra"
  echo "repository = ${BASE_DIR}/repo-extra" >"$ASDF_DIR/plugin-index/plugins/extra"
  printf 'dummy 1.0\nextra 1.0\n' >"$PROJECT_DIR/.tool-versions"

  run asdf install
  [ "$status" -eq 0 ]
  [[ "$output" == *"added plugin extra"* ]]
  [ -f "$ASDF_DIR/installs/extra/1.0/version" ]
}

@test "asdf install fails when a plugin isn't in the plugin index" {
  setup_repo
  echo "missing 1.0" >"$PROJECT_DIR/.tool-versions"

  run asdf install
  [ "$status" -eq 1 ]
  [[ "$output" == *"unable to add plugin missing"* ]]
}

@test "asdf install resolves a partial version to the newest release it matches" {
  echo "resolve_partial_versions = yes" >"$HOME/.asdfrc"
  echo "dummy 1" >"$PROJECT_DIR/.tool-versions"

  run asdf install
  [ "$status" -eq 0 ]
  [[ "$output" == *"resolved dummy 1 to 1.1.0"* ]]
  [ -f "$ASDF_DIR/installs/dummy/1.1.0/version" ]

  run --separate-stderr asdf current --json
  [ "$output" = '{"dummy":{"versions":["1.1.0"],"source":"'"$PROJECT_DIR"'/.tool-versions","installed":true}}' ]
}

@test "asdf install keeps an installed version that looks partial" {
  echo "resolve_partial_versions = yes" >"$HOME/.asdfrc"

  run asdf install
  [ "$status" -eq 0 ]
  [[ "$output" != *"resolved"* ]]

  run asdf current --json
  [ "$output" = '{"dummy":{"versions":["1.0"],"source":"'"$PROJECT_DIR"'/.tool-versions","installed":true}}' ]
}

@test "asdf install keeps partial versions as written without resolve_partial_versions" {
  echo "dummy 1" >"$PROJECT_DIR/.tool-versions"

  run asdf install
  [ "$status" -eq 0 ]
  [ -f "$ASDF_DIR/installs/dummy/1/version" ]
}

@test "mise.toml sets versions" {
  rm "$PROJECT_DIR/.tool-versions"
  printf '[tools]\ndummy = "1.1.0"\n' >"$PROJECT_DIR/mise.toml"

  run asdf install
  [ "$status" -eq 0 ]
  [ -f "$ASDF_DIR/installs/dummy/1.1.0/version" ]

  run --separate-stderr asdf current --json
  [ "$output" = '{"dummy":{"versions":["1.1.0"],"source":"'"$PROJECT_DIR"'/mise.toml","installed":true}}' ]

  run dummy
  [ "$output" = "This is Dummy 1.1.0!" ]
}

@test ".tool-versions wins over mise.toml, so running apps keep their versions" {
  printf '[tools]\ndummy = "1.1.0"\n' >"$PROJECT_DIR/mise.toml"

  run dummy
  [ "$output" = "This is Dummy 1.0!" ]
}

@test "an exact version pinned in .tool-versions wins over a partial one in mise.toml" {
  echo "resolve_partial_versions = yes" >"$HOME/.asdfrc"
  rm "$PROJECT_DIR/.tool-versions"
  printf '[tools]\ndummy = "1"\n' >"$PROJECT_DIR/mise.toml"

  run asdf install
  [ "$status" -eq 0 ]
  [[ "$output" == *"resolved dummy 1 to 1.1.0"* ]]

  run --separate-stderr asdf current --json
  [ "$output" = '{"dummy":{"versions":["1.1.0"],"source":"'"$PROJECT_DIR"'/mise.toml","installed":true}}' ]

  echo "dummy 1.1.0" >"$PROJECT_DIR/.tool-versions"
  run dummy
  [ "$output" = "This is Dummy 1.1.0!" ]
}

@test "asdf install adds missing plugins named in mise.toml" {
  setup_repo
  install_mock_plugin_repo "extra"
  echo "repository = ${BASE_DIR}/repo-extra" >"$ASDF_DIR/plugin-index/plugins/extra"
  printf '[tools]\nextra = { version = "1.0.0" }\n' >"$PROJECT_DIR/mise.toml"

  run asdf install
  [ "$status" -eq 0 ]
  [[ "$output" == *"added plugin extra"* ]]
  [ -f "$ASDF_DIR/installs/extra/1.0.0/version" ]
}

@test "an invalid mise.toml fails loudly" {
  printf '[tools\n' >"$PROJECT_DIR/mise.toml"

  run asdf install
  [ "$status" -ne 0 ]
  [[ "$output" == *"unable to read $PROJECT_DIR/mise.toml"* ]]
}

@test "asdf install skips tools only mise.toml names that the plugin index doesn't have" {
  setup_repo
  printf '[tools]\nmissing = "1.0"\n' >"$PROJECT_DIR/mise.toml"

  run asdf install
  [ "$status" -eq 0 ]
  [[ "$output" == *"skipping missing from the mise config"* ]]
}

@test "asdf install resolves lts with the plugin's resolve command" {
  echo "resolve_partial_versions = yes" >"$HOME/.asdfrc"
  mkdir -p "$ASDF_DIR/plugins/dummy/lib/commands"
  cat >"$ASDF_DIR/plugins/dummy/lib/commands/command-resolve" <<'SCRIPT'
#!/usr/bin/env bash
[ "$1" = "lts/iron" ] && echo "1" || echo "$1"
SCRIPT
  chmod +x "$ASDF_DIR/plugins/dummy/lib/commands/command-resolve"
  echo "dummy lts/iron" >"$PROJECT_DIR/.tool-versions"

  run asdf install
  [ "$status" -eq 0 ]
  [[ "$output" == *"resolved dummy lts/iron to 1.1.0"* ]]
  [ -f "$ASDF_DIR/installs/dummy/1.1.0/version" ]

  run --separate-stderr asdf current --json
  [ "$output" = '{"dummy":{"versions":["1.1.0"],"source":"'"$PROJECT_DIR"'/.tool-versions","installed":true}}' ]
}

@test "asdf install keeps lts as written when the plugin can't resolve it" {
  echo "resolve_partial_versions = yes" >"$HOME/.asdfrc"
  echo "dummy lts" >"$PROJECT_DIR/.tool-versions"

  run asdf install
  [ "$status" -eq 0 ]
  [ -f "$ASDF_DIR/installs/dummy/lts/version" ]
}
