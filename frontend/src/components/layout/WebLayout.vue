<template>
  <div class="web-layout">
    <!-- 顶部栏：logo + 移动端菜单按钮 + 用户信息 -->
    <header class="web-header">
      <div class="header-inner">
        <n-button
          v-if="isMobile"
          quaternary
          size="small"
          class="menu-toggle"
          @click="toggleSidebar"
        >
          <template #icon>
            <n-icon><MenuOutline /></n-icon>
          </template>
        </n-button>
        <n-button
          v-if="!isMobile"
          quaternary
          size="small"
          class="sidebar-toggle"
          @click="toggleSidebarCollapse"
          :title="sidebarCollapsed ? '展开菜单' : '收起菜单'"
        >
          <template #icon>
            <n-icon>
              <MenuUnfoldOutlined v-if="sidebarCollapsed" />
              <MenuFoldOutlined v-else />
            </n-icon>
          </template>
        </n-button>
        <span class="logo">go-stock</span>
        <div class="header-spacer"></div>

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

    <!-- 主体：左侧分组导航 + 右侧内容（所有一级功能常驻可见，便于查找） -->
    <div class="web-body">
      <aside class="web-sidebar" :class="{ collapsed: sidebarCollapsed }" v-if="!isMobile">
        <n-menu
          :value="activeMainTab"
          :options="sidebarMenuOptions"
          :indent="18"
          :collapsed="sidebarCollapsed"
          :collapsed-width="64"
          class="sidebar-menu"
          @update:value="handleMainTabChange"
        />
      </aside>

      <main class="web-content">
        <slot />
      </main>
    </div>

    <!-- 移动端：左侧抽屉导航 -->
    <n-drawer v-model:show="showMobileDrawer" :width="240" placement="left" v-if="isMobile">
      <n-drawer-content title="go-stock" closable>
        <n-menu
          :value="activeMainTab"
          :options="sidebarMenuOptions"
          :indent="18"
          @update:value="handleMobileSelect"
        />
      </n-drawer-content>
    </n-drawer>

    <!-- 浮标（AI 助手 / 信号监控）统一挂在 App.vue 顶层：桌面/Web 两端共用唯一挂载点，
         引擎为模块级单例，此处不得二次挂载。 -->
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
  RibbonOutline,
  BookOutline,
  SunnyOutline,
  TimerOutline,
  AnalyticsOutline,
  GlobeOutline,
  InformationCircleOutline,
  PulseOutline,
} from '@vicons/ionicons5'
import { MenuFoldOutlined, MenuUnfoldOutlined } from '@vicons/antd'
import { useResponsive } from '../../composables/useResponsive'
import { useIsWebMode } from '../../composables/useResponsive'
import Auth from '../../utils/auth'
import { isTokenExpired } from '../../router/router.js'
import apiService from '../../services/api.js'
import { GetConfig } from '../../services/wails-bridge.js'
import { useMessage, useDialog } from 'naive-ui'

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
const showMobileDrawer = ref(false)
const sidebarCollapsed = ref(false)

// 退出登录
//
// 014 批次 T15（AC-19）：必须先调服务端 POST /auth/logout 吊销 token，
// 否则旧 token 在 24h 有效期内仍可用（前端清 localStorage 只是"表面登出"）。
// 服务端不可达时也要清理本地状态，但要在提示里说明 token 未被吊销。
function handleLogout() {
  dialog.warning({
    title: '退出登录',
    content: '确定要退出登录吗？',
    positiveText: '确定退出',
    negativeText: '取消',
    onPositiveClick: async () => {
      // 先记住用户 ID：apiService.logout() 会清掉 user_info，
      // 之后再取就拿不到命名空间前缀了。
      const uid = Auth.currentUserId()
      let revoked = true
      try {
        await apiService.logout()
      } catch (e) {
        revoked = false
        console.warn('[WebLayout] 服务端登出失败:', e)
      }
      // 清理该用户的业务缓存命名空间，避免下一个登录者读到上一个人的配置
      try {
        Auth.clearUserNamespace(uid)
      } catch (e) {
        console.warn('[WebLayout] 清理用户缓存失败:', e)
      }
      Auth.clearToken()
      window.dispatchEvent(new Event('user-info-updated'))
      if (revoked) {
        message.success('已退出登录')
      } else {
        message.warning('已退出登录，但服务端吊销失败，请稍后重新登录以确保账号安全')
      }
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
  // 自定义事件：同 Tab 内 Login.vue 登录成功后触发；登出时 loadMenuVisibility 因无 token 自动跳过
  window.addEventListener('user-info-updated', () => {
    refreshUserRole()
    loadMenuVisibility()
  })
})

onBeforeUnmount(() => {
  window.removeEventListener('storage', refreshUserRole)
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

// 主Tab定义：只负责一级页面切换，子页面内部自己管Tab。
// group 字段用于左侧分组导航。
const mainTabs = [
  { key: 'home', label: '首页', icon: HomeOutline, route: { name: 'home' }, group: null },
  { key: 'stock', label: '自选', icon: StarOutline, route: { name: 'stock' }, group: '行情交易' },
  { key: 'market', label: '行情', icon: NewspaperOutline, route: { name: 'market' }, group: '行情交易' },
  { key: 'klineAnalysis', label: 'K线', icon: StatsChartOutline, route: { name: 'klineAnalysis' }, group: '行情交易' },
  { key: 'contracts', label: '合约', icon: GlobeOutline, route: { name: 'contracts' }, contractsOnly: true, group: '行情交易' },
  { key: 'dailyOperationPlans', label: '计划', icon: CalendarOutline, route: { name: 'dailyOperationPlans' }, group: '复盘策略' }, // [039b] 「计划复盘」按用户口径更名「复盘策略」
  { key: 'fund', label: '基金', icon: SparklesOutline, route: { name: 'fund' }, fundOnly: true, group: '行情交易' }, // [039] 对齐桌面端顶级「基金自选」语义
  // [038] AI 菜单项已下线（用户决策 2026-11-22）：右侧 AI agent 助手抽屉与浮标保留，#/agent 全页仍可 URL 直达。
  // [035] 信号监控是顶层常驻抽屉而非路由页：点击派发全局事件打开，避免浮标被拖走后功能「找不到」
  { key: 'signalMonitor', label: '信号监控', icon: PulseOutline, action: 'openSignalMonitor', group: '智能工具' },
  { key: 'research', label: '研究', icon: FlaskOutline, route: { name: 'research' }, group: '研究分析' },
  { key: 'knowledgeBase', label: '知识库', icon: LibraryOutline, route: { name: 'knowledgeBase' }, group: '研究分析' },
  { key: 'userProfile', label: '画像', icon: PersonOutline, route: { name: 'userProfile' }, group: '智能工具' }, // [039b] 实为 AI 偏好学习注入 Agent，属智能工具非研究分析
  // [039d] 「政策」「龙虎」两个一级菜单项已下线：二者与「行情」页内 tab 完全重复
  //   （market.vue 内「政策新闻」tab = <PolicyNewsList/>，与菜单 /policy-news 同一组件；
  //     「游资动向」tab = <LhbHotMoneyDaily/>，与菜单 /lhb-hot-money 同一组件），
  //   桌面端一级菜单也只有「市场行情」一项 → 对齐桌面端消除双入口，内容保留在行情页内 tab。
  { key: 'dailyReview', label: '复盘', icon: BookOutline, route: { name: 'dailyReview' }, group: '复盘策略' },
  { key: 'morningStrategy', label: '晨报', icon: SunnyOutline, route: { name: 'morningStrategy' }, group: '复盘策略' },
  { key: 'promptBacktest', label: '回测', icon: TimerOutline, route: { name: 'promptBacktest' }, group: '复盘策略' }, // [039b] 提示词回测=策略验证，用户明确归复盘策略
  { key: 'backtestStats', label: '回测统计', icon: AnalyticsOutline, route: { name: 'backtestStats' }, group: '复盘策略' }, // [039b] AI 推荐回测统计，与回测同族
  { key: 'settings', label: '设置', icon: SettingsOutline, route: { name: 'settings' }, group: '系统' },
  { key: 'about', label: '关于', icon: InformationCircleOutline, route: { name: 'about' }, group: '系统' },
  { key: 'admin', label: '用户管理', icon: PeopleOutline, route: { name: 'userManagement' }, adminOnly: true, group: '系统' },
  { key: 'hotMoneySeats', label: '游资', icon: RibbonOutline, route: { name: 'hotMoneySeats' }, adminOnly: true, group: '系统' }, // [039c] 实为游资席位「名录维护」配置页(上游为设置页抽屉)，非行情 → 与用户管理同归系统
]

// 分组顺序
const GROUP_ORDER = ['行情交易', '复盘策略', '研究分析', '智能工具', '系统'] // [039b] 「计划复盘」更名「复盘策略」

// 可见性过滤（与桌面端一致）
function isTabVisible(tab) {
  if (tab.adminOnly && !isAdmin.value) return false
  if (tab.agentOnly && !enableAgent.value) return false
  if (tab.fundOnly && !enableFund.value) return false
  if (tab.contractsOnly && !enableContracts.value) return false
  return true
}

// 单条菜单项 → n-menu option
function toMenuOption(tab) {
  return {
    label: tab.label,
    key: tab.key,
    icon: () => h(NIcon, null, { default: () => h(tab.icon) }),
  }
}

// 左侧分组导航的 n-menu options：首页独立项 + 5 个分组（全部常驻展开，便于查找）
const sidebarMenuOptions = computed(() => {
  const visible = mainTabs.filter(isTabVisible)
  const home = visible.find(t => t.key === 'home')
  const groups = {}
  for (const t of visible) {
    if (t.key === 'home') continue
    if (!groups[t.group]) groups[t.group] = []
    groups[t.group].push(toMenuOption(t))
  }
  const opts = []
  if (home) opts.push(toMenuOption(home))
  for (const g of GROUP_ORDER) {
    if (groups[g] && groups[g].length) {
      opts.push({ type: 'group', label: g, key: 'grp-' + g, children: groups[g] })
    }
  }
  return opts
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

// 主Tab切换（n-menu / 抽屉共用）
const handleMainTabChange = (key) => {
  const tab = mainTabs.find(t => t.key === key)
  if (!tab) return
  // [035] 信号监控不对应路由：只打开顶层抽屉，不切路由、不改 activeKey，避免菜单高亮错位
  if (tab.action === 'openSignalMonitor') {
    window.dispatchEvent(new CustomEvent('go-stock:open-signal-monitor'))
    return
  }
  pendingTabKey.value = key
  emit('update:activeKey', key)
  router.push(tab.route).catch(() => {
    // 导航被守卫拦截/重定向时，回退到路由真实值
    pendingTabKey.value = ''
  })
}

// 移动端抽屉选中
function handleMobileSelect(key) {
  showMobileDrawer.value = false
  handleMainTabChange(key)
}

// 头部菜单按钮：移动端打开抽屉（桌面端侧栏常驻，无需按钮）
function toggleSidebar() {
  if (isMobile.value) {
    showMobileDrawer.value = true
  }
}

// 桌面端侧栏折叠/展开（收成图标栏，宽度随 transition 过渡）
function toggleSidebarCollapse() {
  sidebarCollapsed.value = !sidebarCollapsed.value
}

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

.logo {
  font-size: 15px;
  font-weight: 500;
  color: #0c447c;
  white-space: nowrap;
}

.header-spacer {
  flex: 1;
}

.menu-toggle {
  flex-shrink: 0;
}

.sidebar-toggle {
  flex-shrink: 0;
}

.web-body {
  flex: 1;
  display: flex;
  min-height: 0;
}

.web-sidebar {
  width: 220px;
  flex-shrink: 0;
  background: #f7f8fa;
  border-right: 1px solid var(--n-border-color, #e0e0e6);
  overflow-y: auto;
  overflow-x: hidden;
  padding: 8px 0;
  box-sizing: border-box;
  transition: width 0.2s ease;
  /* Firefox 细滚动条 */
  scrollbar-width: thin;
  scrollbar-color: rgba(0, 0, 0, 0.18) transparent;
}

/* WebKit（Chrome/Edge/Safari）细滚动条：默认细且半透明，hover 才加深 */
.web-sidebar::-webkit-scrollbar {
  width: 6px;
}
.web-sidebar::-webkit-scrollbar-track {
  background: transparent;
}
.web-sidebar::-webkit-scrollbar-thumb {
  background: rgba(0, 0, 0, 0.18);
  border-radius: 3px;
}
.web-sidebar::-webkit-scrollbar-thumb:hover {
  background: rgba(0, 0, 0, 0.32);
}

.web-sidebar.collapsed {
  width: 64px;
}

.sidebar-menu {
  /* 不锁死高度，纵向滚动交由父容器 .web-sidebar 负责 */
}

.web-content {
  flex: 1;
  overflow: auto;
  min-height: 0;
  /* 列方向 flex：路由页根卡片（如 market.vue .market-page-card）以 flex:1 占满剩余高度，
     使 044 上游的 market-tabs-fill height:100% 填充链能解析（否则 pane 高度塌缩为 0，
     行情页快讯/政策新闻整屏空白）。对非 flex 感知的块级子页无行为差异。 */
  display: flex;
  flex-direction: column;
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

/* 移动端抽屉内菜单上间距 */
.web-sidebar :deep(.n-menu-item-group-title) {
  padding-left: 18px;
}
</style>

<!-- 非 scoped：覆盖全局 style.css 的 text-align:center 继承，让菜单图标与文字左对齐成组。
     全局 html/#app 的居中会让 n-menu 标签在格子内居中、与图标脱节（桌面端菜单同款 bug）。
     此处仅作用于 Web 端菜单（侧栏 + 抽屉），不动全局样式，避免其它页面回归。 -->
<style>
.n-menu-item-content-header,
.n-menu-item-group-title {
  text-align: left !important;
}

/* .web-content 改为列方向 flex 后，路由页根元素成为 flex item：
   默认 flex-shrink:1 会把长页面压缩到容器高度（内容被裁剪、无法滚动）。
   一律禁止收缩，保持「内容自然高度 + .web-content 滚动」的原行为；
   market.vue 的 .market-page-card 用自身更高优先级的 flex:1 1 0 占满剩余高度。 */
.web-content > * {
  flex-shrink: 0;
}
</style>

