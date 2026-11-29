# roost Windows installer: gets a Windows PC ready for roost, then runs the
# Linux installer inside WSL. Run it in PowerShell (no admin needed):
#
#   irm https://raw.githubusercontent.com/CemOlmez/roost/main/install.ps1 | iex
#
# What it does, asking before each change:
#   1. checks Windows, virtualization and the network
#   2. installs WSL if it's missing (one admin prompt, then a restart; it
#      carries on by itself after you log back in)
#   3. installs Ubuntu if you have no Linux yet, or lets you pick which
#      existing one roost should use
#   4. installs roost inside it and runs `roost init`, restarting WSL for you
#      when a step needs that
#
# Safe to re-run. Environment:
#   ROOST_DISTRO=<name>   use this WSL distro without asking
#   ROOST_VERSION=vX.Y.Z  install that release instead of the latest
#   ROOST_DRY_RUN=1       check and explain only; change nothing
#
# Kept ASCII-only and Windows PowerShell 5.1 compatible. Everything runs inside
# a script block, so `return` ends the installer without closing the window
# and nothing leaks into the caller's session when run via `iex`.

& {
    $ErrorActionPreference = 'Stop'
    Set-StrictMode -Version 3

    $repo = 'CemOlmez/roost'
    $selfUrl = "https://raw.githubusercontent.com/$repo/main/install.ps1"
    $shUrl = "https://raw.githubusercontent.com/$repo/main/install.sh"
    $lxss = 'HKCU:\Software\Microsoft\Windows\CurrentVersion\Lxss'
    $runOnce = 'HKCU:\Software\Microsoft\Windows\CurrentVersion\RunOnce'
    $dry = $env:ROOST_DRY_RUN -eq '1'
    $exitRestart = 3 # roost's exit code for "restart WSL, then run init again"

    function Heading([string]$s) { Write-Host ''; Write-Host $s -ForegroundColor White }
    function Ok([string]$s) { Write-Host "  [ok] $s" -ForegroundColor Green }
    function Todo([string]$s) { Write-Host "  [  ] $s" -ForegroundColor Yellow }
    function Bad([string]$s) { Write-Host "  [!!] $s" -ForegroundColor Red }
    function Hint([string]$s) { Write-Host "       $s" -ForegroundColor DarkGray }

    function Read-YesNo([string]$question, [bool]$default = $true) {
        $suffix = if ($default) { '[Y/n]' } else { '[y/N]' }
        $ans = Read-Host "  $question $suffix"
        if ([string]::IsNullOrWhiteSpace($ans)) { return $default }
        return $ans.Trim().ToLower().StartsWith('y')
    }

    # Change runs $action unless this is a dry run.
    function Change([string]$what, [scriptblock]$action) {
        if ($dry) { Hint "(dry run) would: $what"; return }
        & $action
    }

    function Test-Wsl {
        & wsl.exe --status *> $null
        return $LASTEXITCODE -eq 0
    }

    # Distros come from the registry, not `wsl -l`: its output is UTF-16 and
    # localized. Container-engine distros are not places to work, so skip them.
    function Get-WslDistro {
        if (-not (Test-Path $lxss)) { return @() }
        $default = (Get-ItemProperty $lxss -ErrorAction SilentlyContinue).PSObject.Properties['DefaultDistribution']
        $defaultId = if ($default) { $default.Value } else { '' }
        $list = foreach ($k in Get-ChildItem $lxss) {
            $p = Get-ItemProperty $k.PSPath
            $name = $p.PSObject.Properties['DistributionName']
            if (-not $name -or $name.Value -match '^(docker-desktop|rancher-desktop|podman)') { continue }
            $ver = $p.PSObject.Properties['Version']
            $uid = $p.PSObject.Properties['DefaultUid']
            [pscustomobject]@{
                Name      = $name.Value
                Version   = if ($ver) { [int]$ver.Value } else { 2 }
                Uid       = if ($uid) { [int]$uid.Value } else { 0 }
                IsDefault = $k.PSChildName -eq $defaultId
            }
        }
        return @($list)
    }

    # Get-DistroOutput runs a sh script inside the distro and returns its trimmed output.
    # --exec skips the login shell (which would expand $VARS first), and the
    # scripts avoid double quotes, which PowerShell 5.1 passes to native
    # programs unescaped.
    function Get-DistroOutput([string]$distro, [string]$script) {
        $out = & wsl.exe -d $distro --exec sh -c $script 2>$null
        return (($out | Out-String).Trim())
    }

    function Resume-AfterLogon {
        $cmd = "powershell.exe -NoExit -ExecutionPolicy Bypass -Command `"irm $selfUrl | iex`""
        New-Item -Path $runOnce -Force | Out-Null
        Set-ItemProperty -Path $runOnce -Name 'roost-install' -Value $cmd
    }

    Write-Host ''
    Write-Host 'roost - your dev box, reachable from anywhere' -ForegroundColor White
    Write-Host '  This gets Windows ready (WSL + Ubuntu), then hands over to roost init.'
    Write-Host '  It asks before every change. Have these ready, roost will ask for them later:'
    Hint '- a Claude subscription (Pro or Max) and a free Tailscale account (tailscale.com)'
    Hint '- on your phone: the Claude and Tailscale apps, signed in'
    if ($dry) { Write-Host '  DRY RUN: nothing will be changed.' -ForegroundColor Cyan }

    # 1. This machine --------------------------------------------------------
    Heading 'Windows'
    if ($env:OS -ne 'Windows_NT') { Bad 'This is for Windows. On Linux run install.sh instead.'; return }
    $build = [Environment]::OSVersion.Version.Build
    if ($build -lt 19041) {
        Bad "Windows build $build is too old for WSL2. Update to Windows 10 2004 (build 19041) or newer, or Windows 11."
        return
    }
    Ok "Windows build $build"

    $cs = Get-CimInstance Win32_ComputerSystem
    $isLaptop = $cs.PCSystemType -eq 2
    $cpu = Get-CimInstance Win32_Processor | Select-Object -First 1
    if ($cs.HypervisorPresent -or $cpu.VirtualizationFirmwareEnabled) {
        Ok 'CPU virtualization is on'
    } else {
        Todo 'CPU virtualization looks off (WSL2 needs it)  [your action]'
        Hint 'Turn on "Intel VT-x" / "Intel Virtualization Technology" or "AMD SVM" in the BIOS.'
        Hint "Motherboard: $((Get-CimInstance Win32_BaseBoard).Manufacturer) $((Get-CimInstance Win32_BaseBoard).Product)"
    }

    # NdisPhysicalMedium 14 = Ethernet (802.3); numeric, so it isn't localized.
    $wired = @(Get-NetAdapter -Physical -ErrorAction SilentlyContinue |
            Where-Object { $_.Status -eq 'Up' -and $_.NdisPhysicalMedium -eq 14 })
    if ($wired.Count -gt 0) {
        Ok "Wired network ($($wired[0].Name))"
    } elseif ($isLaptop) {
        Ok 'Network (Wi-Fi is fine for a laptop)'
    } else {
        Todo 'No Ethernet cable connected  [recommended for the box]'
        Hint 'Wi-Fi works, but a cable is more reliable and needed later for wake-on-LAN.'
    }

    # 2. WSL -----------------------------------------------------------------
    Heading 'WSL'
    if (Test-Wsl) {
        Ok 'WSL is installed'
        & wsl.exe --version *> $null
        if ($LASTEXITCODE -ne 0) {
            Todo 'WSL is the old built-in version'
            if (Read-YesNo 'Update WSL now?') { Change 'wsl --update' { & wsl.exe --update } }
        }
    } else {
        Todo 'WSL is not installed'
        Hint 'Installing it needs one admin prompt (UAC) and then a Windows restart.'
        if (-not (Read-YesNo 'Install WSL now?')) { Hint "Run this again when you're ready."; return }
        Change 'install WSL as admin (wsl --install --no-distribution)' {
            $p = Start-Process wsl.exe -ArgumentList '--install', '--no-distribution' -Verb RunAs -Wait -PassThru
            if ($p.ExitCode -ne 0) { throw "wsl --install failed (exit $($p.ExitCode)). Try it yourself in an admin PowerShell: wsl --install" }
        }
        Ok 'WSL installed'
        Hint 'Windows needs a restart to finish. After you log back in, this installer opens again by itself.'
        Change 'resume after the next logon (HKCU RunOnce)' { Resume-AfterLogon }
        if (Read-YesNo 'Restart Windows now?') { Change 'restart Windows' { Restart-Computer } }
        else { Hint 'Restart whenever you like; this continues after you log back in.' }
        return
    }

    # 3. Which Linux ---------------------------------------------------------
    Heading 'Linux (WSL distro)'
    $distros = @(Get-WslDistro)
    $distro = $null
    if ($env:ROOST_DISTRO) {
        $distro = @($distros | Where-Object { $_.Name -eq $env:ROOST_DISTRO })[0]
        if (-not $distro) { Bad "No WSL distro named '$($env:ROOST_DISTRO)'."; return }
    } elseif ($distros.Count -eq 0) {
        Todo 'No Linux installed yet'
        Hint 'Ubuntu will ask you to create a username and password:'
        Hint "- use the SAME username on every machine (suggestion: $($env:USERNAME.ToLower() -replace '[^a-z0-9_-]', ''))"
        Hint '- remember the password: it is the sudo password roost asks for'
        Hint '- when you see a prompt like  you@PC:~$  type  exit  to come back here'
        if (-not (Read-YesNo 'Install Ubuntu now?')) { return }
        Change 'wsl --install -d Ubuntu' { & wsl.exe --install -d Ubuntu }
        if ($dry) { return }
        $distros = @(Get-WslDistro)
        if ($distros.Count -eq 0) { Bad "Ubuntu didn't finish installing. Run this again."; return }
        $distro = $distros[0]
    } elseif ($distros.Count -eq 1) {
        $distro = $distros[0]
    } else {
        Write-Host '  You have more than one Linux. Which one should be roost''s?'
        Hint 'roost sets up only the one you pick; the others are not touched.'
        for ($i = 0; $i -lt $distros.Count; $i++) {
            $mark = if ($distros[$i].IsDefault) { ' (default)' } else { '' }
            Write-Host ("    {0}) {1}{2}" -f ($i + 1), $distros[$i].Name, $mark)
        }
        $def = [array]::IndexOf(@($distros | ForEach-Object { $_.IsDefault }), $true) + 1
        if ($def -lt 1) { $def = 1 }
        $ans = Read-Host "  Number [$def]"
        $n = if ([string]::IsNullOrWhiteSpace($ans)) { $def } else { [int]$ans }
        if ($n -lt 1 -or $n -gt $distros.Count) { Bad "No option $n."; return }
        $distro = $distros[$n - 1]
    }
    $name = $distro.Name
    Ok "Using $name"

    if (-not $distro.IsDefault -and $distros.Count -gt 1) {
        if (Read-YesNo "Make $name the one that opens when you type wsl?") {
            Change "wsl --set-default $name" { & wsl.exe --set-default $name }
        }
    }
    if ($distro.Version -ne 2) {
        Todo "$name runs on WSL 1; roost needs WSL 2"
        if (-not (Read-YesNo "Convert $name to WSL 2 now? (takes a few minutes)")) { return }
        Change "wsl --set-version $name 2" { & wsl.exe --set-version $name 2 }
    }
    if ($distro.Uid -eq 0) {
        Bad "$name logs in as root. roost needs a normal user with sudo."
        Hint "Create one:  wsl -d $name -u root adduser <name>   then   wsl -d $name -u root usermod -aG sudo <name>"
        Hint "Make it the default: add  [user]  default=<name>  to /etc/wsl.conf, run  wsl --terminate $name, then run this again."
        return
    }
    $os = Get-DistroOutput $name '. /etc/os-release && echo $ID $ID_LIKE'
    if ($os -notmatch 'ubuntu|debian') {
        Todo "$name isn't Ubuntu or Debian ($os); roost is tested on Ubuntu"
        if (-not (Read-YesNo 'Continue anyway?' $false)) { return }
    }
    $user = Get-DistroOutput $name 'id -un'
    Ok "Linux user: $user"
    Hint 'Use this same username on your other machines (roost attach relies on it).'

    # 4. roost ---------------------------------------------------------------
    Heading 'roost'
    $env_ = ''
    if ($env:ROOST_VERSION) {
        if ($env:ROOST_VERSION -notmatch '^v\d+\.\d+\.\d+(-[0-9A-Za-z.]+)?$') { Bad "ROOST_VERSION must look like v0.2.0"; return }
        $env_ = "ROOST_VERSION=$($env:ROOST_VERSION) "
    }
    $install = "curl -fsSL --proto '=https' --tlsv1.2 $shUrl | ${env_}sh"
    $init = '$HOME/.local/bin/roost init'
    if ($dry) {
        Hint "(dry run) would run inside ${name}: $install"
        Hint '(dry run) then roost init asks its questions and sets up the rest'
        return
    }

    Write-Host "  Installing roost inside $name, then starting roost init..."
    & wsl.exe -d $name --cd '~' --exec sh -c $install
    $code = $LASTEXITCODE
    for ($i = 0; $i -lt 3 -and $code -eq $exitRestart; $i++) {
        Heading "Restarting $name so the change takes effect..."
        & wsl.exe --terminate $name | Out-Null
        Start-Sleep -Seconds 3
        & wsl.exe -d $name --cd '~' --exec sh -c $init
        $code = $LASTEXITCODE
    }

    Write-Host ''
    if ($code -eq 0) {
        Write-Host 'Done. This machine is set up.' -ForegroundColor Green
        Hint "Open $name from the Start menu any time; run  roost doctor  to check everything."
    } else {
        Write-Host 'roost stopped with things that need you (see above).' -ForegroundColor Yellow
        Hint "Do them, then run this installer again, or open $name and run:  roost init"
    }
}
