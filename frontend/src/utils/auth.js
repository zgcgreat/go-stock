// utils/auth.js - 认证工具类
//
// 014 批次 T15（AC-19 / AC-20）：登出必须吊销服务端 token；
// 业务偏好类缓存按用户命名空间隔离，避免同一浏览器切换账号后读到上一个人的配置。
//
// 命名空间规则：
//   - token / user_info 保持**全局键**（多标签页共享同一会话，不做命名空间化）；
//   - 业务缓存键统一加前缀 `u:<userId>:`，由 forUser(key) 生成；
//   - 桌面端（Wails）没有 user_info，currentUserId() 返回空串，
//     forUser(key) 原样返回 key —— 桌面端行为零变化。

const TOKEN_KEY = 'token';
const USER_KEY = 'user_info';
const LOGOUT_EVENT_KEY = '__auth_logout_ts__';

// 用户命名空间前缀
const USER_NS_PREFIX = 'u:';

const Auth = {
  getToken() {
    return localStorage.getItem(TOKEN_KEY);
  },

  setToken(token) {
    if (token) {
      localStorage.setItem(TOKEN_KEY, token);
    }
  },

  getAuthHeaders() {
    const token = this.getToken();
    return token ? { Authorization: `Bearer ${token}` } : {};
  },

  clearToken() {
    localStorage.removeItem(TOKEN_KEY);
    localStorage.removeItem(USER_KEY);
    // 广播退出事件到同源其他标签页
    localStorage.setItem(LOGOUT_EVENT_KEY, String(Date.now()));
    localStorage.removeItem(LOGOUT_EVENT_KEY);
  },

  isLoggedIn() {
    return !!this.getToken();
  },

  setUserInfo(userInfo) {
    if (userInfo) {
      localStorage.setItem(USER_KEY, JSON.stringify(userInfo));
    }
  },

  getUserInfo() {
    try {
      const raw = localStorage.getItem(USER_KEY);
      return raw ? JSON.parse(raw) : null;
    } catch (e) {
      return null;
    }
  },

  /**
   * currentUserId 返回当前登录用户 ID（字符串）。
   * 兼容两种字段名：登录响应写的是 userId，/user/profile 响应写的是 id。
   * 桌面端或未登录时返回空串。
   */
  currentUserId() {
    const info = this.getUserInfo();
    if (!info) return '';
    const id = info.userId ?? info.id;
    return id === undefined || id === null || id === '' ? '' : String(id);
  },

  /**
   * forUser 返回按用户命名空间化后的 localStorage 键。
   * 无登录用户（桌面端 / 未登录）时原样返回，保证桌面端零影响。
   */
  forUser(key) {
    const uid = this.currentUserId();
    return uid ? `${USER_NS_PREFIX}${uid}:${key}` : key;
  },

  /**
   * clearUserNamespace 清理指定用户在本地缓存中的全部业务数据。
   * userId 省略时清理当前用户。用于登出 / 切换账号时避免残留。
   */
  clearUserNamespace(userId) {
    const uid = userId === undefined || userId === null ? this.currentUserId() : String(userId);
    if (!uid) return;
    const prefix = `${USER_NS_PREFIX}${uid}:`;
    const doomed = [];
    for (let i = 0; i < localStorage.length; i++) {
      const k = localStorage.key(i);
      if (k && k.startsWith(prefix)) doomed.push(k);
    }
    doomed.forEach((k) => localStorage.removeItem(k));
  },

  onCrossTabLogout(callback) {
    const handler = (e) => {
      if (e.key === TOKEN_KEY && !e.newValue) {
        callback();
      }
    };
    window.addEventListener('storage', handler);
    return () => window.removeEventListener('storage', handler);
  },
};

export default Auth;

// 具名导出：便于非组件模块（signalMonitor.ts 等）直接引入
export { USER_NS_PREFIX };
export function scopedKey(key) {
  return Auth.forUser(key);
}
