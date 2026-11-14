<script setup>
import {ref, onBeforeUnmount} from "vue";
import {EventsOn, EventsOff} from "../services/wails-bridge.js";
import {useRoute} from 'vue-router'
import FundFollow from "./FundFollow.vue";
import FundRanking from "./FundRanking.vue";
// 030：Web 端 EventsOff 是 no-op（services/wails-bridge.js），
// 必须保存 EventsOn 返回的 cleanup 才能在卸载时真正移除监听；
// 桌面端 Wails 同样返回 cleanup，与既有 EventsOff 并存（重复解绑幂等）。
const eventCleanups = []
function onEvent(name, callback) {
  const cleanup = EventsOn(name, callback)
  if (typeof cleanup === 'function') eventCleanups.push(cleanup)
}

const nowTab = ref("基金自选")
const route = useRoute()

nowTab.value = route.query.name || '基金自选'

onEvent("changeFundTab", async (msg) => {
  nowTab.value = msg.name
})

onBeforeUnmount(() => {
  EventsOff("changeFundTab")
  eventCleanups.forEach(fn => fn())
  eventCleanups.length = 0
})
</script>

<template>
  <n-card>
    <n-tabs type="line" animated v-model:value="nowTab" style="--wails-draggable:no-drag">
      <n-tab-pane name="基金自选" display-directive="show">
        <FundFollow/>
      </n-tab-pane>
      <n-tab-pane name="基金排行" display-directive="show">
        <FundRanking/>
      </n-tab-pane>
    </n-tabs>
  </n-card>
</template>

<style scoped>
@media (max-width: 768px) {
  :deep(.n-tabs-scroll-padding) {
    display: none !important;
    width: 0 !important;
  }
  :deep(.n-tabs-nav-scroll-wrapper::before),
  :deep(.n-tabs-nav-scroll-wrapper::after) {
    display: none !important;
  }
}
</style>
