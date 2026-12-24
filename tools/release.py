#!/usr/bin/env python3
"""Publish one verified main batch; retain independent platform results."""
import argparse
import fcntl
import hashlib
import json
import os
from pathlib import Path
import plistlib
import re
import subprocess
import sys
import zipfile
from datetime import datetime
from zoneinfo import ZoneInfo

ROOT = Path(__file__).resolve().parents[1]
NOT_REQUIRED = {'not_required', 'not_required_by_behavior_change'}
DELIVERED = {'published', 'published_remote_verified', 'published_previous_release', 'delivered'} | NOT_REQUIRED


def delivery_complete(row):
    platforms = ['android', 'macos', 'ios', 'server']
    # A missing windows field is not a pending Windows delivery. Older rows
    # predate that platform and must stay complete on their original ends.
    for platform in ('windows', 'linux'):
        if platform in row:
            platforms.append(platform)
    return all(row.get(platform) in DELIVERED for platform in platforms)


def delivery_batch(delivery, version, source_sha=None):
    current = delivery.get('pending_new_batch', {})
    if current.get('version') == version and (source_sha is None or current.get('source_sha') == source_sha):
        return current, True
    previous = delivery.get('completed_batches', {}).get(version, {}).get('batch', {})
    if previous.get('version') == version and (source_sha is None or previous.get('source_sha') == source_sha):
        return previous, False
    return None, False


def batch_delivery_complete(delivery, batch):
    return (all(delivery['issues'][str(number)]['delivery_complete'] for number in batch['issues'])
            and all(extra.get('status') in DELIVERED
                    for extra in batch.get('additional_platforms', {}).values()))


def read_json(path, default=None):
    return json.loads(Path(path).read_text()) if Path(path).exists() else default


def write_json(path, value):
    path = Path(path)
    path.parent.mkdir(parents=True, exist_ok=True)
    temp = path.with_suffix('.tmp')
    with temp.open('w') as stream:
        os.chmod(temp, 0o600)
        json.dump(value, stream, ensure_ascii=False, indent=2)
        stream.write('\n')
    temp.replace(path)


def sha256(path):
    with Path(path).open('rb') as stream:
        return hashlib.file_digest(stream, 'sha256').hexdigest()


def validate_macos_zip(path):
    """Finder needs both the app icon resource and its plist reference."""
    try:
        with zipfile.ZipFile(path) as archive:
            info = plistlib.loads(archive.read('zwai.app/Contents/Info.plist'))
            if info.get('CFBundleIconFile') != 'AppIcon.icns':
                raise ValueError('macOS installer does not select its Finder icon')
            icon = archive.read('zwai.app/Contents/Resources/AppIcon.icns')
            if len(icon) < 8 or icon[:4] != b'icns' or int.from_bytes(icon[4:8], 'big') != len(icon):
                raise ValueError('macOS installer has an invalid Finder icon')
            offset, large_png = 8, False
            while offset < len(icon):
                if offset + 8 > len(icon):
                    raise ValueError('macOS installer has an invalid Finder icon')
                size = int.from_bytes(icon[offset + 4:offset + 8], 'big')
                if size < 8 or offset + size > len(icon):
                    raise ValueError('macOS installer has an invalid Finder icon')
                if icon[offset:offset + 4] == b'ic10':
                    image = icon[offset + 8:offset + size]
                    large_png = (image[:8] == b'\x89PNG\r\n\x1a\n' and image[12:16] == b'IHDR'
                                 and int.from_bytes(image[16:20], 'big') == 1024
                                 and int.from_bytes(image[20:24], 'big') == 1024)
                offset += size
            if not large_png:
                raise ValueError('macOS installer has no 1024px Finder icon')
    except (KeyError, zipfile.BadZipFile, plistlib.InvalidFileException) as error:
        raise ValueError('macOS installer is missing a valid Finder icon or Info.plist') from error


def version_code(version):
    if not re.fullmatch(r'\d+\.\d+\.\d+', version):
        raise ValueError('VERSION must be major.minor.patch')
    major, minor, patch = map(int, version.split('.'))
    code = major * 10000 + minor * 100 + patch
    if minor >= 100 or patch >= 100 or not 0 < code <= 2100000000:
        raise ValueError('Version cannot map uniquely to the existing mobile build-number scheme')
    return str(code)


def run(args, *, cwd=ROOT, env=None):
    # Do not print argv: altool's API identifiers and signing arguments stay private.
    result = subprocess.run(args, cwd=cwd, env=env, text=True, capture_output=True)
    if result.returncode:
        raise RuntimeError(f'{Path(args[0]).name} failed (exit {result.returncode}); no success recorded')
    return (result.stdout or result.stderr).strip()


def urgent_release_reason(value):
    if value is None:
        return None
    if not isinstance(value, str) or not value.strip():
        raise ValueError('Urgent release reason must not be blank')
    return value.strip()


def allocated_unpublished_source(root, version, source_sha, delivery, platforms):
    """Validate the existing allocation, not later main work, before recovery."""
    batch = delivery.get('pending_new_batch', {})
    work = batch.get('finalized_workset', {})
    issues, required = batch.get('issues'), batch.get('platforms_to_release')
    if (batch.get('version') != version or batch.get('source_sha') != source_sha
            or batch.get('version_locked') is not False
            or batch.get('qualified_for_new_release') is not True
            or not isinstance(issues, list) or (not issues and not batch.get('additional_platforms'))
            or any(type(number) is not int or number <= 0 for number in issues)
            or len(issues) != len(set(issues))
            or not isinstance(required, list) or not required
            or any(not isinstance(p, str) or p not in {'macos', 'android', 'ios', 'windows', 'linux'} for p in required)
            or len(required) != len(set(required))
            or not isinstance(work, dict)
            or 'active_issue' not in delivery or delivery['active_issue'] is not None
            or work.get('source_sha') != source_sha or 'active_issue' not in work
            or work['active_issue'] is not None
            or work.get('issues') != issues
            or work.get('platforms_to_release') != required
            or not set(platforms) <= set(required)):
        raise ValueError('Older unpublished source requires its exact qualified allocated workset')
    try:
        allocated = datetime.fromisoformat(batch.get('allocated_at', ''))
        if allocated.tzinfo is None:
            raise ValueError('Allocation timestamp has no timezone')
    except (TypeError, ValueError) as error:
        raise ValueError('Allocated source needs a valid allocation timestamp') from error
    scopes = batch.get('required_scope_source_shas')
    if (not isinstance(scopes, list) or not scopes
            or any(not isinstance(sha, str) or not re.fullmatch(r'[0-9a-f]{40}', sha) for sha in scopes)
            or len(scopes) != len(set(scopes))
            or ('required_scope_source_shas' in work and work['required_scope_source_shas'] != scopes)):
        raise ValueError('Allocated source needs its complete frozen scope identities')
    sources, explained = set(scopes), set()
    extra = batch.get('additional_platforms', {})
    if not isinstance(extra, dict):
        raise ValueError('Allocated additional platform scope is malformed')
    for platform, scope in extra.items():
        if platform not in required or not isinstance(scope, dict):
            raise ValueError('Allocated additional platform is outside its workset')
        direct, inherited = scope.get('source_shas', []), scope.get('inherited_source_shas', [])
        if (not isinstance(direct, list) or not isinstance(inherited, list) or not (direct or inherited)
                or any(not isinstance(sha, str) or sha not in sources for sha in direct + inherited)):
            raise ValueError('Allocated scope omits an additional platform source')
        explained.update(direct + inherited)
    for number in issues:
        row = delivery.get('issues', {}).get(str(number), {})
        if not isinstance(row, dict) or row.get('code') != 'verified_integrated_and_pushed':
            raise ValueError('Allocated Issue has not completed source integration acceptance')
        source = row.get('fix_sha') or row.get('main_sha') or row.get('source_sha')
        if not isinstance(source, str) or not re.fullmatch(r'[0-9a-f]{40}', source):
            raise ValueError('Allocated Issue is missing an exact source identity')
        explained.add(source)
    if sources != explained:
        raise ValueError('Allocated scope identities do not match Issues and additional platforms')
    if set(required) != set(batch_platforms(version, pending_only=False, delivery=delivery)):
        raise ValueError('Allocated platform scope omits accepted Issue or additional behavior')
    for source in sorted(sources):
        run(['git', 'merge-base', '--is-ancestor', source, source_sha], cwd=root)


def check_release_models(root, source_sha):
    print(f'Running the full model-check suite for {source_sha}', flush=True)
    try:
        subprocess.run([sys.executable, '-B', '-u', 'tools/model_check.py', '--fetch'], cwd=root, check=True)
    except subprocess.CalledProcessError as error:
        raise ValueError(f'Full model-check failed for {source_sha} (exit {error.returncode})') from error
    if (run(['git', 'status', '--porcelain'], cwd=root)
            or run(['git', 'rev-parse', 'HEAD'], cwd=root) != source_sha):
        raise ValueError('Release source changed during model-check')


def source_preflight(root, version, platforms=('macos', 'android', 'ios'), *, urgent_reason=None,
                     require_model_check=False):
    urgent_reason = urgent_release_reason(urgent_reason)
    version_code(version)
    if run(['git', 'status', '--porcelain'], cwd=root):
        raise ValueError('Release source checkout must be clean')
    run(['git', 'fetch', 'origin', 'main', '--tags'], cwd=root)
    sha = run(['git', 'rev-parse', 'HEAD'], cwd=root)
    run(['git', 'merge-base', '--is-ancestor', sha, 'origin/main'], cwd=root)
    package = read_json(root / 'mobile/package.json')
    if any(p in platforms for p in ('android', 'ios')) and package['version'] != version:
        raise ValueError('VERSION must match the committed mobile/package.json')
    repo = run(['gh', 'repo', 'view', '--json', 'nameWithOwner', '-q', '.nameWithOwner'], cwd=root)
    module = re.search(r'^module github.com/(\S+)', (root / 'go.mod').read_text(), re.M)
    if not module or module[1] != repo:
        raise ValueError('GitHub repository does not match the source module')
    tags = run(['git', 'ls-remote', 'origin', f'refs/tags/v{version}', f'refs/tags/v{version}^{{}}'], cwd=root)
    if tags:
        tag_sha = tags.splitlines()[-1].split()[0]
        if tag_sha != sha:
            raise ValueError('Published version is frozen at another source SHA; use its isolated checkout')
        if require_model_check:
            releases = json.loads(run(['gh', 'api', '--paginate', '--slurp', f'repos/{repo}/releases'], cwd=root))
            if not any(row.get('tag_name') == f'v{version}' and row.get('draft') is False
                       for page in releases for row in page):
                check_release_models(root, sha)
    else:
        delivery = read_json(Path(os.environ.get('DELIVERY_STATE', home() / 'issue-automation/delivery-state.json')), {})
        frozen, _ = delivery_batch(delivery, version, sha)
        if frozen and frozen.get('version_locked'):
            workset = frozen.get('finalized_workset', {})
            if (frozen.get('ios') != 'published' or not frozen.get('issues')
                    or workset.get('source_sha') != sha or workset.get('active_issue') is not None
                    or set(workset.get('issues', [])) != set(frozen.get('issues', []))
                    or set(workset.get('platforms_to_release', [])) != set(frozen.get('platforms_to_release', []))
                    or not set(platforms) <= set(frozen.get('platforms_to_release', []))):
                raise ValueError('Frozen public batch has no matching finalized source/platform workset')
            # TestFlight can be the first public channel, before GitHub has a tag.
            from release_ios import IOSRelease, verify_public_receipt
            receipt = read_json(home() / 'releases' / f'{version}.json', {})
            if 'first_publication' in receipt:
                verify_public_receipt(version, sha, receipt,
                                      read_json(home() / 'ios-signing/testflight-releases.json', {}))
            else:
                IOSRelease(root, version, sha, receipt).verify_publication()
            return sha
        main_sha = run(['git', 'rev-parse', 'origin/main'], cwd=root)
        batch = read_json(Path(os.environ.get('DELIVERY_STATE', home() / 'issue-automation/delivery-state.json')), {})
        pending = batch.get('pending_new_batch', {})
        if (pending.get('version') != version or pending.get('source_sha') != sha
                or not isinstance(pending.get('issues'), list)
                or (not pending['issues'] and not pending.get('additional_platforms'))
                or not (pending.get('qualified_for_new_release') or urgent_reason)):
            raise ValueError('New publication requires a verified, allocated batch')
        if main_sha != sha:
            allocated_unpublished_source(root, version, sha, batch, platforms)
        else:
            report = json.loads(run([sys.executable, str(ROOT / 'tools/audit_pending_batch.py'), '--state',
                str(Path(os.environ.get('DELIVERY_STATE', home() / 'issue-automation/delivery-state.json')))], cwd=root))
            timing_qualified = report.get('resume_allocated_version') or (
                urgent_reason and report.get('batch_version') == version and report.get('version_locked') is False)
            if (not timing_qualified or report.get('main_sha') != sha
                    or set(pending['issues']) != set(report.get('unallocated_issues', []))
                    or not set(platforms) <= set(report.get('platforms_to_release', []))):
                raise ValueError('Live batch audit does not qualify this exact main/source batch')
            if batch.get('active_issue') is not None:
                raise ValueError('Issue integration is still in progress; finalize the workset before publication')
            workset = pending.get('finalized_workset', {})
            if (workset.get('source_sha') != sha or workset.get('active_issue') is not None
                    or set(workset.get('issues', [])) != set(report['unallocated_issues'])
                    or set(workset.get('platforms_to_release', [])) != set(report['platforms_to_release'])):
                raise ValueError('New publication requires a finalized workset for this source and all required platforms')
        releases = [r for page in json.loads(run(['gh', 'api', '--paginate', '--slurp', f'repos/{repo}/releases'], cwd=root)) for r in page]
        if any(tuple(map(int, r['tag_name'].lstrip('v').split('.'))) >= tuple(map(int, version.split('.')))
               for r in releases if re.fullmatch(r'v?\d+\.\d+\.\d+', r['tag_name'])):
            raise ValueError('Release version must be strictly greater than published versions')
        if require_model_check:
            check_release_models(root, sha)
    return sha


def home():
    return Path(os.environ.get('ZWAI_HOME', Path.home() / '.zwai-swarm'))


def windows_release_files(root, version):
    return [root / 'bin' / f'zwai-{version}-windows-{arch}.zip' for arch in ('amd64', 'arm64')]


def pe_machine(exe):
    if len(exe) < 0x40 or exe[:2] != b'MZ':
        raise ValueError('Windows installer is not a PE executable')
    offset = int.from_bytes(exe[0x3C:0x40], 'little')
    if offset < 0x40 or offset + 6 > len(exe) or exe[offset:offset + 4] != b'PE\0\0':
        raise ValueError('Windows installer is not a PE executable')
    return int.from_bytes(exe[offset + 4:offset + 6], 'little')


def validate_windows_desktop(exe):
    """Check the PE32+ GUI and resource directory. winpack decodes the actual icon."""
    def number(at, size=4):
        return int.from_bytes(exe[at:at + size], 'little')

    header = number(0x3C)
    optional = header + 24
    size = number(header + 20, 2)
    if (size < 136 or optional + size > len(exe) or number(optional, 2) != 0x20B
            or number(optional + 68, 2) != 2):
        raise ValueError('Windows installer needs a PE32+ GUI executable')
    # Resource RVA is virtual. It must map to bytes actually present in .rsrc.
    rva, length = number(optional + 128), number(optional + 132)
    count = number(header + 6, 2)
    first = optional + size
    if (number(optional + 108) >= 3 and rva and length
            and first + 40 * count <= len(exe)):
        for section in range(first, first + 40 * count, 40):
            if exe[section:section + 8].rstrip(b'\0') != b'.rsrc':
                continue
            delta = rva - number(section + 12)
            raw_size, raw_start = number(section + 16), number(section + 20)
            if (delta >= 0 and delta + length <= min(raw_size, number(section + 8))
                    and raw_start >= first + 40 * count and raw_start + raw_size <= len(exe)):
                return
    raise ValueError('Windows installer is missing desktop resources')


def validate_windows_zip(path, *, published=False):
    """Both Windows zips contain one zwai.exe of the architecture in the name."""
    name = Path(path).name
    match = re.fullmatch(r'zwai-\d+\.\d+\.\d+-windows-(amd64|arm64)\.zip', name)
    if not match:
        raise ValueError('Windows installer name must identify amd64 or arm64')
    try:
        with zipfile.ZipFile(path) as archive:
            names = [info.filename for info in archive.infolist() if not info.is_dir()]
            if names != ['zwai.exe']:
                raise ValueError('Windows installer must contain only zwai.exe')
            exe = archive.read('zwai.exe')
    except zipfile.BadZipFile as error:
        raise ValueError('Windows installer is not a zip') from error
    machines = {'amd64': 0x8664, 'arm64': 0xAA64}
    if pe_machine(exe) != machines[match.group(1)]:
        raise ValueError(f'Windows installer is not a {match.group(1)} executable')
    if not published:
        validate_windows_desktop(exe)


def prepare_linux_publication(root, version, source_sha, files, remote_assets):
    """Reuse public bytes, and require per-architecture runtime evidence for new ones."""
    from release_linux import validate_archive
    delivery = read_json(Path(os.environ.get('DELIVERY_STATE', home() / 'issue-automation/delivery-state.json')), {})
    batch, _ = delivery_batch(delivery, version, source_sha)
    accepted = (batch or {}).get('release_linux_validation')
    digests = {}
    for asset in files:
        remote = remote_assets.get(asset.name)
        if remote is not None:
            digest = remote.get('digest')
            if not isinstance(digest, str) or not re.fullmatch(r'sha256:[0-9a-f]{64}', digest):
                raise ValueError('Published Linux archive has no verified remote digest')
            if not asset.exists():
                run(['gh', 'release', 'download', 'v' + version, '--pattern', asset.name,
                     '--dir', str(asset.parent)], cwd=root)
            if not asset.is_file() or digest != 'sha256:' + sha256(asset):
                raise ValueError('Retained Linux archive differs from published bytes; refusing rebuild/overwrite')
            digests[asset.name] = digest.removeprefix('sha256:')
        else:
            arch = asset.name.removesuffix('.tar.gz').rsplit('-', 1)[1]
            entries = accepted.get('assets') if isinstance(accepted, dict) else None
            receipt = entries.get(arch) if isinstance(entries, dict) else None
            if (not isinstance(accepted, dict) or accepted.get('status') != 'passed'
                    or accepted.get('version') != version or accepted.get('source_sha') != source_sha
                    or not isinstance(receipt, dict) or receipt.get('status') != 'passed'
                    or receipt.get('arch') != arch or receipt.get('asset_name') != asset.name
                    or not asset.is_file() or sha256(asset) != receipt.get('asset_sha256')):
                raise ValueError('The accepted Linux archive is missing or differs from architecture/runtime evidence')
            recovery = receipt.get('host_recovery')
            if (not isinstance(recovery, dict)
                    or any(recovery.get(scenario) != 'passed' for scenario in (
                        'preparation_power_loss', 'trial_power_loss', 'committed_power_loss', 'supervisor_failure',
                        'pairing_refusal', 'listener_ownership'))):
                raise ValueError('The accepted Linux archive lacks verified NAS recovery scenarios')
            digests[asset.name] = receipt['asset_sha256']
        validate_archive(asset)
    return digests


def prepare_windows_publication(root, version, source_sha, files, remote_assets, native=None):
    """Validate retained native bytes per architecture, including partial uploads."""
    delivery = read_json(Path(os.environ.get('DELIVERY_STATE', home() / 'issue-automation/delivery-state.json')), {})
    batch, _ = delivery_batch(delivery, version)
    batch = batch or {}
    has_receipt = 'release_windows_validation' in batch
    if not (has_receipt or any(p.name in remote_assets for p in files)
            or retained_installer_required(batch, 'windows')):
        return None  # Legacy unaccepted build path; native admission still applies.
    accepted = batch.get('release_windows_validation')
    if native and not has_receipt:
        if batch and batch.get('source_sha') != source_sha:
            raise ValueError('Native Windows workset source mismatch')
        accepted = {'assets': {p.stem.split('-')[-1]: dict(status='passed', arch=p.stem.split('-')[-1],
                    asset_name=p.name, asset_sha256=native[p.name]) for p in files}}
    if has_receipt and (not isinstance(accepted, dict) or batch.get('source_sha') != source_sha
            or accepted.get('status') != 'passed' or accepted.get('version') != version
            or accepted.get('source_sha') != source_sha):
        raise ValueError('The accepted Windows receipt differs from this version/source')
    digests = {}
    for asset in files:
        arch = asset.stem.rsplit('-', 1)[1]
        entries = accepted.get('assets') if isinstance(accepted, dict) else None
        receipt = entries.get(arch) if isinstance(entries, dict) else None
        if has_receipt and (not isinstance(receipt, dict) or receipt.get('status') != 'passed'
                or receipt.get('arch') != arch or receipt.get('asset_name') != asset.name):
            raise ValueError('The accepted Windows architecture receipt is invalid')
        remote = remote_assets.get(asset.name)
        if remote is not None:
            digest = remote.get('digest')
            if not isinstance(digest, str) or not re.fullmatch(r'sha256:[0-9a-f]{64}', digest):
                raise ValueError('Published Windows archive has no verified remote digest')
            if not asset.exists():
                run(['gh', 'release', 'download', 'v' + version, '--pattern', asset.name,
                     '--dir', str(asset.parent)], cwd=root)
            if (not asset.is_file() or digest != 'sha256:' + sha256(asset)
                    or (has_receipt and sha256(asset) != receipt.get('asset_sha256'))):
                raise ValueError('Retained Windows archive differs from published bytes')
            digests[asset.name] = digest.removeprefix('sha256:')
        else:
            if (not isinstance(receipt, dict) or receipt.get('status') != 'passed'
                    or receipt.get('arch') != arch or receipt.get('asset_name') != asset.name
                    or not asset.is_file() or sha256(asset) != receipt.get('asset_sha256')):
                raise ValueError('The accepted Windows archive is missing or differs from native evidence')
            digests[asset.name] = receipt['asset_sha256']
        # Only a digest match with an already-public file can retain legacy bytes.
        validate_windows_zip(asset, published=remote is not None)
    return digests


def retained_installer_required(batch, platform):
    """Recognize finalized worksets after selection or partial publication."""
    if 'finalized_workset' not in batch:
        return batch.get(platform) == 'ready_for_publication'
    workset = batch['finalized_workset']
    platforms = workset.get('platforms_to_release') if isinstance(workset, dict) else None
    if not isinstance(platforms, list) or platform not in platforms:
        raise ValueError(f'{platform} is outside the finalized release workset')
    return True


def prepare_single_installer(version, source_sha, platform, asset):
    delivery = read_json(Path(os.environ.get('DELIVERY_STATE', home() / 'issue-automation/delivery-state.json')), {})
    batch, _ = delivery_batch(delivery, version)
    batch = batch or {}
    receipt_key, name, evidence = {
        'android': ('release_android_validation', 'Android', 'native-device'),
        'macos': ('release_native_validation', 'macOS', 'native-window'),
    }[platform]
    if receipt_key not in batch and not retained_installer_required(batch, platform):
        return None
    receipt = batch.get(receipt_key)
    if (not isinstance(receipt, dict) or batch.get('source_sha') != source_sha
            or receipt.get('status') != 'passed' or receipt.get('version') != version
            or receipt.get('source_sha') != source_sha or receipt.get('asset_name') != asset.name
            or not asset.is_file() or sha256(asset) != receipt.get('asset_sha256')):
        raise ValueError(f'The accepted {name} package is missing or differs from {evidence} evidence')
    return {asset.name: receipt['asset_sha256']}


def github_platform(root, version, source_sha, platform, state, *, urgent_reason=None):
    if platform == 'android':
        files = [root / 'bin' / f'zwai-{version}-android.apk']
    elif platform == 'windows':
        files = windows_release_files(root, version)
    elif platform == 'linux':
        files = [root / 'bin' / f'zwai-{version}-linux-{arch}.tar.gz' for arch in ('amd64', 'arm64')]
    else:
        machine = run(['uname', '-m'])
        arch = {'arm64': 'arm64', 'x86_64': 'amd64'}.get(machine)
        if not arch:
            raise ValueError('Unsupported macOS release architecture')
        files = [root / 'bin' / f'zwai-{version}-darwin-{arch}.zip']
    remote = run(['gh', 'api', '--paginate', '--slurp', 'repos/{owner}/{repo}/releases'], cwd=root)
    matches = [r for page in json.loads(remote) for r in page if r['tag_name'] == 'v' + version]
    remote_assets = {a['name']: a for a in matches[0]['assets']} if matches else {}
    accepted = None
    if platform in ('macos', 'windows') and 'NATIVE_PLAN' in os.environ:
        from release_native import gate
        plan = json.loads(Path(os.environ['NATIVE_PLAN']).read_bytes())
        accepted = gate(plan, files, platform, version, source_sha)
    if platform == 'windows':
        digests = prepare_windows_publication(root, version, source_sha, files, remote_assets, native=accepted)
    elif platform == 'linux':
        digests = prepare_linux_publication(root, version, source_sha, files, remote_assets)
    elif all(p.name in remote_assets for p in files):
        digests = {}
        for p in files:
            digest = remote_assets[p.name].get('digest')
            if not digest or not digest.startswith('sha256:'):
                raise ValueError('Published installer has no remote digest; verify it before retry')
            if not p.exists():
                run(['gh', 'release', 'download', 'v' + version, '--pattern', p.name, '--dir', str(p.parent)], cwd=root)
            if digest != 'sha256:' + sha256(p):
                raise ValueError('Retained installer differs from published asset; refusing rebuild/overwrite')
            digests[p.name] = digest.removeprefix('sha256:')
    else:
        digests = prepare_single_installer(version, source_sha, platform, files[0])
    if accepted is not None:
        if digests is not None and digests != accepted:
            raise ValueError("Native plan conflicts with retained release assets")
        digests = accepted
    if digests is None:
        target = {'macos': 'desktop-release', 'windows': 'windows-release',
                  'android': 'mobile-android-release'}[platform]
        env = dict(os.environ, ANDROID_ARTIFACT='apk')
        run(['make', target, f'VERSION={version}'], cwd=root, env=env)
        if run(['git', 'status', '--porcelain'], cwd=root):
            raise ValueError('Build changed tracked source; refusing upload')
        if platform == 'windows':
            for path in files:
                validate_windows_zip(path)
    if platform == 'macos' and files[0].name not in remote_assets:
        validate_macos_zip(files[0])
    if source_preflight(root, version, (platform,), urgent_reason=urgent_reason) != source_sha:
        raise ValueError('Source changed during platform build')
    upload = ['go', 'run', './internal/release/cmd', '-version', version, '-dir', str(root / 'bin'),
              '-platform', platform, '-target', source_sha]
    if digests is not None:
        upload.extend(['-expected-sha256', json.dumps(digests, sort_keys=True)])
    run(upload, cwd=ROOT)
    return {'status': 'published', 'digests': digests if digests is not None else {p.name: sha256(p) for p in files}}


def verify_latest_download(version, digests):
    """Mirror the Gateway's public /client/downloads/:asset selection."""
    if set(digests) == {f'zwai-{version}-darwin-amd64.zip'}:
        return None  # Intel builds have no device-page shortcut.
    if len(digests) != 1:
        raise ValueError('Expected one client download')
    name, digest = next(iter(digests.items()))
    suffix = name.removeprefix(f'zwai-{version}-')
    if suffix not in ('android.apk', 'darwin-arm64.zip') or not re.fullmatch('[a-f0-9]{64}', digest):
        raise ValueError('Invalid client download name or SHA-256')
    raw = run(['curl', '-q', '-fsS', '--max-time', '15', '--retry', '2',
               'https://api.github.com/repos/LubyRuffy/eino-swarm/releases?per_page=20'])
    for row in json.loads(raw):
        tag = row['tag_name']
        if row.get('draft') or row.get('prerelease') or not re.fullmatch(r'v[0-9]+[.][0-9]+[.][0-9]+', tag):
            continue
        candidate = f'zwai-{tag[1:]}-{suffix}'
        for asset in row['assets']:
            if asset['name'] != candidate or asset.get('state') != 'uploaded':
                continue
            if candidate != name or asset.get('digest') != 'sha256:' + digest:
                raise ValueError(f'Latest public {suffix} does not match {name} and its SHA-256')
            return name
    raise ValueError(f'No public download for {name} yet; retry this platform after propagation')


def record_installer(version, source_sha, platform, result):
    path = Path(os.environ.get('DELIVERY_STATE', home() / 'issue-automation/delivery-state.json'))
    delivery = read_json(path, {})
    batch, current = delivery_batch(delivery, version, source_sha)
    if not batch:
        return
    batch[platform] = 'published'
    batch['version_locked'] = True
    if platform in batch.get('additional_platforms', {}):
        batch['additional_platforms'][platform]['status'] = 'published'
    if current:
        delivery['last_published_source_sha'] = source_sha
    for number in batch['issues']:
        row = delivery['issues'][str(number)]
        row['version'] = row['batch_version'] = version
        row['release_source_sha'] = source_sha
        if (platform not in ('windows', 'linux') or platform in row) and row.get(platform) not in NOT_REQUIRED:
            row[platform] = 'published'
            row[f'{platform}_delivery'] = dict(result, source_sha=source_sha, version=version)
        row['delivery_complete'] = delivery_complete(row)
    batch['publication'] = ('platform_delivery_verified' if batch_delivery_complete(delivery, batch)
                            else 'platform_delivery_in_progress')
    write_json(path, delivery)


def release_notes(root, version, state):
    if not any(state.get(p, {}).get('status') == 'published' for p in ('macos', 'android', 'windows', 'linux')):
        return
    body = json.loads(run(['gh', 'release', 'view', 'v' + version, '--json', 'body'], cwd=root))['body']
    start, end = '<!-- zwai-platform-delivery -->', '<!-- /zwai-platform-delivery -->'
    body = re.sub(re.escape(start) + r'.*?' + re.escape(end), '', body, flags=re.S).rstrip()
    required = batch_platforms(version, pending_only=False)
    rows = [f"- {p}: {state.get(p, {}).get('status', 'pending') if required is None or p in required else 'not_required'}"
            for p in ('macos', 'android', 'ios', 'windows', 'linux')]
    notes = root / 'bin' / 'release-notes.md'
    notes.parent.mkdir(parents=True, exist_ok=True)
    notes.write_text(body + '\n\n' + start + '\n' + '\n'.join(rows) + '\n' + end + '\n')
    run(['gh', 'release', 'edit', 'v' + version, '--notes-file', str(notes)], cwd=root)


def issue_needs_platform(row, platform, excluded):
    if platform in ('windows', 'linux') and platform not in row:
        return False
    return row.get(platform) not in excluded


def batch_platforms(version, pending_only, *, delivery=None):
    if delivery is None:
        delivery = read_json(Path(os.environ.get('DELIVERY_STATE', home() / 'issue-automation/delivery-state.json')), {})
    batch, _ = delivery_batch(delivery, version)
    if not batch or (not batch.get('issues') and not batch.get('additional_platforms')):
        return None
    excluded = DELIVERED if pending_only else NOT_REQUIRED
    return [platform for platform in ('macos', 'android', 'ios', 'windows', 'linux') if (
        any(issue_needs_platform(delivery.get('issues', {}).get(str(number), {}), platform, excluded)
            for number in batch['issues'])
        or batch.get('additional_platforms', {}).get(platform, {}).get('status', 'not_required') not in excluded)]


def selected_platforms(version, selected):
    if selected != 'all':
        return [selected]
    pending = batch_platforms(version, pending_only=True)
    platforms = ['macos', 'android', 'ios'] if pending is None else pending
    # Finish durable installer delivery before any Apple processing/review wait.
    return [p for p in platforms if p != 'ios'] + (['ios'] if 'ios' in platforms else [])


def platform_acceptance_gate(version, platform):
    delivery = read_json(Path(os.environ.get('DELIVERY_STATE', home() / 'issue-automation/delivery-state.json')), {})
    batch, _ = delivery_batch(delivery, version)
    if not batch:
        return
    extra = batch.get('additional_platforms', {}).get(platform, {})
    if extra.get('status', '').startswith('pending_native_'):
        raise ValueError(f'{platform} native acceptance is still pending for this batch')
    for number in batch.get('issues', []):
        status = delivery.get('issues', {}).get(str(number), {}).get(platform, '')
        if isinstance(status, str) and status.startswith('pending_native_'):
            raise ValueError(f'Issue #{number} {platform} native acceptance is still pending')


def execute(root, version, selected, state_path, check=False, *, urgent_reason=None):
    urgent_reason = urgent_release_reason(urgent_reason)
    platforms = selected_platforms(version, selected)
    source_sha = source_preflight(root, version, tuple(platforms), urgent_reason=urgent_reason,
                                  require_model_check=not check and bool(platforms))
    state = read_json(state_path, {'version': version, 'source_sha': source_sha})
    if state['version'] != version or state['source_sha'] != source_sha:
        raise ValueError('Release state belongs to another version/source SHA')
    if urgent_reason:
        state['urgent_reason'] = urgent_reason
    from release_ios import IOSRelease
    delivery = read_json(Path(os.environ.get('DELIVERY_STATE', home() / 'issue-automation/delivery-state.json')), {})
    frozen, _ = delivery_batch(delivery, version, source_sha)
    if (not check and frozen and frozen.get('version_locked') and frozen.get('ios') == 'published'
            and 'first_publication' not in state
            and not run(['git', 'ls-remote', 'origin', f'refs/tags/v{version}'], cwd=root)):
        state['first_publication'] = IOSRelease(root, version, source_sha, state).verify_publication()
        write_json(state_path, state)
    if check and 'macos' in platforms:
        from native_macos_pool import host_capacity
        try:
            load, _, limit = host_capacity()
            if load > limit:
                print(f'macos: host load {load:.2f} exceeds {limit}, new native runs would queue',
                      file=sys.stderr, flush=True)
        except OSError:
            print('macos: host load unavailable, check native capacity before testing', file=sys.stderr, flush=True)
    # The Go preflight checks only the common version and gh executable.
    # Share this observation within one read-only invocation, including failure.
    github_error = None
    if check and any(platform != 'ios' for platform in platforms):
        try:
            run(['go', 'run', './internal/release/cmd', '-version', version, '-check'], cwd=root)
        except (OSError, ValueError, KeyError, RuntimeError, subprocess.SubprocessError) as error:
            github_error = error
    failures = []
    for platform in platforms:
        try:
            if not check:
                platform_acceptance_gate(version, platform)
            if platform == 'ios':
                ios = IOSRelease(root, version, source_sha, state, urgent_reason=urgent_reason)
                result = ios.publish(check=check)
            elif check:
                if github_error is not None:
                    raise RuntimeError(str(github_error)) from github_error
                result = {'status': 'preflight_passed'}
            else:
                result = github_platform(root, version, source_sha, platform, state, urgent_reason=urgent_reason)
                if platform in ('macos', 'android') and result['status'] == 'published':
                    latest = verify_latest_download(version, result.get('digests', {}))
                    if latest:
                        result['latest_download'] = latest
            if not check:
                state[platform] = result
                if platform != 'ios' and result['status'] == 'published':
                    record_installer(version, source_sha, platform, result)
            if result['status'] not in ('published', 'preflight_passed'):
                failures.append(platform)
            print(f'{platform}: {result["status"]}', flush=True)
        except (OSError, ValueError, KeyError, RuntimeError, subprocess.SubprocessError) as error:
            failures.append(platform)
            # Preserve previously published evidence; failed verification is separate.
            state.setdefault(platform, {}).setdefault('status', 'failed')
            state[platform]['last_error'] = str(error)
            print(f'{platform}: {error}', file=sys.stderr, flush=True)
        finally:
            if not check:
                state['updated_at'] = datetime.now(ZoneInfo('Asia/Shanghai')).isoformat()
                write_json(state_path, state)
    if not check:
        try:
            release_notes(root, version, state)
        except (OSError, ValueError, RuntimeError) as error:
            failures.append('release_notes')
            state['release_notes_error'] = str(error)
            print(f'release_notes: {error}', file=sys.stderr, flush=True)
        write_json(state_path, state)
    return 1 if failures else 0


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--version', required=True)
    parser.add_argument('--platform', choices=['all', 'macos', 'android', 'ios', 'windows', 'linux'], default='all')
    parser.add_argument('--ios-status', action='store_true', help='GET-only current TestFlight status; no upload, history reconciliation or ledger writes')
    parser.add_argument('--check', action='store_true', help='read-only source, signing and remote checks')
    parser.add_argument('--verify', action='store_true', help='local resumable checks/package only; never publish')
    parser.add_argument('--plan', action='store_true', help='print the local verification plan without running it')
    parser.add_argument('--evidence', type=Path, help='private verification directory outside the source checkout')
    parser.add_argument('--jobs', type=int, choices=(1, 2), default=2, help='bounded independent verification stages')
    parser.add_argument('--e2e-port', type=int, help='isolated loopback port for this verification run')
    parser.add_argument('--source-dir', type=Path, default=ROOT)
    parser.add_argument('--urgent-reason', type=urgent_release_reason,
                        help='explicit user-authorized urgent release; bypass timing policy only')
    parser.add_argument('--native-only', action='store_true')
    args = parser.parse_args()
    version_code(args.version)
    if args.native_only:
        if (args.platform not in ('macos', 'windows') or not os.environ.get("NATIVE_PLAN")
                or args.check or args.verify or args.plan or args.ios_status or args.urgent_reason
                or args.evidence is not None or args.e2e_port is not None):
            parser.error('--native-only requires a desktop platform and NATIVE_PLAN')
        from release_native import validate
        validate(args.source_dir.resolve(), args.version, args.platform,
                 json.loads(Path(os.environ["NATIVE_PLAN"]).read_bytes()))
        return 0
    if args.ios_status:
        if (args.platform != 'ios' or args.verify or args.check or args.plan
                or args.evidence is not None or args.e2e_port is not None or args.urgent_reason):
            parser.error('--ios-status requires --platform ios and cannot publish or verify')
        sys.dont_write_bytecode = True
        state = read_json(home() / 'releases' / f'{args.version}.json', {})
        source = run(['git', 'rev-parse', 'HEAD'], cwd=args.source_dir)
        if state.get('version') != args.version or state.get('source_sha') != source:
            raise ValueError('Current TestFlight observation requires the retained version/source checkout')
        from release_ios import IOSRelease
        result = IOSRelease(args.source_dir, args.version, source, state).current_status()
        print(json.dumps(result))
        return 0 if result['status'] == 'available' else 1
    if args.verify:
        if args.check or args.platform != 'macos' or (not args.plan and args.evidence is None):
            parser.error('--verify requires --platform macos and --evidence; it cannot be combined with --check')
        from release_verify import plan, verify
        if args.plan:
            print(json.dumps(plan(args.source_dir, args.version, args.evidence or Path('/private/evidence'), args.jobs), indent=2))
            return 0
        return verify(args.source_dir, args.version, args.evidence, jobs=args.jobs, e2e_port=args.e2e_port)
    if args.plan or args.evidence is not None or args.e2e_port is not None:
        parser.error('--plan, --evidence and --e2e-port require --verify')
    directory = home() / 'releases'
    directory.mkdir(parents=True, exist_ok=True)
    with (directory / 'release.lock').open('a') as lock:
        try:
            fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
        except BlockingIOError:
            raise ValueError('Another release is active; refusing overlapping publication') from None
        return execute(args.source_dir.resolve(), args.version, args.platform,
                       directory / f'{args.version}.json', args.check, urgent_reason=args.urgent_reason)


if __name__ == '__main__':
    try:
        sys.exit(main())
    except KeyboardInterrupt as error:
        print('Local verification cancelled', file=sys.stderr)
        sys.exit(128 + getattr(error, 'signum', 2))
    except (OSError, ValueError, RuntimeError) as error:
        print(str(error), file=sys.stderr)
        sys.exit(1)
