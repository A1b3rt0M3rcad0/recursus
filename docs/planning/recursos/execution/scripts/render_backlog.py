#!/usr/bin/env python3
"""Validate and render GitHub issue bodies offline. Never calls GitHub."""
import argparse, csv, hashlib, json, re
from pathlib import Path
ROOT = Path(__file__).resolve().parents[2]
B = json.loads((ROOT/'execution/backlog.json').read_text())
T = B['tickets']
KEYS = {t['key'] for t in T}
MARKER = re.compile(r'<!-- ticket:(R-\d{3}) -->')
PARENT = ROOT/'execution/templates/issue-principal.md'

def validate():
    assert len(T) == len(KEYS) == 31
    seen = {}
    for t in T:
        k = t['key']; deps = t['dependencies']
        assert k not in seen and len(deps) == len(set(deps))
        assert all(d in seen for d in deps), f'bad dependency: {k}: {deps}'
        assert t['wave'] == 1 + max((seen[d] for d in deps), default=0)
        seen[k] = t['wave']
        p = ROOT/t['file']; assert p.is_file() and p.resolve().is_relative_to(ROOT)
        s = p.read_text()
        for tag in ('I01','I02','I03','I04','T01','T02','S01','Q01','Q02','Q03','M01','M02','M03','M04'):
            assert f'- [ ] **{tag} —' in s, (k,tag)
    assert set(MARKER.findall(PARENT.read_text())) == KEYS and len(MARKER.findall(PARENT.read_text())) == 31
    with (ROOT/'issues/INDEX.csv').open() as f:
        rows = list(csv.DictReader(f))
    assert [r['id'] for r in rows] == [t['key'] for t in T]
    assert all(r['depends_on'].split(';') == t['dependencies'] if r['depends_on'] else not t['dependencies'] for r,t in zip(rows,T))
    return {'tickets':len(T),'dependencies':sum(len(t['dependencies']) for t in T),'waves':max(seen.values()),'mvp':sum(t['phase']=='MVP' for t in T)}

def load_map(path):
    data = json.loads(path.read_text())
    assert data['repository'] == B['repository']
    assert re.fullmatch('[0-9a-f]{40}',data['baseline_sha']), 'baseline commit SHA required'
    assert data['branch'] and data['kanban'].startswith('https://github.com/'), 'branch and verified board URL required'
    ids = [data['parent'], *data['tickets'].values()]
    assert set(data['tickets']) <= KEYS
    for entry in ids:
        assert type(entry['number']) is int and entry['number'] > 0
        assert type(entry['id']) is int and entry['id'] > 0
    assert len({v['number'] for v in ids}) == len(ids)
    assert len({v['id'] for v in ids}) == len(ids)
    return data

def render(dest, data=None):
    dest.mkdir(parents=True,exist_ok=False) # never overwrite existing issue bodies
    numbers = {k:'#'+str(v['number']) for k,v in data['tickets'].items()} if data else {}
    parent_ref = '#'+str(data['parent']['number']) if data else 'A cadastrar (RECURSOS-EPIC-v2)'
    baseline = data['baseline_sha'] if data else 'A confirmar antes da publicação'
    parent = PARENT.read_text().replace('{BASELINE}',baseline).replace('{KANBAN}',data['kanban'] if data else 'A cadastrar').replace('{BRANCH}',data['branch'] if data else 'A confirmar')
    for t in T:
        k = t['key']; parent = parent.replace('{{'+k+'}}',numbers.get(k,k))
        s = (ROOT/t['file']).read_text().replace('{PARENT}',parent_ref).replace('{SELF}',numbers.get(k,'A cadastrar'))
        s = s.replace('**Dependências:** '+(', '.join(t['dependencies']) or 'Nenhuma'),'**Dependências:** '+(', '.join(numbers.get(d,d) for d in t['dependencies']) or 'Nenhuma'))
        link = f"https://github.com/{B['repository']}/blob/{baseline}/docs/planning/recursos/{t['file']}" if data else 'A confirmar após merge da documentação'
        s = f'<!-- recursos-ticket:{k} -->\n\n**Baseline da mini-SPEC:** {link}\n**Dependências lógicas:** {", ".join(t["dependencies"]) or "Nenhuma"}\n\n'+s
        (dest/(k+'.md')).write_text(s)
    (dest/'issue-principal.md').write_text(parent)
    print('Rendered',len(T)+1,'new bodies. Review before publishing; never overwrite live checklists.')

if __name__=='__main__':
    p = argparse.ArgumentParser(); p.add_argument('--validate',action='store_true'); p.add_argument('--render',type=Path); p.add_argument('--mapping',type=Path)
    a=p.parse_args(); print(json.dumps(validate(),ensure_ascii=False))
    if a.render: render(a.render,load_map(a.mapping) if a.mapping else None)
