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
import sys

HERE = Path(__file__).resolve().parent
ROOT = HERE.parents[1]
KEY = "client ingress operation mode profile model egress feature".split()
SCOPE = "09ca5b0cb97c244b2e38dd463e7fa5158fe892f2c75034932a48a0c114c48880"
WIRES = ("chat", "responses", "messages", "gemini")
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


def phase(row, when):
    obs = row[when]
    context = row['id'] + '/' + when
    fields(obs, 'result route evidence test', context)
    result, route, proof = obs['result'], obs['route'], obs['evidence']
    require(result in OUTCOMES and route in ('native', 'lossless_translation', 'opt_in_fallback',
            'rejected', 'not_implemented', 'unknown'), context + ': result or route')
    require(proof in ('none', 'documentation', 'sdk', 'unit', 'gateway', 'live'), context + ': evidence')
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
        if row['target'] == 'grid':
            expected = 'native' if row['ingress'] == row['egress'] else 'lossless_translation'
            require(route == expected, context + ': wrong grid route')


def validate(data):
    fields(data, 'schema baseline checked versions inventory profiles adapters rows', 'matrix')
    require(data['schema'] == 1 and data['baseline'] == 'db5166b8803bda816153681ea8a1fe75b3109534'
            and data['checked'] == '2026-12-29', 'unexpected snapshot')
    actual = inventory()
    require(data['inventory'] == actual, 'review source inventory drift: ' + ', '.join(
        name for name in actual if data['inventory'].get(name) != actual[name]))
    require(actual['provider_types'] == actual['probe_specs'], 'probe registry differs')
    refs = sources(data)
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
    ids, keys, grid, used = set(), set(), set(), set()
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
        if '@' in r['client']:
            package, version = r['client'].split('@')
            require(data['versions'][package] == version, name + ': client version')
        if r['profile'] in data['versions']:
            require(r['egress'].endswith('@' + data['versions'][r['profile']]), name + ': server version')
        for when in ('before', 'after'):
            phase(r, when)
        if r['target'] == 'grid':
            grid.add(name)
    require(grid == {f'grid-{a}-{b}-{m}' for a, b, m in itertools.product(WIRES, WIRES, ('json','stream'))},
            'incomplete 4 × 4 × 2 grid')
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
             'inventory are review anchors only. Prices are unknown unless independently sourced.', '',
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
                  'JSON or SSE, no tools requested. See JSON for all fields and adapter paths.', ''])
    cols = 'id inputs outputs combination formats limits tools reasoning streaming state price units sources checked limitation'.split()
    table(cols, ([' '.join(r[c]) if c == 'sources' else r[c] for c in cols]
                 for r in rows if r['target'] != 'grid'))
    return '\n'.join(lines)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--write', action='store_true', help='regenerate matrix.md after validation')
    args = parser.parse_args()
    data = json.loads((HERE / 'matrix.json').read_text(encoding='utf-8'), object_pairs_hook=unique)
    count = validate(data)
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
