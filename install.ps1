# Installs or upgrades trails from its GitHub releases into %LOCALAPPDATA%\Programs\trails, then runs `trails setup`.
# Usage: irm https://raw.githubusercontent.com/SpyrosGeo/trails/master/install.ps1 | iex
# Needs no admin: it writes only to your user profile and your user PATH. Runs on Windows PowerShell 5.1 and PowerShell 7.

# A script block, not top-level code: with `irm | iex` the code runs in the caller's session, where `exit` would close the window.
& {
	$ErrorActionPreference = 'Stop'
	$ProgressPreference = 'SilentlyContinue' # the progress bar makes Invoke-WebRequest many times slower on 5.1
	[Net.ServicePointManager]::SecurityProtocol = [Net.ServicePointManager]::SecurityProtocol -bor [Net.SecurityProtocolType]::Tls12

	if ($env:OS -ne 'Windows_NT') { throw 'install.ps1 is for Windows; on Linux and macOS use install.sh' }

	$repo = 'SpyrosGeo/trails'
	$dest = Join-Path $env:LOCALAPPDATA 'Programs\trails'
	$bin = Join-Path $dest 'trails.exe'

	# Read-Answer QUESTION DEFAULT(y|n): $true on yes. Reads stdin, so CI can pipe the answers in; no input means the default.
	function Read-Answer([string]$question, [string]$default) {
		$hint = if ($default -eq 'y') { '[Y/n]' } else { '[y/N]' }
		Write-Host "$question $hint " -NoNewline
		$answer = [Console]::In.ReadLine() # $null at the end of piped input
		if (-not $answer) { $answer = $default }
		return $answer -match '^(y|yes)$'
	}

	# Add-ToPath offers to put $dest on the user PATH, unless it is there already.
	function Add-ToPath {
		# The registry, not [Environment]::SetEnvironmentVariable: that one would save the PATH with entries such as %USERPROFILE% expanded.
		$key = [Microsoft.Win32.Registry]::CurrentUser.CreateSubKey('Environment') # opens it for writing, or creates it
		try {
			$userPath = [string]$key.GetValue('Path', '', 'DoNotExpandEnvironmentNames')
			$entries = $userPath -split ';' | Where-Object { $_ } | ForEach-Object { [Environment]::ExpandEnvironmentVariables($_).TrimEnd('\') }
			if ($entries -notcontains $dest) {
				if (Read-Answer "Add $dest to your PATH, so you can run trails by name?" 'y') {
					$key.SetValue('Path', (($userPath.TrimEnd(';'), $dest) -join ';').TrimStart(';'), 'ExpandString')
					# Setting a variable through .NET tells running programs, such as Explorer, that the environment changed.
					[Environment]::SetEnvironmentVariable('TRAILS_INSTALL', '1', 'User')
					[Environment]::SetEnvironmentVariable('TRAILS_INSTALL', $null, 'User')
					$env:Path = "$env:Path;$dest"
					Write-Host "Added $dest to your PATH; this window and terminals opened from now on can run trails."
				} else {
					Write-Host "Warning: $dest is not on your PATH; run trails as $bin."
				}
			}
		} finally {
			$key.Close()
		}
	}

	# 32-bit PowerShell on 64-bit Windows reports x86 in PROCESSOR_ARCHITECTURE and the real one in PROCESSOR_ARCHITEW6432.
	$cpu = if ($env:PROCESSOR_ARCHITEW6432) { $env:PROCESSOR_ARCHITEW6432 } else { $env:PROCESSOR_ARCHITECTURE }
	switch ($cpu) {
		'AMD64' { $arch = 'amd64' }
		'ARM64' { $arch = 'arm64' }
		default { throw "no build for $cpu; build from source with: go install github.com/$repo@latest" }
	}

	# The latest-release page redirects to .../releases/tag/<tag>.
	try {
		$req = [Net.WebRequest]::Create("https://github.com/$repo/releases/latest")
		$req.Method = 'HEAD'
		$resp = $req.GetResponse()
		$tag = $resp.ResponseUri.Segments[-1]
		$resp.Close()
	} catch {
		throw "could not find a release at https://github.com/$repo/releases"
	}
	if ($tag -notlike 'v*') { throw "no release of $repo found yet" }

	$current = ''
	if (Test-Path $bin) {
		try { $current = (& $bin version 2>$null | Out-String).Trim() } catch { $current = 'unknown' }
		if (-not $current) { $current = 'unknown' }
	}
	if ($current -eq $tag) {
		Write-Host "trails $tag is already installed in $dest, the latest release."
		Add-ToPath # a no to the PATH question on an earlier install is asked again
		return
	}

	Write-Host 'trails installer'
	if ($current) { Write-Host "  upgrade:     $current -> $tag" } else { Write-Host "  version:     $tag (latest release)" }
	Write-Host "  platform:    windows/$arch"
	Write-Host "  install to:  $bin"
	if (-not $current) { Write-Host '  then:        trails setup (Jira login, Claude Code registration)' }
	if (-not (Read-Answer 'Continue?' 'y')) {
		Write-Host 'Nothing was changed.'
		return
	}

	$archive = "trails_windows_$arch.zip"
	$url = "https://github.com/$repo/releases/download/$tag"
	$tmp = Join-Path ([IO.Path]::GetTempPath()) ('trails-' + [guid]::NewGuid().ToString('N'))
	New-Item -ItemType Directory $tmp | Out-Null
	try {
		Write-Host "Downloading $archive..."
		foreach ($f in $archive, 'checksums.txt') {
			try { Invoke-WebRequest -UseBasicParsing -Uri "$url/$f" -OutFile (Join-Path $tmp $f) }
			catch { throw "download failed: $url/$f" }
		}
		$want = Get-Content (Join-Path $tmp 'checksums.txt') |
			ForEach-Object { $hash, $name = -split $_; if ($name -eq $archive) { $hash } } |
			Select-Object -First 1
		if (-not $want) { throw "checksums.txt has no entry for $archive" }
		if ((Get-FileHash -Algorithm SHA256 (Join-Path $tmp $archive)).Hash -ne $want) {
			throw "checksum mismatch for $archive; nothing was installed"
		}
		Write-Host 'Checksum OK.'

		Expand-Archive -Path (Join-Path $tmp $archive) -DestinationPath (Join-Path $tmp 'x')
		$new = Join-Path $tmp 'x\trails.exe'
		if (-not (Test-Path $new)) { throw "$archive holds no trails.exe" }

		New-Item -ItemType Directory -Force $dest | Out-Null
		# Windows will not overwrite a running .exe (a Claude Code session keeps `trails mcp` running), but it will rename one.
		# Each old copy gets its own name, since an earlier one may still be running; every install deletes those no longer in use.
		Get-ChildItem $dest -Filter 'trails.exe.*.old' | Remove-Item -Force -ErrorAction SilentlyContinue
		$old = $null
		if (Test-Path $bin) {
			$old = "$bin.$([guid]::NewGuid().ToString('N').Substring(0, 8)).old"
			Move-Item $bin $old
		}
		try {
			Move-Item $new $bin
		} catch {
			if ($old) {
				# keep the working copy; a failure here must not hide why the move failed
				try { Move-Item $old $bin } catch { Write-Host "Could not put back the old copy; rename $old to trails.exe." }
			}
			throw
		}
		if ($old) { Remove-Item $old -Force -ErrorAction SilentlyContinue } # fails while it is running; the next install retries
	} finally {
		Remove-Item $tmp -Recurse -Force -ErrorAction SilentlyContinue
	}
	Write-Host "Installed $bin ($(& $bin version))."

	Add-ToPath

	if ($env:TRAILS_SKIP_SETUP -eq '1') { return }
	if ($current) {
		if (-not (Read-Answer 'Run setup again (Jira login, Claude Code registration)?' 'n')) { return }
	} else {
		Write-Host 'Starting setup...'
	}
	& $bin setup
	if ($LASTEXITCODE) { throw "trails setup failed (exit $LASTEXITCODE)" }
}
