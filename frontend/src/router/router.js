import {createRouter, createWebHashHistory} from 'vue-router'
import Auth from '../utils/auth.js'

// 注意：stock / market / fund / research 四个页面必须静态导入。
// App.vue 的菜单点击通过 EventsEmit(changeTab / changeMarketTab / changeFundTab /
// changeResearchTab) 通知目标页切换内部页签；若这些页面改为异步组件，点击菜单时
// 组件尚未挂载、EventsOn 监听未注册，事件会丢失，表现为“菜单点击无响应”。
// 其余页面没有承接菜单事件，保持按需加载以减小首屏包体。
import homeView from "../components/Home.vue";
import stockView from "../components/stock.vue";
import marketView from "../components/market.vue";
import fundView from '../components/fund.vue';
import research from "../components/researchIndex.vue";
import settingsView from "../components/settings.vue";

const aboutView = () => import("../components/about.vue");
const agentChat = () => import("../components/agent-chat.vue");
const cronTaskManager = () => import("../components/cron-task-manager.vue");
const mcpServerManager = () => import("../components/mcp-server-manager.vue");
const klineAnalysis = () => import("../components/kline-analysis.vue");
const allContracts = () => import("../components/AllContracts.vue");
const aiConfigManager = () => import("../components/ai-config-manager.vue");
const userProfile = () => import("../components/user-profile.vue");
const dailyReview = () => import("../components/DailyReview.vue");
const morningStrategy = () => import("../components/MorningStrategy.vue");
const promptBacktest = () => import("../components/PromptBacktest.vue");
const recommendBacktestStats = () => import("../components/RecommendBacktestStats.vue");
const orderFlowDaily = () => import("../components/OrderFlowDailyPanel.vue");
// 046 合并恢复：039 Web 菜单仍引用以下 5 个路由，上游 router.js 未包含，缺失会导致 MATCHER_NOT_FOUND
const dailyOperationPlanView = () => import("../components/DailyOperationPlan.vue");
const knowledgeBaseManager = () => import("../components/knowledge-base-manager.vue");
const backtestStatsView = () => import("../components/RecommendBacktestStats.vue");
const userManager = () => import("../components/UserManager.vue");
const hotMoneySeatsView = () => import("../components/HotMoneySeatsPage.vue");

const routes = [
    { path: '/', redirect: '/home'},
    { path: '/home', component: homeView,name: 'home'},
    { path: '/stock', component: stockView,name: 'stock'},
    { path: '/fund', component: fundView,name: 'fund' },
    { path: '/settings', component: settingsView,name: 'settings' },
    { path: '/about', component: aboutView,name: 'about' },
    { path: '/market', component: marketView,name: 'market' },
    { path: '/agent', component: agentChat,name: 'agent' },
    { path: '/research', component: research,name: 'research' },
    { path: '/cron-tasks', component: cronTaskManager,name: 'cronTasks' },
    { path: '/mcp-servers', component: mcpServerManager,name: 'mcpServers' },
    { path: '/kline-analysis', component: klineAnalysis,name: 'klineAnalysis' },
    { path: '/contracts', component: allContracts,name: 'contracts' },
    { path: '/ai-configs', component: aiConfigManager,name: 'aiConfigs' },
    { path: '/user-profile', component: userProfile,name: 'userProfile' },
    { path: '/daily-review', component: dailyReview,name: 'dailyReview' },
    { path: '/morning-strategy', component: morningStrategy,name: 'morningStrategy' },
    { path: '/prompt-backtest', component: promptBacktest,name: 'promptBacktest' },
    { path: '/recommend-backtest-stats', component: recommendBacktestStats,name: 'recommendBacktestStats' },
    { path: '/orderflow-daily', component: orderFlowDaily,name: 'orderFlowDaily' },
    { path: '/daily-operation-plans', component: dailyOperationPlanView, name: 'dailyOperationPlans' },
    { path: '/knowledge-base', component: knowledgeBaseManager, name: 'knowledgeBase' },
    { path: '/backtest-stats', component: backtestStatsView, name: 'backtestStats' },
    { path: '/user-management', component: userManager, name: 'userManagement' },
    { path: '/hot-money-seats', component: hotMoneySeatsView, name: 'hotMoneySeats' },

]

const router = createRouter({
    //history: createWebHistory(),
    history: createWebHashHistory(),
    routes,
})

/**
 * 检查 JWT token 是否过期
 * @param {string} token
 * @returns {boolean} true=已过期或无法解析, false=未过期
 */
export function isTokenExpired(token) {
    if (!token) return true
    try {
        const parts = token.split('.')
        if (parts.length !== 3) return true
        const payload = JSON.parse(atob(parts[1]))
        if (!payload.exp) return false  // 没有 exp 字段，不判断过期
        // exp 是秒级时间戳，预留 30 秒缓冲
        return payload.exp * 1000 < Date.now() + 30000
    } catch (e) {
        return true  // 解析失败视为过期
    }
}

// 上次远程验证 token 的时间戳，避免每次导航都请求
let lastTokenCheckTime = 0
const TOKEN_CHECK_INTERVAL = 5 * 60 * 1000  // 5 分钟内不重复远程校验

// Web 模式下路由守卫：未登录或 token 过期时跳转 /login
router.beforeEach(async (to, from, next) => {
    // 桌面端 Wails 模式不需要登录检查
    if (window.go && window.go.main && window.go.main.App) {
        next()
        return
    }
    // Web 模式：公开路由直接放行
    if (to.meta?.public) {
        next()
        return
    }
    // Web 模式：根路径 '/' 对应「自选」页（stockView），但 Web 端首页是 /home。
    // 登录成功后 / 刷新根路径时都应落到首页，避免用户一进来看到的是自选列表。
    if (to.path === '/' && !to.query.groupId) {
        next({ name: 'home', replace: true })
        return
    }
    // Web 模式：需要登录的路由
    const token = Auth.getToken()
    if (!token) {
        next({ name: 'login', query: { redirect: to.fullPath } })
        return
    }

    // JWT 本地过期检查（快速，无需网络请求）
    if (isTokenExpired(token)) {
        Auth.clearToken()
        window.dispatchEvent(new Event('user-info-updated'))
        next({ name: 'login', query: { redirect: to.fullPath } })
        return
    }

    // token 未过期：首次进入或距离上次校验超过 5 分钟时，远程验证一次
    const userInfo = Auth.getUserInfo()
    const needRemoteCheck = !userInfo || (Date.now() - lastTokenCheckTime > TOKEN_CHECK_INTERVAL)
    if (needRemoteCheck) {
        try {
            const res = await fetch('/api/v1/user/profile', {
                headers: { Authorization: `Bearer ${token}` }
            })
            if (res.ok) {
                const data = await res.json()
                if (data.data) {
                    Auth.setUserInfo(data.data)
                }
                lastTokenCheckTime = Date.now()
                next()
            } else {
                // token 无效（被撤销等），清除并跳转登录
                Auth.clearToken()
                window.dispatchEvent(new Event('user-info-updated'))
                next({ name: 'login', query: { redirect: to.fullPath } })
            }
        } catch (e) {
            // 网络错误时放行（不因网络问题阻止页面访问）
            next()
        }
    } else {
        next()
    }
})

export default router
