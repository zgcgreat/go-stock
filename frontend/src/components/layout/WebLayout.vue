<template>
  <div class="web-layout">
    <!-- 顶部导航栏：只有一级Tab -->
    <header class="web-header">
      <div class="header-inner">
        <!-- 主 Tab 导航 -->
        <n-tabs
          :value="activeMainTab"
          type="line"
          size="small"
          animated
          class="main-tabs"
          @update:value="handleMainTabChange"
        >
          <n-tab v-for="tab in visibleMainTabs" :key="tab.key" :name="tab.key">
            <n-icon :size="16" style="margin-right: 4px; vertical-align: middle;">
              <component :is="tab.icon" />
            </n-icon>
            <span style="vertical-align: middle;">{{ tab.label }}</span>
          </n-tab>
        </n-tabs>

        <!-- 窄屏（移动端/窄桌面）：更多菜单按钮 -->
        <n-button
          v-if="showOverflowBtn && overflowTabs.length > 0"
          quaternary
          size="small"
          @click="showMoreDrawer = true"
          class="more-btn"
        >
          <template #icon>
            <n-icon><MenuOutline /></n-icon>
          </template>
        </n-button>

        <!-- 用户信息 + 退出登录 -->
        <div class="user-area" v-if="isWebMode">
          <n-dropdown :options="userMenuOptions" @select="handleUserMenuSelect">
            <n-button quaternary size="small" class="user-btn">
              <template #icon>
                <n-icon><PersonCircleOutline /></n-icon>
              </template>
              <span class="user-name">{{ displayName }}</span>
            </n-button>
          </n-dropdown>
        </div>
      </div>
    </header>

    <!-- 内容区域：各页面自带内部Tab切换 -->
    <main class="web-content">
      <slot />
    </main>

    <!-- 溢出功能菜单 Drawer（移动端/窄桌面） -->
    <n-drawer v-model:show="showMoreDrawer" :width="260" placement="right" v-if="showOverflowBtn">
      <n-drawer-content title="更多功能" closable>
        <n-menu
          :value="activeKey"
          :options="overflowMenuOptions"
          @update:value="handleOverflowSelect"
        />
      </n-drawer-content>
    </n-drawer>

    <!-- 004 批4：后台买卖点信号监控面板（右侧 edge-trigger 入口 + 常驻抽屉）。
         挂载约束：全应用只准挂这一处——引擎（kline/signalMonitor.ts）state 是模块级单例，
         多处挂载会串 UI 状态；面板自带入口与抽屉，无需路由/菜单项。 -->
    <SignalMonitorPanel />
  </div>
</template>

<script setup>
import { ref, computed, watch, onMounted, onBeforeUnmount } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { h } from 'vue'
import { NIcon } from 'naive-ui'
import {
  StarOutline,
  NewspaperOutline,
  StatsChartOutline,
  SparklesOutline,
  FlaskOutline,
  SettingsOutline,
  MenuOutline,
  PeopleOutline,
  LogOutOutline,
  PersonCircleOutline,
  CalendarOutline,
  HomeOutline,
  LibraryOutline,
  PersonOutline,
  DocumentTextOutline,
  TrendingUpOutline,
  RibbonOutline,
  BookOutline,
  SunnyOutline,
  TimerOutline,
  AnalyticsOutline,
  GlobeOutline,
  InformationCircleOutline,
} from '@vicons/ionicons5'
import { Robot } from '@vicons/fa'
import { useResponsive } from '../../composables/useResponsive'
import { useIsWebMode } from '../../composables/useResponsive'
import Auth from '../../utils/auth'
import { isTokenExpired } from '../../router/router.js'
import apiService from '../../services/api.js'
import { GetConfig } from '../../services/wails-bridge.js'
import { useMessage, useDialog } from 'naive-ui'
import SignalMonitorPanel from '../SignalMonitorPanel.vue'

const props = defineProps({
  activeKey: {
    type: String,
    default: ''
  }
})

const emit = defineEmits(['update:activeKey'])

const router = useRouter()
const route = useRoute()
const { isMobile } = useResponsive()
const { isWebMode } = useIsWebMode()
const message = useMessage()
const dialog = useDialog()
const showMoreDrawer = ref(false)

// 退出登录
function handleLogout() {
  dialog.warning({
    title: '退出登录',
    content: '确定要退出登录吗？',
    positiveText: '确定退出',
    negativeText: '取消',
    onPositiveClick: () => {
      Auth.clearToken()
      window.dispatchEvent(new Event('user-info-updated'))
      message.success('已退出登录')
      router.push({ name: 'login' })
    }
  })
}

// 用户信息
const userInfo = computed(() => Auth.getUserInfo())
const displayName = computed(() => userInfo.value?.username || '用户')

// 响应式用户角色：登录后 setUserInfo 触发更新
const userRole = ref('')
const isAdmin = computed(() => {
  const role = userRole.value
  return role === 'admin' || role === 'super_admin'
})

// 初始化 + 监听 localStorage 变化（跨 Tab / 登录后刷新）
function refreshUserRole() {
  const userInfo = Auth.getUserInfo()
  userRole.value = userInfo?.role || ''
}

// 如果 localStorage 没有 user_info 但有 token，主动获取用户信息
async function ensureUserInfo() {
  if (Auth.getUserInfo()) {
    refreshUserRole()
    return
  }
  if (!Auth.getToken()) return
  try {
    const res = await apiService.client.get('/user/profile')
    const user = res.data || {}
    Auth.setUserInfo({
      userId: user.id,
      username: user.username,
      role: user.role,
      vipLevel: user.vipLevel,
      vipStartAt: user.vipStartAt,
      vipEndAt: user.vipEndAt,
    })
    refreshUserRole()
  } catch (e) {
    console.warn('[WebLayout] 获取用户信息失败:', e)
  }
}
ensureUserInfo()

// AI/基金菜单可见性控制（与桌面端 enableAgent/enableFund 配置一致）
const enableAgent = ref(false) // 默认隐藏，与后端默认值一致，配置加载后按实际值控制
const enableFund = ref(true)   // 默认显示，与后端默认值一致，配置加载后按实际值控制
const enableContracts = ref(true) // 合约行情页显隐（设置页 enableContracts，默认开启）

function loadMenuVisibility() {
  // 未登录/令牌失效时跳过，避免启动阶段向受保护接口发请求产生 401 刷屏
  const token = Auth.getToken()
  if (!token || isTokenExpired(token)) return
  GetConfig().then(config => {
    if (config && typeof config.enableAgent === 'boolean') {
      enableAgent.value = config.enableAgent
    }
    if (config && typeof config.enableFund === 'boolean') {
      enableFund.value = config.enableFund
    }
    if (config && typeof config.enableContracts === 'boolean') {
      enableContracts.value = config.enableContracts
    }
  }).catch(() => {})
}
loadMenuVisibility()

// 监听 storage 事件（其他 Tab 登录/退出时触发）
onMounted(() => {
  window.addEventListener('storage', refreshUserRole)
  // 窄桌面溢出检测（窗口宽度变化时重算）
  updateNarrowDesktop()
  window.addEventListener('resize', updateNarrowDesktop)
  // 自定义事件：同 Tab 内 Login.vue 登录成功后触发；登出时 loadMenuVisibility 因无 token 自动跳过
  window.addEventListener('user-info-updated', () => {
    refreshUserRole()
    loadMenuVisibility()
  })
})

onBeforeUnmount(() => {
  window.removeEventListener('resize', updateNarrowDesktop)
})

// 监听设置变更事件（settings.vue 保存后触发），实时更新菜单可见性
onMounted(() => {
  window.addEventListener('web-event-updateSettings', (e) => {
    const config = e.detail
    if (config && typeof config.enableAgent === 'boolean') {
      enableAgent.value = config.enableAgent
    }
    if (config && typeof config.enableFund === 'boolean') {
      enableFund.value = config.enableFund
    }
    if (config && typeof config.enableContracts === 'boolean') {
      enableContracts.value = config.enableContracts
    }
  })
})

// 主Tab定义：只负责一级页面切换，子页面内部自己管Tab
const mainTabs = [
  { key: 'home', label: '首页', icon: HomeOutline, route: { name: 'home' } },
  { key: 'stock', label: '自选', icon: StarOutline, route: { name: 'stock' } },
  { key: 'market', label: '行情', icon: NewspaperOutline, route: { name: 'market' } },
  { key: 'klineAnalysis', label: 'K线', icon: StatsChartOutline, route: { name: 'klineAnalysis' } },
  { key: 'contracts', label: '合约', icon: GlobeOutline, route: { name: 'contracts' }, contractsOnly: true },
  { key: 'dailyOperationPlans', label: '计划', icon: CalendarOutline, route: { name: 'dailyOperationPlans' } },
  { key: 'fund', label: '基金', icon: SparklesOutline, route: { name: 'fund' }, fundOnly: true },
  { key: 'agent', label: 'AI', icon: Robot, route: { name: 'agent' }, agentOnly: true },
  { key: 'research', label: '研究', icon: FlaskOutline, route: { name: 'research' } },
  { key: 'knowledgeBase', label: '知识库', icon: LibraryOutline, route: { name: 'knowledgeBase' } },
  { key: 'userProfile', label: '画像', icon: PersonOutline, route: { name: 'userProfile' } },
  { key: 'policyNews', label: '政策', icon: DocumentTextOutline, route: { name: 'policyNews' } },
  { key: 'lhbHotMoney', label: '龙虎', icon: TrendingUpOutline, route: { name: 'lhbHotMoney' } },
  { key: 'hotMoneySeats', label: '游资', icon: RibbonOutline, route: { name: 'hotMoneySeats' }, adminOnly: true },
  { key: 'dailyReview', label: '复盘', icon: BookOutline, route: { name: 'dailyReview' } },
  { key: 'morningStrategy', label: '晨报', icon: SunnyOutline, route: { name: 'morningStrategy' } },
  { key: 'promptBacktest', label: '回测', icon: TimerOutline, route: { name: 'promptBacktest' } },
  { key: 'backtestStats', label: '回测统计', icon: AnalyticsOutline, route: { name: 'backtestStats' } },
  { key: 'settings', label: '设置', icon: SettingsOutline, route: { name: 'settings' } },
  { key: 'about', label: '关于', icon: InformationCircleOutline, route: { name: 'about' } },
  { key: 'admin', label: '用户管理', icon: PeopleOutline, route: { name: 'userManagement' }, adminOnly: true },
]

// 移动端只显示4个核心Tab
const mobileVisibleCount = 4
// 窄桌面（Tab 栏放不下全部一级 Tab）保留前 N 个核心 Tab，其余收进"更多"抽屉
const desktopNarrowCount = 10
const narrowDesktop = ref(false)

function updateNarrowDesktop() {
  narrowDesktop.value = !isMobile.value && window.innerWidth < 1250
}

const showOverflowBtn = computed(() => isMobile.value || narrowDesktop.value)

const visibleMainTabs = computed(() => {
  const tabs = mainTabs.filter(tab => {
    if (tab.adminOnly && !isAdmin.value) return false
    if (tab.agentOnly && !enableAgent.value) return false
    if (tab.fundOnly && !enableFund.value) return false
    if (tab.contractsOnly && !enableContracts.value) return false
    return true
  })
  if (isMobile.value) {
    return tabs.slice(0, mobileVisibleCount)
  }
  if (narrowDesktop.value) {
    return tabs.slice(0, desktopNarrowCount)
  }
  return tabs
})

const overflowTabs = computed(() => {
  const tabs = mainTabs.filter(tab => {
    if (tab.adminOnly && !isAdmin.value) return false
    if (tab.agentOnly && !enableAgent.value) return false
    if (tab.fundOnly && !enableFund.value) return false
    if (tab.contractsOnly && !enableContracts.value) return false
    return true
  })
  if (isMobile.value) {
    return tabs.slice(mobileVisibleCount)
  }
  if (narrowDesktop.value) {
    return tabs.slice(desktopNarrowCount)
  }
  return []
})

// overflow 菜单选项（给移动端 Drawer 用）
const overflowMenuOptions = computed(() => {
  return overflowTabs.value.map(tab => ({
    label: tab.label,
    key: tab.key,
    icon: () => h(NIcon, null, { default: () => h(tab.icon) }),
  }))
})

// 路由 name → 一级 Tab key 映射。
// Web 端菜单高亮必须以「当前路由」为准：父组件的 activeKey 只在点击菜单时才会被 emit 更新，
// 刷新页面时它会重置为默认值('stock')，而页面内容由 URL hash 恢复 —— 二者不同步，
// 就会出现「菜单选中自选、下面却是行情页」的错位。
const ROUTE_TAB_MAP = {
  home: 'home',
  stock: 'stock',
  stockRoot: 'stock',
  market: 'market',
  klineAnalysis: 'klineAnalysis',
  contracts: 'contracts',
  dailyOperationPlans: 'dailyOperationPlans',
  fund: 'fund',
  agent: 'agent',
  research: 'research',
  knowledgeBase: 'knowledgeBase',
  userProfile: 'userProfile',
  policyNews: 'policyNews',
  lhbHotMoney: 'lhbHotMoney',
  hotMoneySeats: 'hotMoneySeats',
  dailyReview: 'dailyReview',
  morningStrategy: 'morningStrategy',
  promptBacktest: 'promptBacktest',
  backtestStats: 'backtestStats',
  settings: 'settings',
  about: 'about',
  userManagement: 'admin',
  // 子路由：归属到其宿主一级 Tab
  cronTasks: 'research',
  mcpServers: 'research',
  skillsPlaza: 'research',
  futuresPosition: 'market',
  aiConfigManager: 'settings',
}

// 点击菜单瞬间的乐观高亮：router.push 是异步的（守卫里有 await），
// 真实路由切换完成前先用它做即时反馈，路由到位后由 watch 校正为路由值。
const pendingTabKey = ref('')

// 路由变化 → 同步父组件 activeKey，并清除乐观高亮。
// 监听 name+fullPath 组合：
//   - name 变化覆盖「首次解析完成」（守卫有 await，初始 route.name 为空）
//   - fullPath 变化覆盖「同路由内 query 变化」（子页签切换）
watch(() => `${route.name}|${route.fullPath}`, () => {
  pendingTabKey.value = ''
  const key = ROUTE_TAB_MAP[route.name]
  if (key) emit('update:activeKey', key)
}, { immediate: true })

// 确定当前激活的主Tab
const activeMainTab = computed(() => {
  // 1) 点击瞬间的乐观高亮
  if (pendingTabKey.value) return pendingTabKey.value
  // 2) 以当前路由为准（刷新 / 直接访问 URL / 浏览器前进后退都保持一致）
  //    路由尚未解析完成时（name 为空）返回空串，避免刷新瞬间误高亮「自选」
  if (!route.name) return ''
  const byRoute = ROUTE_TAB_MAP[route.name]
  if (byRoute) return byRoute
  // 3) 回退：父组件 activeKey 的历史映射逻辑
  const key = props.activeKey
  if (mainTabs.find(t => t.key === key)) return key
  if (!isNaN(key) && key !== '') return 'stock'
  if (key === 'home') return 'home'
  if (key.startsWith('market')) return 'market'
  if (key.startsWith('research') || ['uplimitLadder', 'promptPlaza', 'promptQa',
      'stockChanges', 'mcpServers', 'skills'].includes(key)) return 'research'
  if (['fundFollow', 'fundRanking'].includes(key)) return 'fund'
  if (key === 'dailyOperationPlans' || key.startsWith('dailyOperationPlan')) return 'dailyOperationPlans'
  if (key === 'admin' || key === 'userManagement') return 'admin'
  return 'stock'
})

// 主Tab切换
const handleMainTabChange = (key) => {
  const tab = mainTabs.find(t => t.key === key)
  if (tab) {
    pendingTabKey.value = key
    emit('update:activeKey', key)
    router.push(tab.route).catch(() => {
      // 导航被守卫拦截/重定向时，回退到路由真实值
      pendingTabKey.value = ''
    })
  }
}

// 移动端 overflow 菜单选中
const handleOverflowSelect = (key) => {
  showMoreDrawer.value = false
  const tab = mainTabs.find(t => t.key === key)
  if (tab) {
    pendingTabKey.value = key
    emit('update:activeKey', key)
    router.push(tab.route).catch(() => {
      pendingTabKey.value = ''
    })
  }
}

watch([isMobile, narrowDesktop], () => {
  showMoreDrawer.value = false
})

// 用户下拉菜单
const userMenuOptions = computed(() => {
  const options = [
    { label: displayName.value, key: 'info', disabled: true },
    { type: 'divider', key: 'd1' },
    { label: '退出登录', key: 'logout', icon: () => h(NIcon, null, { default: () => h(LogOutOutline) }) },
  ]
  return options
})

function handleUserMenuSelect(key) {
  if (key === 'logout') {
    handleLogout()
  }
}
</script>

<style scoped>
/* 中窄视口：压缩一级 Tab（隐藏图标），避免 Tab 栏横向溢出导致右侧入口不可达 */
@media (max-width: 1560px) {
  .main-tabs :deep(.n-tabs-tab .n-icon) {
    display: none;
  }
}

.web-layout {
  width: 100%;
  height: 100dvh;
  min-height: 100dvh;
  display: flex;
  flex-direction: column;
  overflow: hidden;
}

@supports not (height: 100dvh) {
  .web-layout {
    height: 100vh;
    min-height: 100vh;
  }
}

.web-header {
  position: sticky;
  top: 0;
  z-index: 100;
  background: var(--n-color, #fff);
  border-bottom: 1px solid var(--n-border-color, #e0e0e6);
  flex-shrink: 0;
}

.header-inner {
  display: flex;
  align-items: center;
  padding: 0 12px;
  height: 44px;
  gap: 8px;
  max-width: 100%;
  box-sizing: border-box;
}

.main-tabs {
  flex: 1;
  min-width: 0;
}

/* 移动端 Tab 支持左右滑动 */
@media (max-width: 768px) {
  .main-tabs :deep(.n-tabs-nav-scroll-wrapper) {
    overflow-x: auto;
    -webkit-overflow-scrolling: touch;
    scrollbar-width: none;
  }
  
  .main-tabs :deep(.n-tabs-nav-scroll-wrapper::-webkit-scrollbar) {
    display: none;
  }
}

.main-tabs :deep(.n-tabs-nav) {
  justify-content: flex-start;
}

.main-tabs :deep(.n-tab) {
  padding: 6px 10px;
  font-size: 14px;
}

.more-btn {
  flex-shrink: 0;
}

.web-content {
  flex: 1;
  overflow: auto;
  min-height: 0;
}

.user-area {
  flex-shrink: 0;
  margin-left: 8px;
}

.user-btn {
  display: flex;
  align-items: center;
  gap: 4px;
}

.user-name {
  font-size: 13px;
  max-width: 80px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
</style>