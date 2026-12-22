#!/usr/bin/env python3
"""MyMusicWebsite deployment smoke test. Python 3.8+, no credentials needed."""
import argparse
from html.parser import HTMLParser
import json
from pathlib import Path
import sys
import time
from urllib.parse import urljoin, urlsplit
from urllib.request import Request, urlopen

class Modules(HTMLParser):
    def __init__(self):
        super().__init__()
        self.sources = []

    def handle_starttag(self, tag, attrs):
        a = dict(attrs)
        if tag == 'script' and a.get('type') == 'module' and a.get('src'):
            self.sources.append(a['src'])

def entry(data, prefix):
    parser = Modules()
    parser.feed(data.decode('utf-8'))
    for src in parser.sources:
        if src.startswith(prefix + 'assets/') and urlsplit(src).path.endswith('.js'):
            return src
    raise ValueError(prefix + ' 缺少 Vite 入口')

def get(path):
    url = urljoin(args.url, path)
    with urlopen(Request(url, headers={'Cache-Control': 'no-cache', 'Accept-Encoding': 'identity'}), timeout=8) as r:
        if r.status != 200 or r.url != url:
            raise ValueError(path + ' 状态异常或发生重定向')
        data = r.read(16 * 1024 * 1024 + 1)
        if not data or len(data) > 16 * 1024 * 1024:
            raise ValueError(path + ' 为空或超过 16 MiB')
        return data, r.headers.get_content_type()

def check():
    info = json.loads(get('/api/health')[0])
    deps = info.get('dependencies', {})
    version = info.get('version')
    if info.get('status') != 'ok' or deps.get('sqlite') != 'ok' or not version:
        raise ValueError('API 或 SQLite 状态异常')
    if args.version and version != args.version:
        raise ValueError(f'版本不匹配，当前 {version}，期望 {args.version}')
    if deps.get('redis') == 'down':
        raise ValueError('Redis 不可用')
    print(f'API {version} SQLite OK Redis {deps.get("redis")}')
    pages = [('/', 'Web')]
    if not args.skip_admin:
        pages.append(('/admin/', 'Admin'))
    for prefix, name in pages:
        src = entry(get(prefix)[0], prefix)
        data, mime = get(src)
        if 'javascript' not in mime or data.lstrip().startswith(b'<'):
            raise ValueError(src + ' 未返回 JavaScript')
        if args.dist:
            root = args.dist / name / 'dist'
            expected = entry((root / 'index.html').read_bytes(), prefix)
            if src != expected or data != (root / urlsplit(expected).path[len(prefix):]).read_bytes():
                raise ValueError(name + ' 入口与发布包不一致')
        print(name, src, 'OK')

if __name__ == '__main__':
    cli = argparse.ArgumentParser(description=__doc__)
    cli.add_argument('url', help='站点根地址，如 https://music.demo.lycarus.cn')
    cli.add_argument('--version', help='期望完整版本号，如 v1.2.3')
    cli.add_argument('--dist', type=Path, help='包含 Web/dist 和 Admin/dist 的解压目录')
    cli.add_argument('--skip-admin', action='store_true', help='公网不开放管理台时跳过')
    cli.add_argument('--attempts', type=int, default=3)
    args = cli.parse_args()
    u = urlsplit(args.url)
    if u.scheme not in ('http','https') or not u.hostname or u.username or u.path not in ('','/') or u.query or u.fragment or args.attempts < 1:
        cli.error('请使用不含凭据的 HTTP(S) 根地址和正数重试次数')
    for i in range(args.attempts):
        try:
            check()
            print('PASS', '后端版本已核对' if args.version else '未指定后端版本',
                  '入口文件已比对' if args.dist else '仅检查前端可访问性')
            sys.exit(0)
        except (OSError, ValueError, AttributeError, TypeError) as e:
            print('FAIL', e, file=sys.stderr)
            if i + 1 < args.attempts:
                time.sleep(3)
    sys.exit(1)
