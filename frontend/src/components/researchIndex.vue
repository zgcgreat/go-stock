<script setup>
import {computed, h, defineAsyncComponent, onBeforeMount, onBeforeUnmount, onMounted,onUnmounted, ref,reactive, watch} from 'vue'
import { GetAIResponseResultList } from '../../wailsjs/go/main/AgentService';
import {NButton, NEllipsis, NText} from "naive-ui";
import ResearchReport from "./researchReport.vue";
import AiRecommendStocksList from "./aiRecommendStocksList.vue";
import PromptTemplateList from "./promptTemplateList.vue";
import AllStockList from "./allStockList.vue";
import AllStockInfoList from "./allStockInfoList.vue";
import CronTaskManager from "./cron-task-manager.vue";
import TradingRecordManager from "./TradingRecordManager.vue";
import StockChangesMonitor from "./stockChangesMonitor.vue";
import TdxUnusualStatsPanel from "./TdxUnusualStatsPanel.vue";
import MCPServiceManager from "./mcp-server-manager.vue";
// skill-manager 内部静态导入 vue-codemirror/@codemirror（约 1.7MB），
// 转为异步组件：首次渲染该页签时才加载，避免拖慢 research 页首屏
const SkillManager = defineAsyncComponent(() => import("./skill-manager.vue"));
import UplimitLadder from "./uplimitLadder.vue";
import PromptPlaza from "./promptPlaza.vue";
import PromptQa from "./promptQa.vue";
import SelectStock from "./SelectStock.vue";
import {EventsOff, EventsOn} from "../services/wails-bridge.js";
import {useRoute, useRouter} from 'vue-router'


const route = useRoute()
const router = useRouter()

// 与模板 <n-tab-pane name> 一一对应。任何不在表内的名字都不会写进 nowTab，
// 否则 n-tabs 会因为没有匹配的 pane 而呈现空白（015 批次 F1/F3）。
const RESEARCH_TABS = [
  'AI分析报告', '股票推荐记录', '异动监控', '通达信异动', '涨停梯队', '提示词模板',
  '提示词广场', '问答广场', '形态选股', '指标选股', '定时任务',
  '交易日志', 'MCP服务', '技能管理'
]
const DEFAULT_TAB = 'AI分析报告'
const nowTab = ref(RESEARCH_TABS.includes(route.query.name) ? route.query.name : DEFAULT_TAB)

// App.vue 子菜单用 RouterLink 的 query.name 切 tab。过去只靠 100ms 后的
// changeResearchTab 事件，组件未挂载完就会丢。这里直接以 URL 为准消除竞态（015 F4）。
watch(() => route.query.name, (name) => {
  if (name && RESEARCH_TABS.includes(name)) nowTab.value = name
})

function updateTab(name) {
  // 「每日操作计划」在 Web 分支已拆为独立路由页，兼容仍按旧名发事件的调用方。
  if (name === '每日操作计划') {
    router.push({name: 'dailyOperationPlans'})
    return
  }
  if (!RESEARCH_TABS.includes(name)) return
  nowTab.value = name
}

// Web 模式 EventsOn 返回 cleanup；桌面模式继续依赖 EventsOff，两者并存互不影响。
const offResearchTab = EventsOn("changeResearchTab", (msg) => {
  if (msg && msg.name) updateTab(msg.name)
})

onBeforeUnmount(() => {
  EventsOff("changeResearchTab")
})

onUnmounted(() => {
  if (typeof offResearchTab === 'function') offResearchTab()
})
</script>

<template>
  <n-card>
    <n-tabs class="research-tabs" type="line" animated @update-value="updateTab" :value="nowTab" style="--wails-draggable:no-drag">
      <n-tab-pane name="AI分析报告">
        <ResearchReport/>
      </n-tab-pane>
      <n-tab-pane name="股票推荐记录">
        <AiRecommendStocksList/>
      </n-tab-pane>
      <n-tab-pane name="异动监控">
        <StockChangesMonitor/>
      </n-tab-pane>
      <n-tab-pane name="通达信异动">
        <TdxUnusualStatsPanel/>
      </n-tab-pane>
      <n-tab-pane name="涨停梯队">
        <UplimitLadder/>
      </n-tab-pane>
      <n-tab-pane name="提示词模板">
        <PromptTemplateList/>
      </n-tab-pane>
      <n-tab-pane name="提示词广场">
        <PromptPlaza/>
      </n-tab-pane>
      <n-tab-pane name="问答广场">
        <PromptQa/>
      </n-tab-pane>
      <n-tab-pane name="形态选股">
        <AllStockList/>
      </n-tab-pane>
      <n-tab-pane name="指标选股">
        <SelectStock/>
      </n-tab-pane>
      <n-tab-pane name="定时任务">
        <CronTaskManager />
      </n-tab-pane>
      <n-tab-pane name="交易日志">
        <TradingRecordManager />
      </n-tab-pane>
<!--      <n-tab-pane name="全部股票信息">-->
<!--        <AllStockInfoList/>-->
<!--      </n-tab-pane>-->
      <n-tab-pane name="MCP服务">
        <MCPServiceManager/>
      </n-tab-pane>
      <n-tab-pane name="技能管理">
        <!-- 统一技能入口（011 批次对齐讨论）：模板技能 / 文件系统技能 / 技能广场 三合一，
             与顶栏菜单解耦——顶栏不再有独立「技能」入口 -->
        <SkillManagerPage/>
      </n-tab-pane>
    </n-tabs>
  </n-card>
</template>

<style scoped>
.research-tabs {
  height: 100%;
  min-height: 0;
}
.research-tabs :deep(.n-tabs-pane-wrapper),
.research-tabs :deep(.n-tab-pane) {
  height: 100%;
  min-height: 0;
}
.research-tabs :deep(.n-tab-pane) {
  overflow-x: hidden;
  overflow-y: auto;
}
</style>
