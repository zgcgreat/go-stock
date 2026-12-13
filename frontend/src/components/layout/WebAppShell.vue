<template>
  <RouterView v-if="isAuthPage" />

  <WebLayout
    v-else
    :active-key="activeKey"
    @update:active-key="emit('update:activeKey', $event)"
  >
    <!-- 快讯轮播条：对齐桌面端顶部消息轮播（enableNews 开启且有数据时显示） -->
    <TelegraphMarquee />

    <n-spin :show="loading">
      <template #description>
        {{ loadingMsg }}
      </template>
      <n-scrollbar class="web-main-scrollbar" :class="{ 'with-telegraph': telegraphVisible }">
        <n-skeleton v-if="loading" height="calc(100dvh - 44px)" />
        <RouterView />
      </n-scrollbar>
    </n-spin>
  </WebLayout>
</template>

<script setup>
import { computed, onMounted, onBeforeUnmount } from 'vue'
import { RouterView, useRoute } from 'vue-router'
import WebLayout from './WebLayout.vue'
import TelegraphMarquee from './TelegraphMarquee.vue'
import { useTelegraph } from '../../composables/useTelegraph'

defineProps({
  activeKey: {
    type: String,
    default: 'stock'
  },
  loading: {
    type: Boolean,
    default: false
  },
  loadingMsg: {
    type: String,
    default: '加载数据中...'
  }
})

const emit = defineEmits(['update:activeKey'])
const route = useRoute()

// Web 模式下登录/注册页面不显示导航。
const isAuthPage = computed(() => route.name === 'login' || route.name === 'register')

// 快讯轮播：页面生命周期内启动 60s 轮询，卸载时停止（useTelegraph 内部幂等）
const { visible: telegraphVisible, start: startTelegraph, stop: stopTelegraph } = useTelegraph()

onMounted(startTelegraph)
onBeforeUnmount(stopTelegraph)
</script>

<style scoped>
/* 注意：n-scrollbar 组件根不继承父组件 scoped 的 data-v 属性（实测元素仅有 class/role/style），
   本 scoped 块中的高度规则从未命中，已移至下方全局 <style> 块。
   044 上游 market-tabs-fill 的 height:100% 填充链要求每一层高度确定，
   scrollbar 高度是链的锚点，必须真实生效。 */
</style>

<style>
/* 全局规则（理由见上）：给主内容 scrollbar 显式视口高度。
   44px 头部 + 34px 快讯轮播条；无轮播条时只扣头部。 */
.web-main-scrollbar.with-telegraph {
  height: calc(100dvh - 78px);
}
.web-main-scrollbar {
  height: calc(100dvh - 44px);
}
@supports not (height: 100dvh) {
  .web-main-scrollbar.with-telegraph {
    height: calc(100vh - 78px);
  }
  .web-main-scrollbar {
    height: calc(100vh - 44px);
  }
}

/* naive-ui 的 .n-scrollbar-content 高度为 auto，height:100% 填充链在此断裂
   （实测 044 后 market-tabs-fill pane 塌缩为 0 的最后一环）。
   固定为容器高度：内容超出时由 .n-scrollbar-container(overflow:scroll) 滚动。 */
.web-main-scrollbar .n-scrollbar-content {
  height: 100%;
}
</style>
