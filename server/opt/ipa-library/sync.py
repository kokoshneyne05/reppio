"""Publish only the public catalog and artwork from the upstream cache."""
import json, os, re, sys, tempfile, yaml
from pathlib import Path
src, target = map(Path, sys.argv[1:])
def write(path, data):
    with tempfile.NamedTemporaryFile(dir=target,delete=False) as f:
        f.write(data)
        os.fchmod(f.fileno(),0o644)
    os.replace(f.name,path)
def read(path,maximum):
    with os.fdopen(os.open(path,os.O_RDONLY|os.O_NOFOLLOW|os.O_NONBLOCK),'rb') as f:
        b=f.read(maximum+1)
        if len(b)>maximum: raise ValueError('oversize')
        return b
index=yaml.safe_load(read(src/'index.v2.yaml',4<<20))
assert index['store']['id']=='hyperion-cs/appleseum-store'
products={p['id']:p for p in index['products']}
cats={c['id']:c['name']['ru'] for c in index['categories']}
rows={}
for b in index['bundles']:
    p=products[b['productId']] if 'productId' in b else b
    key='product:'+p['id'] if p is not b else b['id']
    for v in b['versions']:
        stamp=v.get('releasedAt') or v.get('publishedAt') or ''
        if not isinstance(stamp,str):stamp=str(stamp)
        if key in rows and stamp<=rows[key]['date']: continue
        icon=p.get('icon') or b.get('icon','')
        rows[key]=dict(id=key,name=p['name'],alias=' '.join(p.get('aliases',[])),category=', '.join(cats.get(c,'') for c in p.get('categories',[])),version=v['version'],size=v['file']['size'],ios=v.get('minOs',''),date=stamp,icon=icon,source='store',bundle=b['id'])
assert len(rows)>0
target.mkdir(exist_ok=True,mode=0o755)
for a in rows.values():
    name=a['icon']
    if not re.fullmatch('[a-f0-9]+[.]png',name): a['icon']='';continue
    dest=target/name
    if not dest.exists():
        try:
            data=read(src/'icons'/name,2<<20)
            if data.startswith(b'\x89PNG'):write(dest,data)
        except FileNotFoundError: pass
data=json.dumps(dict(release=index['releaseId'],apps=rows),ensure_ascii=False).encode()
if not (target/'catalog.json').exists() or (target/'catalog.json').read_bytes()!=data:
    write(target/'catalog.json',data)
    print(index['releaseId'],len(rows))
