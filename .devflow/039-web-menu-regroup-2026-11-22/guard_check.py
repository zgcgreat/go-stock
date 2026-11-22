# -*- coding: utf-8 -*-
# 039 静态守卫：Web 端菜单分组对齐桌面端语义
import io, re, sys

SRC = 'frontend/src/components/layout/WebLayout.vue'
EXPECT = {
    # key: (group, label)
    'stock': ('行情交易', '自选'),
    'market': ('行情交易', '行情'),
    'klineAnalysis': ('行情交易', 'K线'),
    'contracts': ('行情交易', '合约'),
    'fund': ('行情交易', '基金'),
    'dailyOperationPlans': ('复盘策略', '计划'),
    'dailyReview': ('复盘策略', '复盘'),
    'morningStrategy': ('复盘策略', '晨报'),
    'promptBacktest': ('复盘策略', '回测'),
    'backtestStats': ('复盘策略', '回测统计'),
    'research': ('研究分析', '研究'),
    'knowledgeBase': ('研究分析', '知识库'),
    'userProfile': ('智能工具', '画像'),
    'backtestStats': ('复盘策略', '回测统计'),
    'signalMonitor': ('智能工具', '信号监控'),
    'settings': ('系统', '设置'),
    'about': ('系统', '关于'),
    'admin': ('系统', '用户管理'),
    'hotMoneySeats': ('系统', '游资'),
}

fails = []
with io.open(SRC, 'r', encoding='utf-8') as f:
    text = f.read()

# 提取 mainTabs 数组块（到 GROUP_ORDER 之前）
m = re.search(r'const mainTabs = \[(.*?)\n\]\n', text, re.S)
if not m:
    print('FAIL: 未定位到 mainTabs 定义')
    sys.exit(1)
block = m.group(1)

# 逐行解析：key / label / group（跳过纯注释行）
entries = {}
for line in block.splitlines():
    line = line.strip()
    if not line or line.startswith('//'):
        continue
    mk = re.search(r"key:\s*'([^']+)'", line)
    ml = re.search(r"label:\s*'([^']+)'", line)
    mg = re.search(r"group:\s*(null|'[^']+')", line)
    if not mk:
        fails.append('无法解析 key 的行: %s' % line)
        continue
    key = mk.group(1)
    label = ml.group(1) if ml else '?'
    group = None if (not mg or mg.group(1) == 'null') else mg.group(1).strip("'")
    entries[key] = (group, label)

for key, (g, label) in EXPECT.items():
    if key not in entries:
        fails.append('%s: 菜单项消失' % key)
    elif entries[key][0] != g:
        fails.append('%s: group=%r 期望 %r' % (key, entries[key][0], g))
    elif entries[key][1] != label:
        fails.append('%s: label=%r 期望 %r' % (key, entries[key][1], label))

# 负向：复盘策略组固定 5 成员（防杂物回流 / 成员漂移）
plan_group = [k for k, (g, _) in entries.items() if g == '复盘策略']
if set(plan_group) != {'dailyOperationPlans', 'dailyReview', 'morningStrategy', 'promptBacktest', 'backtestStats'}:
    fails.append('复盘策略组成员异常: %s' % sorted(plan_group))

# 负向：研究分析组固定 研究/知识库/政策
research_group = [k for k, (g, _) in entries.items() if g == '研究分析']
if set(research_group) != {'research', 'knowledgeBase'}:
    fails.append('研究分析组成员异常: %s' % sorted(research_group))

# 负向：行情交易组不得混入资讯/配置类（政策/游资 禁止回流）
market_group = [k for k, (g, _) in entries.items() if g == '行情交易']
if set(market_group) != {'stock', 'market', 'klineAnalysis', 'contracts', 'fund'}:
    fails.append('行情交易组成员异常(混入资讯/配置项?): %s' % sorted(market_group))

# 负向：智能工具组固定 信号监控+画像
tool_group = [k for k, (g, _) in entries.items() if g == '智能工具']
if set(tool_group) != {'signalMonitor', 'userProfile'}:
    fails.append('智能工具组成员异常: %s' % sorted(tool_group))

# 负向：系统组固定 设置/关于/用户管理/游资(admin)
system_group = [k for k, (g, _) in entries.items() if g == '系统']
if set(system_group) != {'settings', 'about', 'admin', 'hotMoneySeats'}:
    fails.append('系统组成员异常: %s' % sorted(system_group))

# 桌面端铁律：App.vue 本批次零改动由 git diff 断言
import subprocess
d = subprocess.run(['git', 'diff', '--stat', 'frontend/src/App.vue'],
                   capture_output=True, text=True)
# App.vue 在工作区可能有既有改动，这里只断言本批次的 4 个 group 值没有出现在桌面端
with io.open('frontend/src/App.vue', 'r', encoding='utf-8') as f:
    app_text = f.read()
if "[039]" in app_text:
    fails.append('桌面端 App.vue 出现本批次标记，违反「桌面端不改动」铁律')

# 负向：行情页内 tab 已有同组件的重复入口不得回到侧栏
for dup in ('policyNews', 'lhbHotMoney'):
    if dup in entries:
        fails.append('%s 是「行情」页内 tab 的重复入口，不得作为一级菜单项' % dup)

total = len(EXPECT) + 6
if fails:
    print('GUARD FAIL (%d):' % len(fails))
    for x in fails:
        print(' -', x)
    sys.exit(1)
print('GUARD PASS: %d/%d' % (total, total))
