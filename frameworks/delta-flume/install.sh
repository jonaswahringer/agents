#!/bin/sh
# Installs delta-flume, or updates it, for macOS and Linux:
#
#   curl -fsSL https://raw.githubusercontent.com/jonaswahringer/delta-flume/main/install.sh | sh
#
# "delta-flume update" runs the copy of this file that is in the program.
# It puts one program into ~/.local/bin and needs no other tools and no sudo.
set -eu

# A test takes the releases from somewhere else.
RELEASES="${DELTA_FLUME_RELEASES:-https://github.com/jonaswahringer/delta-flume/releases}"
BIN="$HOME/.local/bin"

# The version that is here, such as 0.1.3. It is empty when there is none, or
# one that cannot say so.
version_of() {
  "$1" version 2>/dev/null | sed -n 's/^delta-flume \([0-9][0-9.]*\)$/\1/p'
}

fail() {
  if [ -e "$BIN/delta-flume" ]; then
    echo "delta-flume was not updated, and the old version is still there: $*" >&2
  else
    echo "delta-flume was not installed: $*" >&2
  fi
  exit 1
}

# The name of the build for this computer, such as darwin-arm64.
build_for() {
  system="$(uname -s)"
  chip="$(uname -m)"
  case "$system" in
    Darwin)
      system=darwin
      # A terminal that runs under Rosetta says x86_64 on Apple silicon too.
      if [ "$(sysctl -n sysctl.proc_translated 2>/dev/null || echo 0)" = 1 ]; then chip=arm64; fi
      ;;
    Linux) system=linux ;;
    *) fail "there is no build for $system, only for macOS and Linux" ;;
  esac
  case "$chip" in
    arm64 | aarch64) chip=arm64 ;;
    x86_64 | amd64) chip=amd64 ;;
    *) fail "there is no build for a $chip chip" ;;
  esac
  echo "$system-$chip"
}

checksum() {
  if command -v shasum >/dev/null 2>&1; then
    shasum -a 256 "$1"
  elif command -v sha256sum >/dev/null 2>&1; then
    sha256sum "$1"
  else
    fail "neither shasum nor sha256sum is here to check the download"
  fi | cut -d ' ' -f 1
}

# Give the program a short name, unless that is another program's already. The
# name delta, for example, is also that of a viewer for git diffs.
short_name() {
  name="$1"
  there="$(command -v "$name" 2>/dev/null || true)"
  if [ -L "$BIN/$name" ] && [ "$(readlink "$BIN/$name")" = delta-flume ]; then
    return
  fi
  if [ -e "$BIN/$name" ] || [ -L "$BIN/$name" ]; then there="$BIN/$name"; fi
  if [ -n "$there" ]; then
    echo "$name is another program here ($there), so it stays that. Use dfl or delta-flume instead."
    return
  fi
  ln -s delta-flume "$BIN/$name"
}

# Let new terminals find the program. That this one does already says nothing
# about them, because its PATH can come from the program that opened it.
add_to_path() {
  case "${SHELL##*/}" in
    zsh) file="${ZDOTDIR:-$HOME}/.zshrc" ;;
    bash) if [ "$(uname -s)" = Darwin ]; then file="$HOME/.bash_profile"; else file="$HOME/.bashrc"; fi ;;
    *)
      echo "Add $BIN to your PATH, so that your terminal finds it."
      return
      ;;
  esac
  # shellcheck disable=SC2016 # the shell that reads the file fills these in
  line='export PATH="$HOME/.local/bin:$PATH"'
  if ! grep -qsxF "$line" "$file"; then # the whole line, so not one in a comment
    if ! printf '\n# delta-flume\n%s\n' "$line" 2>/dev/null >>"$file"; then
      echo "Add $BIN to your PATH, so that your terminal finds it. $file cannot be changed."
      return
    fi
    echo "Added ~/.local/bin to your PATH, in $file."
  fi
  case ":$PATH:" in
    *":$BIN:"*) ;;
    *) echo "Open a new terminal first, so that it finds delta-flume." ;;
  esac
}

# What a person needs around the program.
settle() {
  for name in delta flume dfl; do short_name "$name"; done
  add_to_path
}

# A server or node that runs keeps the program it was started with.
ask_restart() {
  if ! command -v pgrep >/dev/null 2>&1; then
    echo "If a server or a node runs on this computer, restart it to use this version."
  elif pgrep -u "$(id -u)" -f '(delta-flume|dfl) (serve|node)( |$)' >/dev/null; then
    echo "A server or a node runs on this computer. Restart it to use this version."
  fi
}

main() {
  command -v curl >/dev/null 2>&1 || fail "it needs curl"
  build="$(build_for)"
  file="delta-flume-$build.tar.gz"
  temp="$(mktemp -d)"
  trap 'rm -rf "$temp"' EXIT

  # Ask for the version first, so that all files are from the same one.
  latest="$(curl -fsSL -o /dev/null -w '%{url_effective}' "$RELEASES/latest")" || fail "cannot reach $RELEASES"
  version="${latest##*/}"
  case "$version" in v[0-9]*) ;; *) fail "there is no release at $RELEASES" ;; esac
  newest="${version#v}"
  before=
  if [ -x "$BIN/delta-flume" ]; then before="$(version_of "$BIN/delta-flume")"; fi
  if [ "$before" = "$newest" ]; then
    echo "delta-flume $newest is the newest version."
    settle
    return
  fi

  for name in "$file" checksums.txt; do
    curl -fsSL -o "$temp/$name" "$RELEASES/download/$version/$name" || fail "cannot download $name of $version"
  done
  want="$(awk -v name="$file" '$2 == name { print $1 }' "$temp/checksums.txt")"
  if [ -z "$want" ] || [ "$(checksum "$temp/$file")" != "$want" ]; then
    fail "the download is damaged. Try again."
  fi
  tar -xzf "$temp/$file" -C "$temp" delta-flume || fail "cannot unpack the download"
  [ "$(version_of "$temp/delta-flume")" = "$newest" ] || fail "the program does not run on this computer"

  mkdir -p "$BIN"
  if [ -d "$BIN/delta-flume" ]; then fail "$BIN/delta-flume is a folder"; fi
  if [ -e "$BIN/delta-flume" ]; then replaced=yes; else replaced=; fi
  # Replace it in one step, because a server or a node can be running from it.
  new="$BIN/.delta-flume.$$"
  if ! cp "$temp/delta-flume" "$new" || ! mv -f "$new" "$BIN/delta-flume"; then
    rm -f "$new"
    fail "cannot write to $BIN"
  fi
  if [ -n "$before" ]; then
    echo "Updated delta-flume from $before to $newest"
  else
    echo "Installed delta-flume $newest in ~/.local/bin"
  fi
  settle
  if [ -n "$replaced" ]; then
    ask_restart
  else
    echo
    echo "Connect this computer with: delta-flume connect --server <address>"
  fi
}

# At the end, so that half a download of this file does nothing.
main
