"""Offline control-plane checks. No sockets, real config files or lab services."""
import json
from pathlib import Path
import sys
from tempfile import TemporaryDirectory
import unittest
from unittest.mock import patch

import httpx2

sys.path.insert(0, str(Path(__file__).resolve().parent))
import run


class LabTests(unittest.TestCase):
    def exercise(self, target, *, override=None, failure=False):
        port, upstream = ((8081, 'http://127.0.0.1:8091/v1') if target == 'dev'
                          else (8082, 'http://mock:8091/v1'))
        counts = iter([5, 5 + run.DISPATCHES])
        events = []

        def handler(req):
            self.assertEqual(req.url.host, '127.0.0.1')
            if req.url.port == port + 10:
                self.assertNotIn('cookie', req.headers)
                if req.url.path == '/healthz':
                    return httpx2.Response(200, json={'status': 'ok', 'service': 'lab-mock'})
                self.assertEqual(req.url.path, '/lab/observed')
                return httpx2.Response(200, json={'count': next(counts)})
            self.assertEqual(req.url.port, port)
            path = req.url.path.removeprefix('/api/admin/')
            events.append((req.method, path))
            data = {
                'auth/state': {'initialized': True},
                'providers': {'list': [{'name': f'Mock Provider ({target})', 'id': 3}]},
                'providers/3': {'provider_type': 'openai', 'base_url': upstream, 'protocol_endpoints': '',
                                'proxy_url': '', 'proxy_mode': '', 'keys': [{'label': 'fixture', 'test_model': 'lab-chat'}],
                                **(override or {})},
                'models': {'id': 7},
                'models/7/candidates/test-and-create': {'created': True, 'candidate': {'id': 9}},
                'api-keys': {'api_key': {'id': 8}, 'plaintext_key': 'test-only'},
            }.get(path)
            if path == 'api-keys':
                body = json.loads(req.content)
                self.assertFalse(body['allow_all_models'])
                self.assertEqual(body['model_ids'], [7])
            return httpx2.Response(200, headers={'Set-Cookie': 'lab=fixture; Path=/'}, json={'code': 0, 'data': data})

        with TemporaryDirectory(dir=run.SCRATCH) as home, patch.object(run, 'ROOT', Path(home)):
            login = Path(home) / '.scratch/lab' / target / 'admin.json'
            login.parent.mkdir(parents=True)
            login.write_text(json.dumps({'username': f'lab-{target}'}))
            client = httpx2.Client(transport=httpx2.MockTransport(handler), base_url=f'http://127.0.0.1:{port}')
            with patch.object(httpx2, 'Client', return_value=client):
                if override:
                    with self.assertRaisesRegex(AssertionError, 'wrong lab provider'), run.lab(target):
                        self.fail('unexpected grant')
                    self.assertNotIn(('POST', 'models'), events)
                    return
                try:
                    with run.lab(target) as (selected, alias, key):
                        self.assertEqual((selected, key), (port, 'test-only'))
                        self.assertTrue(alias.startswith('lab-sdk-'))
                        if failure:
                            raise TimeoutError
                except TimeoutError:
                    self.assertTrue(failure)
                self.assertEqual(events[-2:], [('PATCH', 'api-keys/8/revoke'), ('DELETE', 'models/7')])

    def test_targets_and_cleanup(self):
        for target in ('dev', 'stage'):
            for failure in (False, True):
                with self.subTest(target=target, failure=failure):
                    self.exercise(target, failure=failure)

    def test_refuse_misdirection(self):
        for field in ('base_url', 'protocol_endpoints', 'proxy_url'):
            with self.subTest(field=field):
                self.exercise('dev', override={field: 'unexpected'})


if __name__ == '__main__':
    unittest.main()
