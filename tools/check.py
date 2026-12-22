"""Offline smoke test for the archived Reppio build. Uses temporary data only."""
import io
import os
import secrets
import shutil
import sqlite3
import sys
import tempfile
from pathlib import Path

sys.dont_write_bytecode = True
ROOT = Path(__file__).resolve().parents[1]
APP = ROOT / 'server/opt/ipa-library'
CACHE = ROOT / 'server/var/lib/ipa-catalog'


def run():
    with tempfile.TemporaryDirectory(prefix='reppio-check-') as name:
        work = Path(name)
        portal = work / 'portal'
        data = work / 'data'
        shutil.copytree(APP, portal, ignore=shutil.ignore_patterns('*.hash', '__pycache__', '*.db', '*.sqlite*'))
        os.environ['PORTAL_DATA'] = str(data)
        os.environ['PORTAL_CACHE'] = str(CACHE)
        sys.path.insert(0, str(portal))
        import server
        if server.ROOT != portal or server.DATA != data:
            raise RuntimeError('Unexpected path')
        (portal / 'initial.hash').write_text(server.password_hash(secrets.token_urlsafe(48)), encoding='utf-8')
        server.init()
        (portal / 'initial.hash').unlink()
        server.init()
        db = sqlite3.connect(data / 'catalog.sqlite')
        try:
            if db.execute('PRAGMA integrity_check').fetchone()[0] != 'ok':
                raise RuntimeError('SQLite check failed')
            objects = db.execute("SELECT type,sql FROM sqlite_master WHERE sql IS NOT NULL AND name NOT LIKE 'sqlite_%' ORDER BY CASE type WHEN 'table' THEN 0 WHEN 'index' THEN 1 ELSE 2 END,rowid").fetchall()
            print('SQLite OK:', {k:sum(t==k for t,_ in objects) for k in ('table','index','trigger')})
        finally:
            db.close()
        tests = [
            (server.IPA, '/', 200), (server.IPA, '/gate/mini', 200),
            (server.IPA, '/gate/mini.js', 200), (server.IPA, '/gate/install', 200),
            (server.PANEL, '/', 200), (server.PANEL, '/gate/panel.js', 200),
            (server.IPA, '/gate/panel.js', 404), (server.IPA, '/gate/admin.js', 404)
        ]
        for host, url, expected in tests:
            request = {'HTTP_HOST': host, 'PATH_INFO': url, 'REQUEST_METHOD': 'GET',
                       'wsgi.input': io.BytesIO(), 'REMOTE_ADDR': '127.0.0.1',
                       'QUERY_STRING': '', 'wsgi.url_scheme': 'https'}
            results = []
            body = b''.join(server.app(request, lambda status, headers: results.append(int(status.split()[0]))))
            if results != [expected] or not body:
                raise RuntimeError((host, url, results, expected))
        print('HTTP routes OK:', len(tests))
        return '-- Reppio rp14. Structure only. No account data.\n\n' + '\n\n'.join(sql.strip() + ';' for _,sql in objects) + '\n'


if __name__ == '__main__':
    schema = run()
    sql = ROOT / 'docs/catalog-schema.sql'
    if sql.exists() and sql.read_text(encoding='utf-8') != schema:
        raise SystemExit('Schema mismatch')
