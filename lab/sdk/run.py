"""Run the smoke suite from the pinned SDK venv, not the Hermes environment."""
import argparse
from contextlib import contextmanager
import json
from pathlib import Path
import subprocess
import sys
import tempfile
import uuid

sys.path.insert(0, str(Path(__file__).resolve().parent))
from common import DISPATCHES, SDK_DISPATCHES, ROOT, require

SCRATCH = ROOT / '.scratch/protocol-refresh/sdk'


@contextmanager
def lab(target, expected=DISPATCHES):
    import httpx2

    port, mock_port, upstream = {
        'dev': (8081, 8091, 'http://127.0.0.1:8091/v1'),
        'stage': (8082, 8092, 'http://mock:8091/v1'),
    }[target]
    with httpx2.Client(base_url=f'http://127.0.0.1:{port}', trust_env=False,
                       follow_redirects=False, timeout=15) as api:
        def admin(path, body=None, method=None):
            response = api.request(method or ('GET' if body is None else 'POST'),
                                   '/api/admin/' + path, json=body)
            require(response.is_success and response.json()['code'] == 0,
                    f'admin {path} (HTTP {response.status_code})')
            return response.json().get('data')

        def mock(path):
            # Cookies are not port-scoped. Never send the admin session to the observer.
            request = httpx2.Request('GET', f'http://127.0.0.1:{mock_port}' + path)
            return api.send(request).json()

        require(mock('/healthz') == {'status': 'ok', 'service': 'lab-mock'}, 'mock identity')
        require(admin('auth/state')['initialized'], 'seed lab first')
        login = ROOT / '.scratch/lab' / target / 'admin.json'
        require(login.resolve() == login, 'unexpected lab config link')
        credentials = json.loads(login.read_text())
        require(credentials['username'] == f'lab-{target}', 'not the lab account')
        admin('auth/login', credentials)
        provider, = [p for p in admin('providers')['list'] if p['name'] == f'Mock Provider ({target})']
        pid = int(provider['id'])
        detail = admin(f'providers/{pid}')
        require(detail['base_url'] == upstream and detail['provider_type'] == 'openai'
                and detail['protocol_endpoints'] in ('', '{}')
                and not detail['proxy_url'] and detail['proxy_mode'] in ('', 'direct')
                and [(k['label'], k['test_model']) for k in detail['keys']] == [('fixture', 'lab-chat')],
                'wrong lab provider')
        alias = 'lab-sdk-' + uuid.uuid4().hex
        mid = int(admin('models', {'name': alias, 'output_modalities': ['text']})['id'])
        key_id = None
        try:
            path = f'models/{mid}'
            route = admin(path + '/candidates/test-and-create', {
                'provider_id': pid, 'provider_model_name': 'lab-observe',
                'input_price': 0, 'output_price': 0, 'max_output': 4096})
            require(route['created'], 'no mock candidate')
            cid = int(route['candidate']['id'])
            for item in (f'{path}/candidates/{cid}', path):
                admin(item + '/status', {'enabled': True}, 'PATCH')
            grant = admin('api-keys', {'remark': alias, 'allow_all_models': False, 'model_ids': [mid]})
            key_id = int(grant['api_key']['id'])

            def count():
                return mock('/lab/observed')['count']

            before = count()
            yield port, alias, grant['plaintext_key']
            require(count() - before == expected, 'unexpected lab-observe dispatch count; run exclusively')
        finally:
            try:
                if key_id is not None:
                    admin(f'api-keys/{key_id}/revoke', method='PATCH')
            finally:
                admin(f'models/{mid}', method='DELETE')


def worker(client, python, source, port, model, key):
    with tempfile.TemporaryDirectory(dir=SCRATCH, prefix='worker-') as home:
        env = {'HOME': home, 'HERMES_HOME': home + '/.hermes', 'TMPDIR': home,
               'PATH': '/usr/bin:/bin', 'HERMES_DISABLE_LAZY_INSTALLS': '1',
               'HERMES_INSTALL_STATE_DIR': home + '/state', 'OTEL_SDK_DISABLED': 'true'}
        data = dict(client=client, port=port, model=model, key=key, source=str(source))
        proc = subprocess.run([python, '-IB', Path(__file__).with_name('worker.py')],
                              cwd=home, env=env, input=json.dumps(data), text=True,
                              capture_output=True, timeout=70)
        for line in proc.stdout.splitlines():
            if line.startswith(('INFO ', 'PASS ', 'FAIL ')):
                print(line.replace(key, '[lab]'), flush=True)
        require(proc.returncode == 0, f'{client} worker failed')


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('target', choices=['fixture', 'dev', 'stage'])
    parser.add_argument('--sdk-only', action='store_true')
    parser.add_argument('--hermes-source', type=Path)
    parser.add_argument('--hermes-python', type=Path)
    args = parser.parse_args()
    if not args.sdk_only:
        require(args.hermes_source and args.hermes_python and (args.hermes_source / 'run_agent.py').is_file()
                and args.hermes_python.is_file(), 'Hermes paths')
    elif args.target == 'fixture':
        parser.error('SDK-only mode requires dev or stage')
    if args.target == 'fixture':
        from fixture import fixture
        context = fixture()
    else:
        context = lab(args.target, SDK_DISPATCHES if args.sdk_only else DISPATCHES)
    with context as grant:
        worker('sdk', sys.executable, None, *grant)
        if not args.sdk_only:
            worker('hermes', args.hermes_python.absolute(), args.hermes_source.resolve(), *grant)
    print('PASS', args.target)


if __name__ == '__main__':
    main()