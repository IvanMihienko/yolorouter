#!/usr/bin/env python3
"""Offline inventory, coverage and derived-view check; never runs provider tests."""
import argparse
import hashlib
import itertools
import json
from collections import Counter
from functools import lru_cache
from pathlib import Path
import re
import subprocess
import sys

HERE = Path(__file__).resolve().parent
ROOT = HERE.parents[1]
KEY = "client ingress operation mode profile model egress feature".split()
SCOPE = "6c7640a01376c5e48624d106363b49e42aa9e49e45205e9d4fd1acf49f2eb5f4"
WIRES = {'chat': 'openai:v1', 'responses': 'responses:v1',
         'messages': 'anthropic:v1@2023-06-01', 'gemini': 'gemini:v1beta'}
GRID_SPEC = 'lab/e2e/grid.spec.mjs'
GRID_NAME = "grid-${ingress}-${out}-${stream ? 'stream' : 'json'}"
INSTALLED_CLIENT = 'hermes-agent@v1.0.2'
MIXED_PARTS = 'text + video + file + audio + text'
LOCAL_INPUTS = {
    'local-mix': 'text + image + audio + video + file + video URL',
    'local-skip': MIXED_PARTS,
    'local-cancel': MIXED_PARTS,
    'local-repair': 'video URL',
    'local-client': 'text + WAV or text + PDF',
}
LOCAL_CASES = {
    # Delivery outcomes, not whether a negative control passed.
    'local-mix': ('success', 'gateway', 'lab/e2e/native-input.spec.mjs#public relay preserves '
                  'ordered mixed attachments and refuses unknown references locally'),
    'local-skip': ('success', 'gateway', 'internal/gateway/refresh_relay_test.go#TestRefreshSkipIncompatibleMapping'),
    'local-cancel': ('unknown', 'gateway', 'internal/gateway/refresh_relay_test.go#TestRefreshCancelWithMedia'),
    'local-repair': ('unknown', 'gateway', 'internal/gateway/native_input_retry_test.go#TestNativeInputURLFailover'),
    'local-client': ('failed', 'sdk', 'lab/sdk/hermes_smoke.py#def adapters('),
}
TARGETS = {f"R{i:02}" for i in range(1, 13)} | {"grid"}
OUTCOMES = "success fallback rejected failed unknown deferred".split()


def require(condition, message):
    if not condition:
        raise ValueError(message)


def unique(pairs):
    result = dict(pairs)
    require(len(pairs) == len(result), "duplicate JSON key")
    return result


@lru_cache(None)
def text(path):
    return (ROOT / path).read_text(encoding="utf-8")


def inventory():
    """Read declaration sites, not runtime settings. Fail closed on drift."""
    def go(name):
        return text('internal/' + name + '.go')

    routes = go('router/router')
    names = dict(re.findall(r'(Protocol\w+)\s+ProtocolID\s*=\s*"(\w+)"', go('protocols/decode')))
    def wires(file):
        return sorted(names[k] for k in re.findall(r'^\s*protocols\.(Protocol\w+):', go(file), re.M))

    inventory = {
        'protocols': names,
        'provider_types': wires('providerproto/providerproto'),
        'probe_specs': wires('service/providerclient/protocol_probe'),
        'routes': sorted(f'{method} /{v}{path}' for v, method, path in re.findall(
            r'^\s*(v\d+\w*)\.(\w+)\("([^"]+)"', routes, re.M)),
        'gemini_actions': sorted(re.findall(r'case "(\w+Content)":', go('gateway/ingress'))),
        'presets': {}, 'video_prefixes': {}, 'media_hosts': {},
        'speech': re.findall(r'Name:\s+"(\w+)"', go('protocols/audio/dialect')),
        'video_probes': re.findall(r'name:\s+"(\w+)"', go('service/providerclient/video_probe')),
    }
    for block in re.findall(r"\{\s*id: '([^}]+)\}", text('frontend/src/config/providerPresets.ts')):
        fields = re.findall(r"'([^']*)'", "'" + block)
        inventory['presets'][fields[0]] = dict(base=fields[1], wires=fields[2:-2], probe=fields[-2])
    for name in ('ark', 'dashscope', 'kling', 'minimax'):
        blocks = re.findall(r'prefixes:\s*\[\]string\{([^}]+)\}', go('protocols/videos/' + name))
        inventory['video_prefixes'][name] = re.findall(r'"([^"]+)"', ''.join(blocks))
    for folder in ('protocols', 'service/providerclient'):
        for path in sorted((ROOT / 'internal' / folder).rglob('*.go')):
            if path.name.endswith('_test.go'):
                continue
            file = path.relative_to(ROOT).as_posix()
            hosts = re.findall(r'"([.\w-]+\.(?:cn|com|net|io|ai))"', text(file))
            if hosts:
                inventory['media_hosts'][file] = sorted(set(hosts))
    block = go('service/modeladmin/import_service').split('type ImportModelItem struct {')[1].split('}')[0]
    inventory['import_fields'] = re.findall(r'^\s*([A-Z]\w+)\s+', block, re.M)
    return inventory


def scope(data):
    fields = ['id', 'tier', 'target'] + KEY
    keys = sorted([[r[k] for k in fields] for r in data['rows']])
    return hashlib.sha256(json.dumps(keys, separators=(',', ':')).encode()).hexdigest()


def fields(obj, names, context):
    require(isinstance(obj, dict) and set(obj) == set(names.split()), context + ': wrong fields')


def string(value):
    return isinstance(value, str) and value.strip() and '\n' not in value


def strings(items, context):
    require(isinstance(items, list) and all(map(string, items)) and
            len(set(items)) == len(items), context + ': expected unique strings')


def reference(ref):
    path, _, name = ref.partition('#')
    require(re.fullmatch(r'(?:internal|lab|frontend/src|scripts|docs/compatibility)/[\w./-]+\.(?:go|mjs|js|ts|py|md)', path)
            and '..' not in path and name, 'invalid test reference: ' + ref)
    body = text(path)
    if path.endswith('.go'):
        require(path.endswith('_test.go') and re.search(r'^func ' + re.escape(name) + r'\(', body, re.M), ref)
    else:
        require(name in body, 'test marker not found: ' + ref)


def sources(data):
    doc = (HERE / 'sources.md').read_text(encoding='utf-8')
    areas = dict(re.findall(r'^- `([a-z]+)` → `(internal/[\w/]+.go)`', doc, re.M))
    for path in areas.values():
        text(path)
    ids, pins = set(), {}
    for line in doc.splitlines():
        if not line.startswith('['):
            continue
        link, checked, version, status, fact, area, targets = line.split(' | ')
        match = re.fullmatch(r'\[([\w.-]+)\]\((https://[^\s)]+)\)', link)
        if match is None:
            raise ValueError('invalid source link: ' + link)
        require(checked == data['checked'] and area in areas and fact and version
                and status and targets and set(targets.split()) <= TARGETS, 'invalid source: ' + link)
        key, url = match.groups()
        require(key not in ids, 'duplicate source: ' + key)
        ids.add(key)
        if '/releases/tag/' in url:
            require(url.endswith('/' + version), 'release mismatch: ' + key)
            pins[key] = version
    require(pins == data['versions'], 'release pins differ from sources.md')
    return ids


def sdk_pins(versions):
    releases = {'openai': 'openai-python', 'anthropic': 'anthropic-sdk-python', 'google-genai': 'python-genai'}
    for generation, suffix in [('earlier', '-earlier'), ('current', '')]:
        pins = unique([line.split('==') for line in text(f'lab/sdk/requirements{suffix}.txt').splitlines()])
        packages = json.loads(text(f'lab/sdk/{generation}.json'), object_pairs_hook=unique)['packages']
        require(packages == {name: pins[name] for name in releases}, generation + ': SDK snapshot pins')
        for name, key in releases.items():
            current = versions[key].lstrip('v')
            if generation == 'current':
                require(pins[name] == current, name + ': SDK differs from source register')
            else:
                require(tuple(map(int, pins[name].split('.'))) < tuple(map(int, current.split('.'))),
                        name + ': expected an earlier SDK release')


def grid_cases():
    """Static inventory only. Check actual registrations separately with --registrations."""
    spec = text(GRID_SPEC)
    providers = {key: wire.split(':')[0] for key, wire in WIRES.items()}
    declaration = re.search(r'const protocols = \{([^}]+)\}', spec)
    require(declaration and dict(re.findall(r"(\w+):\s*'(\w+)'", declaration[1])) == providers
            and 'const mapped = `lab-grid-${provider_type}`' in spec
            and 'test(`' + GRID_NAME + '`,' in spec, 'grid runner or fixture mapping changed')
    return {f'grid-{a}-{b}-{mode}': (WIRES[a], WIRES[b], mode, 'lab-grid-' + providers[b])
            for a, b, mode in itertools.product(WIRES, WIRES, ('json', 'stream'))}


def registered_grid(report):
    """Walk all suites: a title may appear more than once or in several projects."""
    for suite in report.get('suites', []):
        for spec in suite.get('specs', []):
            name = spec['title']
            if not name.startswith('grid-'):
                continue
            require(spec['file'] == Path(GRID_SPEC).name and spec['tests'], name + ': wrong grid spec')
            for test in spec['tests']:
                # status is skipped for everything in --list; inspect the declaration instead.
                require(test['expectedStatus'] == 'passed', name + ': skipped or expected to fail')
                yield name
        yield from registered_grid(suite)


def compare_grid(expected, actual):
    counts = Counter(actual)
    missing = sorted(expected - counts.keys())
    extra = sorted(counts.keys() - expected)
    duplicates = sorted(k for k, n in counts.items() if n > 1)
    require(not (missing or extra or duplicates),
            f'Playwright grid mismatch: missing={missing}, duplicates={duplicates}, extras={extra}')


def registrations(rows):
    expected = {row['id'] for row in rows if row['target'] == 'grid'}
    require(len(expected) == 32, 'expected 32 base grid names')
    lab = ROOT / 'lab'
    cli = lab / 'node_modules/@playwright/test/cli.js'
    require(cli.is_file(), 'install lab dependencies before --registrations')

    def listing(*args):
        proc = subprocess.run(['node', str(cli), 'test', '--list', '--reporter=json', *args],
                              cwd=lab, stdout=subprocess.PIPE)
        require(not proc.returncode, 'Playwright --list failed')
        report = json.loads(proc.stdout)
        require(not report['errors'], 'Playwright collection errors')
        return list(registered_grid(report))

    actual = listing()
    compare_grid(expected, actual)
    # Keep the real collector in the negative control: a correct template with
    # only JSON tests was indistinguishable from a complete grid to source checks.
    json_only = listing('--grep', 'grid-.*-json$')
    compare_grid({n for n in expected if n.endswith('-json')}, json_only)
    for label, names in [('JSON-only', json_only), ('duplicate', actual + actual[:1]),
                         ('extra', actual + ['grid-unexpected'])]:
        try:
            compare_grid(expected, names)
        except ValueError:
            continue
        raise ValueError(f'accepted {label} registrations')
    print('OK: 32 Playwright grid registrations; rejected JSON-only (16), duplicate and extra')


# Verified by running the strict client against db5166b with the same mock.
REFERENCE_FAILURES = {
    'grid-responses-chat-stream', 'grid-responses-messages-stream',
    'grid-messages-responses-stream', 'grid-responses-gemini-stream',
}


def phase(row, when):
    obs = row[when]
    context = row['id'] + '/' + when
    fields(obs, 'result route evidence test', context)
    result, route, proof = obs['result'], obs['route'], obs['evidence']
    require(result in OUTCOMES and route in ('native', 'lossless_translation', 'opt_in_fallback',
            'rejected', 'not_implemented', 'unknown'), context + ': result or route')
    require(proof in ('none', 'documentation', 'sdk', 'unit', 'gateway', 'live'), context + ': evidence')
    require(proof != 'live', context + ': no live observations in this snapshot')
    if row['target'] == 'grid':
        expected = 'native' if row['ingress'] == row['egress'] else 'lossless_translation'
        baseline_failure = when == 'before' and row['id'] in REFERENCE_FAILURES
        required_result = 'failed' if baseline_failure else 'success'
        required_route = 'unknown' if baseline_failure else expected
        require(result == required_result and route == required_route and proof == 'gateway'
                and obs['test'] == GRID_SPEC + '#' + GRID_NAME, context + ': wrong grid observation')
    elif when == 'before':
        if row['id'] == 'local-terminal':
            require((result, route, proof, obs['test']) == ('failed', 'native', 'unit',
                    'internal/gateway/refresh_stream_test.go#TestRefreshTerminalWithoutEOF'),
                    context + ': wrong terminal regression')
        else:
            require(result == 'unknown' and proof in ('none', 'documentation'),
                    context + ': no matching baseline observation')
    elif row['id'] in LOCAL_CASES:
        require((result, proof, obs['test']) == LOCAL_CASES[row['id']]
                and route == ('native' if result == 'success' else 'unknown'),
                context + ': wrong local observation')
    else:
        require(result in ('unknown', 'deferred') and proof in ('none', 'documentation', 'unit'),
                context + ': unverified target')
    if proof == 'documentation':
        require(row['sources'], context + ': missing reference')
    if proof in ('none', 'documentation'):
        require(obs['test'] is None and result in ('unknown', 'deferred'), context + ': no execution evidence')
    else:
        require(string(obs['test']), context + ': missing test')
        reference(obs['test'])
    if result in ('success', 'fallback'):
        allowed = ('native', 'lossless_translation') if result == 'success' else ('opt_in_fallback',)
        require(route in allowed and proof in ('gateway', 'live'), context + ': receiver proof required')
    if result == 'rejected':
        require(route == 'rejected' and proof in ('unit', 'gateway', 'live'), context + ': refusal proof')
    if result in ('unknown', 'deferred'):
        require(route in ('unknown', 'not_implemented'), context + ': unproven route')
    if result == 'success':
        require(row['capability'] != 'no', context + ': impossible capability')


def validate(data):
    fields(data, 'schema baseline checked versions inventory profiles adapters rows', 'matrix')
    require(data['schema'] == 1 and data['baseline'] == 'db5166b8803bda816153681ea8a1fe75b3109534'
            and data['checked'] == '2026-12-29', 'unexpected snapshot')
    actual = inventory()
    require(data['inventory'] == actual, 'review source inventory drift: ' + ', '.join(
        name for name in actual if data['inventory'].get(name) != actual[name]))
    require(actual['provider_types'] == actual['probe_specs'], 'probe registry differs')
    refs = sources(data)
    sdk_pins(data['versions'])
    profiles, adapters, rows = data['profiles'], data['adapters'], data['rows']
    for key, p in profiles.items():
        fields(p, 'name sources status', key)
        strings(p['sources'], key)
        require(string(p['name']) and p['status'] in ('documented', 'partial', 'cloud boundary',
                'facade', 'unresolved', 'deployment dependent', 'preset only', 'local only')
                and set(p['sources']) <= refs, key + ': invalid profile')
        require(p['sources'] or p['status'] in ('unresolved', 'preset only', 'local only'), key)
    for key, a in adapters.items():
        fields(a, 'files tests scope', key)
        for field in ('files', 'tests'):
            strings(a[field], key)
            require(a[field] and string(a['scope']), 'empty adapter: ' + key)
        for path in a['files']:
            require(re.fullmatch(r'internal/[\w/]+.go', path), path)
            text(path)
        for test in a['tests']:
            reference(test)
    ids, keys, used = set(), set(), set()
    remaining = grid_cases()
    for r in rows:
        fields(r, 'id tier client ingress operation mode profile model egress feature inputs outputs '
               'combination formats limits tools reasoning streaming state price units capability sources '
               'checked adapters target before after limitation', 'row')
        name = r['id']
        require(all(string(v) for k, v in r.items() if k not in ('before','after','adapters','sources')),
                'empty or invalid field in ' + str(name))
        key = tuple(r[k] for k in KEY)
        require(key not in keys and name not in ids, 'duplicate row ' + name)
        ids.add(name)
        keys.add(key)
        strings(r['sources'], name)
        strings(r['adapters'], name)
        require(r['profile'] in profiles and set(r['sources']) <= refs and r['adapters']
                and set(r['adapters']) <= adapters.keys(), name + ': dangling reference')
        used.update(r['adapters'])
        require(r['tier'] in ('A','B','C') and r['target'] in TARGETS and r['checked'] == data['checked']
                and r['capability'] in ('yes','no','conditional','unknown'), name + ': classification')
        require((r['mode'] == 'stream') == (r['streaming'] == 'SSE'), name + ': inconsistent streaming')
        if name in LOCAL_INPUTS:
            require(r['inputs'] == LOCAL_INPUTS[name], name + ': wrong fixture input')
        if name == 'local-repair':
            require(r['outputs'] == 'HTTP 502', name + ': expected upstream error')
        if name == 'local-client':
            require(r['client'] == INSTALLED_CLIENT and r['ingress'] == 'responses:v1'
                    and r['egress'] == 'openai:v1', name + ': installed converter or destination')
        elif '@' in r['client']:
            package, version = r['client'].split('@')
            require(data['versions'][package] == version, name + ': client version')
        if r['profile'] in data['versions']:
            require(r['egress'].endswith('@' + data['versions'][r['profile']]), name + ': server version')
        for when in ('before', 'after'):
            phase(r, when)
        if r['target'] == 'grid':
            require(remaining.pop(name, None) == (r['ingress'], r['egress'], r['mode'], r['model']),
                    name + ': wrong grid ID, wire, mode or mock model')
            require(r['inputs'] == r['outputs'] == 'text' and r['combination'] == 'single'
                    and r['formats'] == ('SSE' if r['mode'] == 'stream' else 'JSON'),
                    name + ': wrong grid payload')
    require(not remaining, 'incomplete 4 × 4 × 2 grid: ' + ', '.join(sorted(remaining)))
    require({r['profile'] for r in rows} == profiles.keys() and used == adapters.keys(), 'unused inventory')
    require({r['target'] for r in rows} == TARGETS, 'missing regression target')
    require(scope(data) == SCOPE, 'review fixed row keys; new digest: ' + scope(data))
    return len(refs)


def coverage(rows):
    pairs = Counter((r['before']['result'], r['after']['result']) for r in rows)
    results = [[sum(n for pair, n in pairs.items() if pair[i] == outcome)
                for outcome in OUTCOMES] for i in (0, 1)]
    changes = Counter()
    for (old, new), n in pairs.items():
        if new == 'success':
            changes['retained' if old == 'success' else 'newly evidenced'] += n
        if old == 'success' and new in ('failed', 'rejected', 'fallback'):
            changes['lost'] += n
        if old == 'success' and new in ('unknown', 'deferred'):
            changes['not reverified'] += n
        if old == 'failed' and new == 'rejected':
            changes['corrected refusals'] += n
    return results, changes


def render(data):
    lines = ['# Compatibility baseline', '',
             f"{data['checked']} · `{data['baseline']}` · generated from [matrix.json](matrix.json).",
             '', '[Sources](sources.md) · [Changes and evidence rules](changes.md)', '',
             'Rows describe test targets, **not available routes**. Capability refers to the specified '
             'contract, not the gateway. Unknown is neither support nor denial. Test symbols in the '
             'inventory are review anchors only. Prices are unknown unless independently sourced. '
             'A cancellation or an expected upstream error does not count as successful delivery.', '',
             '## Coverage', '']

    def table(labels, records):
        lines.extend([' | '.join(labels), '|'.join(['---'] * len(labels))])
        for record in records:
            lines.append(' | '.join(str(cell).replace('|', r'\|') for cell in record))
        lines.append('')

    rows = data['rows']
    stats = []
    changes = []
    headings = ['newly evidenced', 'retained', 'corrected refusals', 'lost', 'not reverified']
    for group, subset in [('All', rows), ('Grid', [r for r in rows if r['target'] == 'grid']),
                          ('Other', [r for r in rows if r['target'] != 'grid'])]:
        counts, delta = coverage(subset)
        stats.extend([[group, name, len(subset)] + values for name, values in zip(('before', 'after'), counts)])
        changes.append([group] + [delta[h] for h in headings])
    table(['Set','Phase','Rows'] + OUTCOMES, stats)
    table(['Set'] + headings, changes)
    lines.extend(['## Provider research', ''])
    table(['Profile', 'Family', 'Status', 'Sources', 'Rows'],
          ((key, p['name'], p['status'], ', '.join(p['sources']) or '—',
            sum(r['profile'] == key for r in rows)) for key, p in data['profiles'].items()))
    lines.extend(['## Source inventory', '', 'Preset values are UI defaults, not provider attestations.', ''])
    inv = data['inventory']
    table(['Preset', 'Base', 'Wires', 'Probe prefill'],
          ((key, '`' + item['base'] + '`', ', '.join(item['wires']), item['probe'] or '—')
           for key, item in inv['presets'].items()))
    for name in ('routes','provider_types','gemini_actions','import_fields','speech','video_probes'):
        lines.extend(['**' + name.replace('_',' ').title() + ':** ' + ', '.join(
            f'`{v}`' for v in inv[name]), ''])
    for name in ('media_hosts', 'video_prefixes'):
        table([name.replace('_',' ').title(), 'Literals in code'],
              ((k, ', '.join(v)) for k, v in inv[name].items()))
    table(['Adapter or shared surface','Boundary','Related tests (not results)'],
          ((k, a['scope'], '<br>'.join('`' + t.split('#')[1] + '`' for t in a['tests']))
           for k, a in data['adapters'].items()))

    def observation(o):
        return ' / '.join(filter(None, (o['result'], o['route'], o['evidence'], o['test'])))

    for title, subset in [('Text grid', [r for r in rows if r['target'] == 'grid']),
                          ('Feature and provider targets', [r for r in rows if r['target'] != 'grid'])]:
        lines.extend(['## ' + title, '', 'Phase cells: result / route / evidence / test if recorded.', ''])
        table(['ID','Tier / target','Client','Ingress','Operation / mode','Profile','Model','Egress',
               'Feature','Capability','Before','After'],
              ((r['id'], r['tier'] + ' / ' + r['target'], r['client'], r['ingress'],
                r['operation'] + ' / ' + r['mode'], r['profile'], r['model'], r['egress'], r['feature'],
                r['capability'], observation(r['before']), observation(r['after'])) for r in subset))
    lines.extend(['## Feature details', '', 'Grid defaults: stateless text → text, single modality, '
                  'JSON or SSE, no tools requested. Grid model IDs are the mapped receiver fixtures, '
                  'not the random public aliases. See JSON for all fields and adapter paths.', ''])
    cols = 'id inputs outputs combination formats limits tools reasoning streaming state price units sources checked limitation'.split()
    table(cols, ([' '.join(r[c]) if c == 'sources' else r[c] for c in cols]
                 for r in rows if r['target'] != 'grid'))
    return '\n'.join(lines)


def negative_controls(data):
    """Try corruptions in memory, including valid references to the wrong tests."""
    rows = {r['id']: r for r in data['rows']}
    total = 0

    def reject(obj, **changes):
        nonlocal total
        original = obj.copy()
        obj.update(changes)
        try:
            validate(data)
        except ValueError:
            total += 1
        else:
            raise ValueError(f'accepted corruption: {changes}')
        finally:
            obj.update(original)

    for name in REFERENCE_FAILURES:
        reject(rows[name], before=rows[name]['after'])
        reject(rows[name], after=rows[name]['before'])
    for when in ('before', 'after'):
        for name in ('grid-chat-chat-json', 'grid-messages-gemini-stream'):
            obs = rows[name][when]
            reject(obs, result='failed')
            reject(obs, result='unknown', route='unknown', evidence='none', test=None)
            reject(obs, evidence='unit')
            reject(obs, evidence='live')
            reject(obs, test=rows['local-mix']['after']['test'])
            reject(obs, test=GRID_SPEC + '#grid-${ingress}-${out}')
            reject(obs, route='native' if obs['route'] != 'native' else 'lossless_translation')
    reject(data, rows=[r for r in data['rows'] if r['id'] != 'grid-responses-chat-stream'])
    reject(rows['grid-chat-messages-json'], model='lab-grid-messages')
    reject(rows['grid-gemini-chat-stream'], model='lab-grid-gemini')
    reject(rows['local-client'], client='hermes-agent@' + data['versions']['hermes-agent'])
    reject(rows['local-client'], egress='responses:v1')
    for name in LOCAL_INPUTS:
        reject(rows[name], inputs='text + image')
    reject(rows['local-repair'], outputs='text')
    reject(rows['local-skip']['after'], test=rows['local-cancel']['after']['test'])
    for name in ('local-repair', 'local-cancel', 'local-skip', 'local-mix'):
        reject(rows[name], before=rows['local-mix']['after'])
    for name in ('local-repair', 'local-cancel', 'local-usage', 'dash-video-create'):
        reject(rows[name]['after'], result='success', route='native', evidence='gateway')
    validate(data)
    print(f'OK: rejected {total} in-memory corruptions')


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--write', action='store_true', help='regenerate matrix.md after validation')
    parser.add_argument('--self-test', action='store_true', help='run in-memory negative controls')
    parser.add_argument('--registrations', action='store_true', help='compare installed Playwright tests to grid IDs')
    args = parser.parse_args()
    data = json.loads((HERE / 'matrix.json').read_text(encoding='utf-8'), object_pairs_hook=unique)
    count = validate(data)
    if args.registrations:
        registrations(data['rows'])
    if args.self_test:
        negative_controls(data)
    md = HERE / 'matrix.md'
    expected = render(data)
    if args.write:
        md.write_text(expected, encoding='utf-8')
    require(md.read_text(encoding='utf-8') == expected, 'stale matrix.md; run check.py --write')
    print(f"OK: {count} sources, {len(data['versions'])} releases, {len(data['profiles'])} profiles, "
          f"{len(data['adapters'])} adapter/surface records, {len(data['rows'])} rows (32 grid)")
    for label, totals in zip(('before', 'after'), coverage(data['rows'])[0]):
        print(label + ':', dict(zip(OUTCOMES, totals)))


if __name__ == '__main__':
    try:
        main()
    except (OSError, ValueError, KeyError, TypeError, IndexError, AttributeError) as error:
        sys.exit(f'compatibility: {error}')
