import {createMemoryHistory, createRouter, createWebHashHistory, createWebHistory} from 'vue-router'

// 注意：stock / market / fund / research 四个页面必须静态导入。
// App.vue 的菜单点击通过 EventsEmit(changeTab / changeMarketTab / changeFundTab /
// changeResearchTab) 通知目标页切换内部页签；若这些页面改为异步组件，点击菜单时
// 组件尚未挂载、EventsOn 监听未注册，事件会丢失，表现为“菜单点击无响应”。
// 其余页面没有承接菜单事件，保持按需加载以减小首屏包体。
// 044 运行时修复：合并曾把 import 段替换为半成品懒加载列表，routes 仍引用旧静态
// 标识符 → 首屏 ReferenceError: loginView is not defined。恢复基线完整静态导入。
import stockView from '../components/stock.vue'
import settingsView from '../components/settings.vue'
import aboutView from "../components/about.vue";
import fundView from "../components/fund.vue";
import marketView from "../components/market.vue";
import allContractsView from "../components/AllContracts.vue";
import agentChat from "../components/agent-chat.vue"
import research from "../components/researchIndex.vue";
import cronTaskManager from "../components/cron-task-manager.vue"
import mcpServerManager from "../components/mcp-server-manager.vue"
import klineAnalysis from "../components/kline-analysis.vue"
import userManager from "../components/UserManager.vue"
import loginView from "../components/Login.vue"
import registerView from "../components/Register.vue"
import dailyOperationPlanView from "../components/DailyOperationPlan.vue"
import aiConfigManagerView from "../components/ai-config-manager.vue"
import homeView from "../components/Home.vue"
import skillPlazaView from "../components/skillPlaza.vue"
import futuresPositionView from "../components/FuturesPositionChart.vue"
import knowledgeBaseManager from "../components/knowledge-base-manager.vue"
import userProfileView from "../components/user-profile.vue"
import policyNewsView from "../components/PolicyNewsList.vue"
import lhbHotMoneyView from "../components/LhbHotMoneyDaily.vue"
import hotMoneySeatsView from "../components/HotMoneySeatsPage.vue"
import dailyReviewView from "../components/DailyReview.vue"
import morningStrategyView from "../components/MorningStrategy.vue"
import promptBacktestView from "../components/PromptBacktest.vue"
import recommendBacktestStatsView from "../components/RecommendBacktestStats.vue"
import Auth from '../utils/auth.js'

const routes = [
    { path: '/login', component: loginView, name: 'login', meta: { public: true } },
    { path: '/register', component: registerView, name: 'register', meta: { public: true } },
    { path: '/', component: stockView, name: 'stockRoot'},
    { path: '/stock', component: stockView, name: 'stock'},
    { path: '/home', component: homeView, name: 'home'},
    { path: '/fund', component: fundView, name: 'fund' },
    { path: '/settings', component: settingsView, name: 'settings' },
    { path: '/about', component: aboutView, name: 'about' },
    { path: '/market', component: marketView, name: 'market' },
    { path: '/contracts', component: allContractsView, name: 'contracts' },
    { path: '/agent', component: agentChat, name: 'agent' },
    { path: '/research', component: research, name: 'research' },
    { path: '/cron-tasks', component: cronTaskManager, name: 'cronTasks' },
    { path: '/mcp-servers', component: mcpServerManager, name: 'mcpServers' },
    { path: '/kline-analysis', component: klineAnalysis, name: 'klineAnalysis' },
    { path: '/user-management', component: userManager, name: 'userManagement' },
    { path: '/daily-operation-plans', component: dailyOperationPlanView, name: 'dailyOperationPlans' },
    { path: '/ai-config-manager', component: aiConfigManagerView, name: 'aiConfigManager' },
    { path: '/skills-plaza', component: skillPlazaView, name: 'skillsPlaza' },
    { path: '/futures-position', component: futuresPositionView, name: 'futuresPosition' },
    { path: '/knowledge-base', component: knowledgeBaseManager, name: 'knowledgeBase' },
    { path: '/user-profile', component: userProfileView, name: 'userProfile' },
    { path: '/policy-news', component: policyNewsView, name: 'policyNews' },
    { path: '/lhb-hot-money', component: lhbHotMoneyView, name: 'lhbHotMoney' },
    { path: '/hot-money-seats', component: hotMoneySeatsView, name: 'hotMoneySeats' },
    { path: '/daily-review', component: dailyReviewView, name: 'dailyReview' },
    { path: '/morning-strategy', component: morningStrategyView, name: 'morningStrategy' },
    { path: '/prompt-backtest', component: promptBacktestView, name: 'promptBacktest' },
    { path: '/backtest-stats', component: recommendBacktestStatsView, name: 'backtestStats' },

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
