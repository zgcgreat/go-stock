<script setup>
import {onBeforeMount, onBeforeUnmount, onMounted, ref, computed} from 'vue'
import {GetConfig, GetTelegraphList, ReFleshTelegraphList} from "../services/wails-bridge.js";
import {EventsOff, EventsOn} from "../services/wails-bridge.js";
import {format} from 'date-fns';
import {zhCN} from 'date-fns/locale';
import AnalyzeMartket from "./AnalyzeMartket.vue";
import ConceptEventList from "./ConceptEventList.vue";
import RzrqRank from "./RzrqRank.vue";
import NewsList from "./newsList.vue";
import BKFundFlowChart from "./bkFundFlowChart.vue";
import ConceptFundFlowChart from "./conceptFundFlowChart.vue";

const darkTheme = ref(false)
const telegraphList = ref([])
const time = ref(new Date())

const timeText = computed(() => format(time.value, 'yyyy-MM-dd HH:mm:ss EEEE QQQQ', {locale: zhCN}))

const updateTime = () => {
  time.value = new Date()
}

// 041 上游同步：资金流向图折叠状态（localStorage 记忆，默认展开）
const fundFlowVisible = ref(localStorage.getItem('fundFlowChartsVisible') !== '0')
function toggleFundFlow() {
  fundFlowVisible.value = !fundFlowVisible.value
  localStorage.setItem('fundFlowChartsVisible', fundFlowVisible.value ? '1' : '0')
}

let timer = null
// 029：Web 端 EventsOff 是 no-op，保存 EventsOn 的 cleanup 用于真正解绑。
let newsEventCleanup = null

onBeforeMount(() => {
  GetConfig().then(res => {
    darkTheme.value = res.darkTheme
  }).catch(err => {
    console.error('Home GetConfig error:', err)
  })
})

onMounted(() => {
  timer = setInterval(updateTime, 1000)
  GetTelegraphList("财联社电报").then(res => {
    telegraphList.value = res || []
  }).catch(err => {
    console.error('GetTelegraphList error:', err)
  })
  newsEventCleanup = EventsOn("newTelegraph", (data) => {
    if (data != null) {
      for (let i = 0; i < data.length; i++) {
        telegraphList.value.pop()
      }
      telegraphList.value.unshift(...data)
    }
  })
})

onBeforeUnmount(() => {
  if (timer) {
    clearInterval(timer)
  }
  EventsOff("newTelegraph")
  // 029：Web 端 EventsOff 是 no-op，cleanup 才是真正解绑。
  if (typeof newsEventCleanup === 'function') newsEventCleanup()
  newsEventCleanup = null
})

function refreshTelegraph() {
  ReFleshTelegraphList("财联社电报").then(res => {
    telegraphList.value = res || []
  })
}
</script>

<template>
  <n-card size="small" style="--wails-draggable:no-drag">
    <template #header>
      <n-flex align="center" :wrap="false">
        <n-text strong>首页</n-text>
        <n-text depth="3" style="font-size: 12px;">市场总览 · 炒作题材 · 财联社电报</n-text>
        <n-tag :bordered="false" type="info">{{ timeText }}</n-tag>
      </n-flex>
    </template>

    <n-flex vertical :size="12">
      <!-- 大盘分析：全球股指跑马灯 + 市场情绪 + 涨跌停/分时/融资融券走势 -->
      <AnalyzeMartket :dark-theme="darkTheme" :chart-height="280"/>

      <!-- 041 上游同步：板块/概念资金流向图（并排、可折叠、双视图切换） -->
      <div @click="toggleFundFlow"
           style="display:flex;align-items:center;gap:4px;cursor:pointer;user-select:none;--wails-draggable:no-drag">
        <n-text depth="3" style="font-size:12px">{{ fundFlowVisible ? '▾' : '▸' }} 资金流向 · 板块 / 概念 多板块对比</n-text>
      </div>
      <n-flex v-if="fundFlowVisible" :size="12" :wrap="false" style="align-items: stretch;">
        <div style="flex: 1; min-width: 0;">
          <BKFundFlowChart :dark-theme="darkTheme" :chart-height="300" compact/>
        </div>
        <div style="flex: 1; min-width: 0;">
          <ConceptFundFlowChart :dark-theme="darkTheme" :chart-height="300" compact/>
        </div>
      </n-flex>

      <!-- 每日炒作题材 + 融资融券 + 财联社电报 三列等高 -->
      <n-flex :size="12" :wrap="false" style="align-items: stretch;">
        <div class="thin-scroll" style="flex: 1; min-width: 0; max-height: 600px; overflow-y: auto;">
          <ConceptEventList/>
        </div>
        <div class="thin-scroll" style="flex: 1; min-width: 0; max-height: 600px; overflow-y: auto;">
          <NewsList :newsList="telegraphList" :headerTitle="'财联社电报'" @update:message="refreshTelegraph"/>
        </div>
        <div class="thin-scroll" style="flex: 1; min-width: 0; max-height: 600px; overflow-y: auto;">
          <RzrqRank :dark-theme="darkTheme"/>
        </div>
      </n-flex>
    </n-flex>
  </n-card>
</template>

<style scoped>
:deep(.thin-scroll) {
  scrollbar-width: none;
}
:deep(.thin-scroll::-webkit-scrollbar) {
  display: none;
}
</style>
