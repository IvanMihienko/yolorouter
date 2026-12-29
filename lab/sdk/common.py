"""Shared, synthetic inputs and fail-closed worker boundaries."""
import base64
import hashlib
import os
from pathlib import Path
import sys

ROOT = Path(__file__).resolve().parents[2]
PDF = (ROOT / 'internal/service/providerclient/media/check.pdf').read_bytes()
WAV = (ROOT / 'internal/service/providerclient/media/check.wav').read_bytes()
PROMPT = 'inspect'
SDK_DISPATCHES = 8
DISPATCHES = SDK_DISPATCHES + 5  # three Hermes adapter requests, two agent turns


def require(condition, label):
    if not condition:
        raise AssertionError(label)


def uri(mime, data):
    return 'data:' + mime + ';base64,' + base64.b64encode(data).decode('ascii')


def evidence(data, kind='file:application/pdf'):
    prefix = 'user|text:' + hashlib.sha256(PROMPT.encode()).hexdigest()
    return prefix + '|' + kind + ':' + hashlib.sha256(data).hexdigest()


def restrict(port):
    """Install before third-party imports. No DNS, subprocesses or external writes."""
    home = Path.cwd().resolve()
    require(home == Path.home() and home / '.hermes' == Path(os.environ['HERMES_HOME'])
            and home.parent == ROOT / '.scratch/protocol-refresh/sdk'
            and home.name.startswith('worker-'), 'not a temporary lab home')

    def audit(event, args):
        if event == 'socket.getaddrinfo' and args[:2] == ('127.0.0.1', port):
            return
        if event == 'socket.connect' and args[1] == ('127.0.0.1', port):
            return
        if event.startswith(('socket.get', 'socket.send', 'socket.connect', 'socket.bind',
                             'subprocess.', 'os.exec', 'os.system', 'os.posix_spawn', 'os.fork')):
            raise PermissionError('not the lab endpoint')
        if event == 'open':
            if not args[2] & (os.O_WRONLY | os.O_RDWR | os.O_CREAT | os.O_TRUNC):
                return
            if args[0] == os.devnull:
                return
        elif event not in ('os.mkdir', 'os.remove', 'os.rmdir', 'os.rename', 'os.chmod',
                            'os.link', 'os.symlink', 'os.truncate'):
            return
        for path in args[:2 if event in ('os.rename', 'os.link', 'os.symlink') else 1]:
            if not isinstance(path, int) and not Path(os.fsdecode(path)).resolve().is_relative_to(home):
                raise PermissionError('not in temporary home')

    sys.addaudithook(audit)
