#!/bin/sh
# Installs or upgrades trails from its GitHub releases into ~/.local/bin, then runs `trails setup`.
# Usage: curl -fsSL https://raw.githubusercontent.com/SpyrosGeo/trails/master/install.sh | sh
set -eu

repo=SpyrosGeo/trails
dest="$HOME/.local/bin"
bin="$dest/trails"

say() { printf '%s\n' "$*"; }
fail() {
	say "error: $*" >&2
	exit 1
}

# With curl | sh, stdin is the script itself, so answers come from the terminal.
if ! (: </dev/tty) 2>/dev/null; then
	say "No terminal to ask on, so nothing was installed. To install by hand:"
	say "  1. download trails_<os>_<arch>.tar.gz from https://github.com/$repo/releases/latest"
	say "  2. download checksums.txt from the same release and check the archive: sha256sum -c --ignore-missing checksums.txt (macOS: shasum -a 256 -c --ignore-missing checksums.txt)"
	say "  3. put the trails binary from the archive in $dest"
	say "  4. run: trails setup"
	exit 1
fi

# ask QUESTION DEFAULT(y|n): succeeds on yes.
ask() {
	if [ "$2" = y ]; then hint="[Y/n]"; else hint="[y/N]"; fi
	printf '%s %s ' "$1" "$hint"
	read -r answer </dev/tty || answer=
	case "${answer:-$2}" in
	y | Y | yes | YES) return 0 ;;
	*) return 1 ;;
	esac
}

case "$(uname -s)" in
Linux) os=linux ;;
Darwin) os=darwin ;;
*) fail "trails runs on Linux and macOS, not $(uname -s)" ;;
esac
case "$(uname -m)" in
x86_64 | amd64) arch=amd64 ;;
aarch64 | arm64) arch=arm64 ;;
*) fail "no build for $(uname -m); build from source with: go install github.com/$repo@latest" ;;
esac

command -v curl >/dev/null || fail "curl is needed"
if command -v sha256sum >/dev/null; then
	sha() { sha256sum "$1" | cut -d' ' -f1; }
elif command -v shasum >/dev/null; then
	sha() { shasum -a 256 "$1" | cut -d' ' -f1; }
else
	fail "sha256sum or shasum is needed to check the download"
fi

# The latest-release page redirects to .../releases/tag/<tag>.
latest=$(curl -fsSLI -o /dev/null -w '%{url_effective}' "https://github.com/$repo/releases/latest") ||
	fail "could not find a release at https://github.com/$repo/releases"
tag=${latest##*/}
case "$tag" in
v*) ;;
*) fail "no release of $repo found yet" ;;
esac

current=
if [ -x "$bin" ]; then
	current=$("$bin" version 2>/dev/null || echo unknown)
fi
if [ "$current" = "$tag" ]; then
	say "trails $tag is already installed in $dest, the latest release."
	exit 0
fi

say "trails installer"
if [ -n "$current" ]; then
	say "  upgrade:     $current → $tag"
else
	say "  version:     $tag (latest release)"
fi
say "  platform:    $os/$arch"
say "  install to:  $bin"
if [ -z "$current" ]; then
	say "  then:        trails setup (Jira login, Claude Code registration)"
fi
ask "Continue?" y || {
	say "Nothing was changed."
	exit 0
}

archive="trails_${os}_${arch}.tar.gz"
url="https://github.com/$repo/releases/download/$tag"
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
trap 'exit 130' INT # dash runs the EXIT trap only on exit, not on a signal
trap 'exit 143' TERM

say "Downloading $archive…"
curl -fsSL -o "$tmp/$archive" "$url/$archive" || fail "download failed: $url/$archive"
curl -fsSL -o "$tmp/checksums.txt" "$url/checksums.txt" || fail "download failed: $url/checksums.txt"
want=$(awk -v f="$archive" '$2 == f { print $1 }' "$tmp/checksums.txt")
[ -n "$want" ] || fail "checksums.txt has no entry for $archive"
[ "$(sha "$tmp/$archive")" = "$want" ] || fail "checksum mismatch for $archive; nothing was installed"
say "Checksum OK."

tar -xzf "$tmp/$archive" -C "$tmp" trails
mkdir -p "$dest"
mv "$tmp/trails" "$bin.new" && chmod 755 "$bin.new" && mv "$bin.new" "$bin"
say "Installed $bin ($("$bin" version))."

case ":$PATH:" in
*":$dest:"*) ;;
*) say "Warning: $dest is not on your PATH; add it in your shell's startup file to run trails by name." ;;
esac

if [ -n "$current" ]; then
	ask "Run setup again (Jira login, Claude Code registration)?" n || exit 0
else
	say "Starting setup…"
fi
"$bin" setup </dev/tty
