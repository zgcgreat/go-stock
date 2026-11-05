#!/usr/bin/env python3
# -*- coding: utf-8 -*-
"""_static_routes.py —— 解析 server.go 的路由注册，输出「行号/组/方法/路径/handler/中间件」。

static_checks.sh 的 STATIC-03 / STATIC-05 都需要这个解析结果，
而且基线差集要用**同一个解析器**跑基线的 server.go，否则两侧口径不一致，
差集结果没有意义。

输出格式（TSV）：
    行号 \t 组变量 \t HTTP方法 \t 完整路径 \t handler \t 生效的中间件(|-分隔)

设计要点：
  1. gin 的 Group() 会**继承**父组的中间件，子组再叠加自己的 —— 必须模拟，
     否则受保护子组的路由会被误判为「没挂 AuthRequired」。
  2. 路由行支持 inline 中间件：auth.POST("/logout", middleware.AuthRequired(), handlers.Logout)
  3. Windows 版 Python 的 stdout 默认输出 CRLF，调用方需自行 tr -d '\\r'。
"""

import re
import sys

GROUP_RE = re.compile(r'^\s*(\w+)\s*:=\s*(\w+)\.Group\("([^"]*)"\)')
USE_RE = re.compile(r'^\s*(\w+)\.Use\(([^)]*)\)')
ROUTE_RE = re.compile(
    r'^\s*(\w+)\.(GET|POST|PUT|DELETE|PATCH)\("([^"]*)"\s*,\s*(.*)$')
MW_RE = re.compile(r'middleware\.(\w+)\s*\(\)')
HANDLER_RE = re.compile(r'([A-Za-z0-9_]+(?:\.[A-Za-z0-9_]+)*)\s*\)?\s*$')


def parse(path):
    """解析 server.go，返回 [(lineno, group, method, fullpath, handler, middlewares)]。"""
    with open(path, encoding='utf-8') as fh:
        src = fh.read().splitlines()

    groups = {'v1': {'prefix': '/api/v1', 'mw': []}}
    out = []

    for lineno, line in enumerate(src, 1):
        m = GROUP_RE.match(line)
        if m:
            var, parent, prefix = m.groups()
            pinfo = groups.get(parent, {'prefix': '', 'mw': []})
            groups[var] = {'prefix': pinfo['prefix'] + prefix,
                           'mw': list(pinfo['mw'])}
            continue

        m = USE_RE.match(line)
        if m:
            var, mw = m.groups()
            if var in groups:
                groups[var]['mw'].append(mw)
            continue

        m = ROUTE_RE.match(line)
        if m:
            var, method, rpath, args = m.groups()
            info = groups.get(var, {'prefix': '', 'mw': []})
            inline = MW_RE.findall(args)
            hmatch = HANDLER_RE.search(args)
            handler = hmatch.group(1) if hmatch else ''
            mws = list(info['mw']) + inline
            out.append((lineno, var, method, info['prefix'] + rpath,
                        handler, '|'.join(mws)))

    return out


def main():
    if len(sys.argv) < 2:
        sys.stderr.write('用法: _static_routes.py <server.go 路径>\n')
        return 1
    for row in parse(sys.argv[1]):
        print('\t'.join(str(x) for x in row))
    return 0


if __name__ == '__main__':
    sys.exit(main())
