// Launch packaged adapters in the selected environment. Keep setup output off stdout,
// where the adapter must exclusively speak JSON-RPC.
const unix = String.raw`set -eu
root="${"$"}{XDG_CACHE_HOME:-$HOME/.cache}/agentos/acp"
target="$root/$ACP_CACHE_KEY"
mkdir -p "$root"
if [ ! -f "$target/$ACP_BINARY" ]; then
  stage="$(mktemp -d "$root/.adapter.XXXXXX")"
  trap 'rm -rf "$stage"' EXIT
  curl -fsSL --proto '=https' --proto-redir '=https' --max-time 600 \
    -o "$stage/archive" "$ACP_ARCHIVE"
  if [ -n "$ACP_SHA256" ]; then
    if command -v sha256sum >/dev/null 2>&1; then actual="$(sha256sum "$stage/archive")"
    else actual="$(shasum -a 256 "$stage/archive")"; fi
    if [ "${"$"}{actual%% *}" != "$ACP_SHA256" ]; then echo 'ACP archive SHA-256 mismatch' >&2; exit 1; fi
  fi
  mkdir "$stage/package"
  case "$ACP_FORMAT" in
    zip) unzip -q "$stage/archive" -d "$stage/package" >&2 ;;
    tar) tar -xf "$stage/archive" -C "$stage/package" >&2 ;;
    raw) mkdir -p "$(dirname "$stage/package/$ACP_BINARY")"
         mv "$stage/archive" "$stage/package/$ACP_BINARY"
         chmod u+x "$stage/package/$ACP_BINARY" ;;
  esac
  if [ ! -x "$stage/package/$ACP_BINARY" ]; then echo 'ACP executable missing in the package' >&2; exit 1; fi
  # Publish the fully prepared package without replacing another concurrent install.
  install="$(mktemp -d "$root/.installed.XXXXXX")"
  mv "$stage/package" "$install/package"
  if ! ln -sn "$install/package" "$target" 2>/dev/null; then rm -rf "$install"; fi
  rm -rf "$stage"
  trap - EXIT
fi
unset ACP_CACHE_KEY ACP_ARCHIVE ACP_SHA256 ACP_FORMAT
binary="$target/$ACP_BINARY"
unset ACP_BINARY
exec "$binary" "$@"`;

const windows = String.raw`
$ErrorActionPreference = 'Stop'
$root = Join-Path ([Environment]::GetFolderPath('LocalApplicationData')) 'AgentOS\acp'
$target = Join-Path $root $env:ACP_CACHE_KEY
$binary = Join-Path $target $env:ACP_BINARY
if (!(Test-Path -LiteralPath $binary -PathType Leaf)) {
  $stage = Join-Path $root ('.adapter.' + [Guid]::NewGuid().ToString('N'))
  $package = Join-Path $stage 'package'
  $archive = Join-Path $stage 'archive'
  [void][IO.Directory]::CreateDirectory($package)
  try {
    & curl.exe -fsSL --proto '=https' --proto-redir '=https' --max-time 600 -o $archive $env:ACP_ARCHIVE
    if ($LASTEXITCODE -ne 0) { throw 'ACP archive download failed' }
    if ($env:ACP_SHA256 -and (Get-FileHash -LiteralPath $archive -Algorithm SHA256).Hash -ne $env:ACP_SHA256) {
      throw 'ACP archive SHA-256 mismatch'
    }
    $entry = Join-Path $package $env:ACP_BINARY
    if ($env:ACP_FORMAT -eq 'raw') {
      [void][IO.Directory]::CreateDirectory([IO.Path]::GetDirectoryName($entry))
      [IO.File]::Move($archive, $entry)
    } else {
      & tar.exe -xf $archive -C $package | Out-Null
      if ($LASTEXITCODE -ne 0) { throw 'ACP archive extraction failed' }
    }
    if (!(Test-Path -LiteralPath $entry -PathType Leaf)) { throw 'ACP executable missing in the package' }
    try { [IO.Directory]::Move($package, $target) }
    catch { if (!(Test-Path -LiteralPath $binary -PathType Leaf)) { throw } }
  } finally { [IO.Directory]::Delete($stage, $true) }
}
$argv = @()
if ($env:ACP_ARGS) { $argv = @(ConvertFrom-Json -InputObject $env:ACP_ARGS) }
foreach ($key in @('ACP_ARCHIVE', 'ACP_SHA256', 'ACP_CACHE_KEY', 'ACP_FORMAT', 'ACP_BINARY', 'ACP_ARGS')) {
  Remove-Item -LiteralPath "Env:$key" -ErrorAction SilentlyContinue
}
# ProcessStartInfo keeps the adapter directly connected to the original stdio pipes.
if ($binary.EndsWith('.cmd', [StringComparison]::OrdinalIgnoreCase)) { & $binary @argv; exit $LASTEXITCODE }
$startArgs = @{ FilePath = $binary; NoNewWindow = $true; PassThru = $true; Wait = $true }
if ($argv.Count -gt 0) { $startArgs.ArgumentList = Join-WindowsArguments $argv }
$process = Start-Process @startArgs
exit $process.ExitCode
`;

// PowerShell's Start-Process takes a single command-line string. Apply the Windows
// argv quoting rules before joining to preserve empty arguments, quotes and spaces.
const windowsQuote = String.raw`
function Join-WindowsArguments {
  param([object[]]$items)
  return (($items | ForEach-Object {
    $escaped = [string]$_ -replace '(\\*)"', '$1$1\"' -replace '(\\+)$', '$1$1'
    '"' + $escaped + '"'
  }) -join ' ')
}
`;

export function binaryLaunch(agent, entry, platform, args, env) {
  const url = new URL(entry.archive);
  const binary = entry.cmd.replaceAll('\\', '/').replace(/^\.\//, '');
  const sha = (entry.sha256 || '').toLowerCase();
  if (url.protocol !== 'https:' || url.username || url.password ||
      !binary || binary.split('/').some(part => !part || part === '.' || part === '..' || /[:\0]/.test(part)) ||
      (sha && !/^[a-f\d]{64}$/.test(sha))) throw new Error('Invalid ACP binary package');
  const archive = url.pathname.toLowerCase();
  const format = archive.endsWith('.zip') ? 'zip' :
    /\.(?:tar(?:\.gz|\.bz2)?|tgz|tbz2)$/.test(archive) ? 'tar' : 'raw';
  const cacheKey = [agent.id, agent.version, platform, sha.slice(0, 16)].join('_');
  if (!/^[a-zA-Z\d_.-]{1,160}$/.test(cacheKey)) throw new Error('Invalid ACP binary package version');
  const vars = {
    ...env, ACP_ARCHIVE: url.href, ACP_BINARY: binary, ACP_SHA256: sha, ACP_FORMAT: format,
    ACP_CACHE_KEY: cacheKey,
  };
  if (platform.startsWith('windows-')) {
    const source = windowsQuote + windows;
    const encoded = btoa([...source].map(ch => ch + '\0').join(''));
    return { cmd: ['powershell.exe', '-NoProfile', '-NonInteractive', '-EncodedCommand', encoded],
      env: { ...vars, ACP_ARGS: JSON.stringify(args) } };
  }
  return { cmd: ['sh', '-c', unix, 'agentos-acp', ...args], env: vars };
}

export function terminalLaunch(launch, platform, args, variables) {
  const env = { ...launch.env, ...variables };
  if (platform?.startsWith('windows-')) {
    env.ACP_ARGS = JSON.stringify([...JSON.parse(launch.env.ACP_ARGS), ...args]);
    return { cmd: launch.cmd, env };
  }
  return { cmd: [...launch.cmd, ...args], env };
}
