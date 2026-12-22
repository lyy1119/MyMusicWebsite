"""Run as mmw-deploy via the SSH gate. No user-provided commands or paths."""
import fcntl
import hashlib
import os
from pathlib import Path
import re
import shutil
import signal
import subprocess
import sys
import tarfile
import tempfile

HOME = Path('/var/lib/mmw-demo-deploy')
SITE = HOME / 'site'
INCOMING = HOME / 'incoming'
LIMIT = 256 * 1024 * 1024
TAG = r'v[A-Za-z0-9._-]{1,100}'


def unpack(stream, dest):
    total = 0
    with tarfile.open(fileobj=stream, mode='r:') as archive:
        for i, member in enumerate(archive):
            name = member.name
            if i >= 10000 or any(p in ('', '.', '..') for p in name.split('/')):
                raise ValueError('Invalid archive path or entry count')
            if member.isdir() and name in ('Web/dist', 'Admin/dist'):
                continue
            if name != 'MyMusicWebsite' and not name.startswith(('Web/dist/', 'Admin/dist/')):
                raise ValueError('Unexpected release path')
            target = dest / name
            if member.isdir():
                target.mkdir(parents=True, exist_ok=True)
                continue
            total += member.size
            if not member.isfile() or member.issparse() or member.size < 0 or total > LIMIT:
                raise ValueError('Only bounded regular files are allowed')
            target.parent.mkdir(parents=True, exist_ok=True)
            with archive.extractfile(member) as src, target.open('xb') as out:
                shutil.copyfileobj(src, out)
            target.chmod(0o755 if name == 'MyMusicWebsite' else 0o644)
    for name in ('MyMusicWebsite', 'Web/dist/index.html', 'Admin/dist/index.html'):
        file = dest / name
        if not file.is_file() or not file.stat().st_size:
            raise ValueError('Missing ' + name)


def point(name, path):
    temp = SITE / ('.' + name + '.next')
    temp.unlink(missing_ok=True)
    temp.symlink_to(path)
    temp.replace(SITE / name)


def restart():
    subprocess.run(['/usr/bin/sudo', '-n', '/usr/local/sbin/mmw-demo-restart'], check=True)


def verify(tag=None, root=None):
    url = Path('/etc/mmw-demo-url').read_text().strip()
    args = ['/usr/bin/python3', '-I', '/usr/local/lib/mmw-demo/verify.py', url, '--attempts', '8']
    if tag:
        args.extend(["--version", tag])
    if root:
        args.extend(["--dist", str(root)])
    subprocess.run(args, check=True, timeout=150)


def activate(dest, tag, run):
    old = (SITE / 'current').resolve(strict=True)
    point('previous', old)
    try:
        point('current', dest)
        restart()
        verify(tag, dest)
        tmp = SITE / '.run'
        tmp.write_text(str(run))
        tmp.replace(SITE / 'last-run')
    except BaseException:
        print('Deployment failed, restoring previous files', file=sys.stderr)
        point('current', old)
        restart()
        verify(root=old)
        raise


def main(command):
    match = re.fullmatch(r'deploy (' + TAG + r') ([0-9a-f]{64}) ([1-9][0-9]{0,17})', command)
    if not match or os.geteuid() == 0:
        raise SystemExit('Invalid command or user')
    tag, digest, run = match.groups()
    # Finish the local verification and rollback even if the SSH client disconnects.
    signal.signal(signal.SIGHUP, signal.SIG_IGN)
    os.umask(0o022)
    with (INCOMING / '.upload.lock').open('a') as lock:
        fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
        last = SITE / 'last-run'
        if last.exists() and int(run) < int(last.read_text()):
            raise SystemExit('Stale workflow run')
        with (INCOMING / 'release.bundle').open('rb') as stream:
            if os.fstat(stream.fileno()).st_size > LIMIT:
                raise SystemExit('Bundle too large')
            sha = hashlib.sha256()
            for chunk in iter(lambda: stream.read(1024 * 1024), b''):
                sha.update(chunk)
            if sha.hexdigest() != digest:
                raise SystemExit('Checksum mismatch')
            stream.seek(0)
            dest = Path(tempfile.mkdtemp(prefix=tag + '-', dir=SITE))
            try:
                unpack(stream, dest)
                dest.chmod(0o755)
            except BaseException:
                shutil.rmtree(dest)
                raise
        activate(dest, tag, run)
        print('Deployed', tag, flush=True)


if __name__ == '__main__':
    main(os.environ.get('SSH_ORIGINAL_COMMAND', ''))
