"""038 静态守卫：AI 菜单下线，其余能力保持。"""
import pathlib, sys

ROOT = pathlib.Path(r"e:/LLM/go-stock")
WL = ROOT / "frontend/src/components/layout/WebLayout.vue"
FAA = ROOT / "frontend/src/components/FloatingAgentAssistant.vue"
SMP = ROOT / "frontend/src/components/SignalMonitorPanel.vue"
APP = ROOT / "frontend/src/App.vue"
RTR = ROOT / "frontend/src/router/router.js"

results = []
def check(name, cond, detail=""):
    results.append((name, bool(cond), detail))

wl = WL.read_text(encoding="utf-8")
fa = FAA.read_text(encoding="utf-8")
sm = SMP.read_text(encoding="utf-8")
app = APP.read_text(encoding="utf-8")
rtr = RTR.read_text(encoding="utf-8")

# AC1′ 菜单项下线：mainTabs 中不存在 key='agent' / label:'AI' 的项；Robot import 已清理
check("G1 mainTabs 无 agent 菜单项", "key: 'agent', label: 'AI'" not in wl)
check("G2 Robot import 已清理", "from '@vicons/fa'" not in wl)
check("G3 保留 038 下线说明注释", "[038] AI 菜单项已下线" in wl)

# AC2′ 右侧抽屉 + 浮标 + 信号监控菜单未受影响
check("G4 FloatingAgentAssistant 抽屉常驻渲染未动", "'drawer-open': panelVisible" in fa)
check("G5 AI 浮标位置键未变", "go-stock.trigger.ai" in fa)
check("G6 VIP2 门槛未动", "vipLevel.value ?? 0) < 2" in fa)
check("G7 信号监控菜单项仍在", "action: 'openSignalMonitor'" in wl)
check("G8 信号监控事件监听仍在", "go-stock:open-signal-monitor" in sm)
check("G9 App.vue 仍挂两个顶层组件", "FloatingAgentAssistant" in app and "SignalMonitorPanel" in app)

# AC3′ 全页路由与映射保留
check("G10 /agent 路由保留", "name: 'agent'" in rtr)
check("G11 ROUTE_TAB_MAP.agent 保留", "agent: 'agent'" in wl)

passed = sum(1 for _, ok, _ in results if ok)
for name, ok, detail in results:
    print(f"{'PASS' if ok else 'FAIL'}  {name}{(' — ' + detail) if detail else ''}")
print(f"\n{passed}/{len(results)} passed")
sys.exit(0 if passed == len(results) else 1)
