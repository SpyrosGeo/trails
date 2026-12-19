# Plan: native Windows support, no admin needed

Agreed in a design review (2026-12-19). Three phases, done in order. Each phase is one reviewable change.

The Go code needs no change: `GOOS=windows go build` and `go test -c` already succeed. Opening a browser falls back to `rundll32.exe` (`actions.go` `openBrowser`), the clipboard library supports Windows, the config lives in the user's profile, and `exec.LookPath("claude")` finds `claude.exe` and `claude.cmd`. The work is packaging, install and docs.

Every phase:

- Is done only when `go test ./...` passes on Linux and, from phase A on, on Windows in CI.
- Is not committed unless the user asks.

Decided and out of scope:

- The config stays at `%USERPROFILE%\.config\trails\config.json`, the same `~/.config/trails` path as on Unix; `XDG_CONFIG_HOME` still wins. Not moved to `%APPDATA%`.
- The retry hint in `setup.go` (`claude mcp add ... '<exe>' mcp`) keeps its POSIX quoting. In PowerShell it works for paths with spaces; it breaks only on a path with a `'`, which `%LOCALAPPDATA%` paths rarely contain.
- No winget or Scoop manifest.
- The `herdr/` plugin stays Unix-only.

---

## Phase A: Windows builds and CI (`feat:` commit, then release)

### A1. `.goreleaser.yaml`

- `goos: [linux, darwin, windows]`, `goarch` stays `[amd64, arm64]`.
- Windows archives are zip, so `trails_windows_amd64.zip` and `trails_windows_arm64.zip` hold `trails.exe`:

  ```yaml
  archives:
    - formats: [tar.gz]
      format_overrides:
        - goos: windows
          formats: [zip]
  ```

- Check with `goreleaser release --snapshot --clean` locally if goreleaser is installed; otherwise the release job is the check.

### A2. `.github/workflows/test.yml`

- Matrix `os: [ubuntu-latest, windows-latest]`, `runs-on: ${{ matrix.os }}`; `go vet` and `go test` run on both.
- `release.yml` stays on Ubuntu: GoReleaser cross-compiles.
- Fix any test that fails on Windows only (likely suspects: path separators, file modes such as `0o600`, line endings). Tests that assert Unix file permissions are skipped on Windows with a one-line reason.

### A3. Release

- The commit is `feat: Windows builds`, so release-please opens a release PR. Merging it puts the Windows zips on the latest release, which phase B downloads.

---

## Phase B: `install.ps1`

Usage: `irm https://raw.githubusercontent.com/SpyrosGeo/trails/master/install.ps1 | iex`. Piping into `iex` is not blocked by the default execution policy.

### B1. Behavior, matching `install.sh`

1. Runs on Windows PowerShell 5.1 and PowerShell 7: no `??`, `&&` or ternaries; sets `[Net.ServicePointManager]::SecurityProtocol` to TLS 1.2; `Invoke-WebRequest -UseBasicParsing`.
2. Arch from `$env:PROCESSOR_ARCHITEW6432` when set (32-bit PowerShell on 64-bit Windows), else `$env:PROCESSOR_ARCHITECTURE` (`AMD64` → `amd64`, `ARM64` → `arm64`); anything else fails with the `go install` hint.
3. Finds the latest tag from the `/releases/latest` redirect; fails if it does not start with `v`.
4. Destination `$env:LOCALAPPDATA\Programs\trails\trails.exe`. If it exists and `trails version` prints the latest tag, says so and exits.
5. Prints version (or `upgrade: <current> → <tag>`), platform, destination and, on a first install, `then: trails setup`; asks `Continue? [Y/n]`. "Nothing was changed." on no. Output is ASCII (`->`, not `→`): Windows PowerShell 5.1 reads a file without a BOM as ANSI.
6. Downloads the zip and `checksums.txt` to a temp folder (removed at the end, also on error), compares `Get-FileHash -Algorithm SHA256` with the `checksums.txt` entry; on mismatch nothing is installed.
7. Extracts with `Expand-Archive`.
8. Upgrade while running: Windows does not allow overwriting a running `.exe` (a Claude Code session keeps `trails mcp` running), but allows renaming it. Rename `trails.exe` to `trails.exe.<random>.old` (unique, since an earlier `.old` may still be running), move the new one in (on failure, move the old one back, without hiding the first error). Every `trails.exe.*.old` not in use is deleted, before the swap and after it, ignoring errors.
9. PATH: if the folder is not in the user PATH, asks `Add <dir> to your PATH? [Y/n]`, then appends it to `HKCU\Environment` `Path` as `REG_EXPAND_SZ` (no admin). Not `[Environment]::SetEnvironmentVariable`: it would save existing entries such as `%USERPROFILE%\...` expanded. Setting and clearing a dummy user variable through .NET then tells Explorer the environment changed. Also adds it to `$env:Path` for this window. The "already installed" exit asks it too, so an earlier no is not final.
10. Runs `trails setup` on a first install; on an upgrade asks `Run setup again? [y/N]`. A failed setup fails the script. `TRAILS_SKIP_SETUP=1` skips it (for CI).
11. Prompts read with `[Console]::In.ReadLine()` so CI can answer them through piped stdin.

### B2. Checks

- `test.yml` Windows job:
  - `Invoke-ScriptAnalyzer -Path install.ps1 -ExcludeRule PSAvoidUsingWriteHost`, failing on any finding (PSScriptAnalyzer is on GitHub's Windows runners).
  - An answer of `n`, not the default, asserts "Nothing was changed" and no `trails.exe`, which proves piped answers reach the prompts.
  - A real install on Windows PowerShell 5.1 against the latest release with `LOCALAPPDATA` set to a temp folder and `TRAILS_SKIP_SETUP=1`, answers piped in; asserts `trails.exe version` prints a `v` tag and the user PATH holds the folder. The runner is thrown away, so the PATH is not restored.
  - A second run on PowerShell 7 asserts the "already installed" exit.
  - The upgrade path (rename while running) is not tested in CI: it needs an older release with Windows zips, which the first Windows release is not. Check it by hand after the second one.
- Manual check by the user on a real Windows machine after the change ships: install without admin, `o` opens a ticket in the browser, `y` copies a branch, `✓ ◐ ⚠` render in Windows Terminal, `trails setup` registers the MCP server with Claude Code. Results are recorded here.

---

## Phase C: README

- Badge: `runs on Linux | macOS | Windows`.
- Install: a "On Windows (PowerShell)" block with the `irm ... | iex` line, the install folder, and that it needs no admin.
- Without the installer: the Windows manual steps (download the zip and `checksums.txt`, `Get-FileHash`, `Expand-Archive` into `%LOCALAPPDATA%\Programs\trails`, add it to the user PATH, run `trails setup`).
- Config: `~/.config/trails/config.json` is `%USERPROFILE%\.config\trails\config.json` on Windows. Point out that the "readable only by you" wording relies on the profile folder's default permissions there.
