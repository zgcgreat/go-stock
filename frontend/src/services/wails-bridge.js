// wails-bridge.js - 桥接 Wails 和 Web API，使应用同时支持桌面模式和浏览器模式

import apiService from './api.js';
import { asBlob } from 'html-docx-js-typescript';

// 检测是否在 Wails 环境中
export function isWailsMode() {
  try {
    return !!(typeof window !== 'undefined' && window.go && window.go.main && window.go.main.App);
  } catch (e) {
    return false;
  }
}

// 获取认证 token
function getAuthHeaders() {
  // 优先使用 Auth 工具类获取 token
  const token = localStorage.getItem('token');  // 现在仍然可以从 localStorage 获取
  return token ? { Authorization: `Bearer ${token}` } : {};
}

// 辅助函数：从 Web API 响应中提取数据
function extractApiData(response) {
  if (response && response.data) {
    // 标准格式 {code: 0, data: [...]}
    if (response.data.code === 0) {
      // 检查是否是分页格式 {code: 0, data: {list: [...]}}
      if (response.data.data && typeof response.data.data === 'object' && response.data.data.list !== undefined) {
        return response.data.data.list;
      }
      // 确保不返回 null/undefined，避免调用方 .map() 崩溃
      return response.data.data ?? [];
    }
    // 直接返回数据
    return response.data;
  }
  return Array.isArray(response) ? response : [];
}

// 辅助函数：从 Web API 响应中提取单个对象
function extractApiSingle(response) {
  if (response.data) {
    if (response.data.code === 0) {
      return response.data.data;
    }
    return response.data;
  }
  return response;
}

function downloadBlob(filename, blob) {
  const url = URL.createObjectURL(blob);
  const a = document.createElement('a');
  a.href = url;
  a.download = filename;
  a.click();
  URL.revokeObjectURL(url);
  a.remove();
}

// 从 Content-Disposition 头解析文件名：优先 filename*=UTF-8''（RFC 5987），回退 filename=
function contentDispositionFilename(disposition) {
  if (!disposition) return '';
  const star = disposition.match(/filename\*=(?:UTF-8'')?([^;]+)/i);
  if (star && star[1]) return star[1].replace(/^"|"$/g, '');
  const plain = disposition.match(/filename=("?)([^";]+)\1/i);
  if (plain && plain[2]) return plain[2];
  return '';
}

function normalizeBase64Payload(payload, mimeType) {
  if (!payload || typeof payload !== 'string') {
    return '';
  }
  const text = String(payload);
  const dataPrefix = `data:${mimeType};base64,`;
  if (text.startsWith(dataPrefix)) {
    return text;
  }
  return dataPrefix + text.replace(/^data:[^;]+;base64,/, '');
}

// ===== SSE 连接管理器：追踪活跃 SSE 连接，支持并发取消 =====
const sseConnections = new Map();
const sseKeys = new Set(); // 追踪当前活跃的 SSE 键名

function abortSSEByKey(key) {
  const conn = sseConnections.get(key);
  if (conn) {
    conn.aborted = true;
    if (conn.reader && typeof conn.reader.cancel === 'function') {
      conn.reader.cancel().catch(() => {});
    }
    if (conn.controller && typeof conn.controller.abort === 'function') {
      conn.controller.abort();
    }
    sseConnections.delete(key);
    sseKeys.delete(key);
  }
}

function createSSEConnection(key) {
  // 如果已有同 key 连接，先取消旧的
  if (sseKeys.has(key)) {
    abortSSEByKey(key);
  }
  const conn = { aborted: false, reader: null, controller: null };
  sseConnections.set(key, conn);
  sseKeys.add(key);
  return conn;
}

// 清理 SSE 连接记录（错误/中断分支统一调用，避免连接泄漏）
// 043 Phase6 Y2：可传 conn 做身份校验——旧连接被 abort 后其异步回调不得误删同 key 的新连接。
function cleanupSSE(key, conn) {
  if (conn) {
    const current = sseConnections.get(key);
    if (current && current !== conn) return; // 已被同 key 新连接取代，不删
  }
  sseConnections.delete(key);
  sseKeys.delete(key);
}

// SSE 场景的 401 处理：与 api.js 响应拦截器保持一致（清 token → 通知状态变化 → 跳登录）
let sseRedirecting = false;
function handleSSEUnauthorized() {
  try {
    if (sseRedirecting) return;
    sseRedirecting = true;
    localStorage.removeItem('token');
    localStorage.removeItem('user_info');
    window.dispatchEvent(new Event('user-info-updated'));
    // 保留路由守卫写入的 redirect 参数，否则登录后无处回跳
    let redirect = null;
    const m = /^#\/login\?redirect=(.*)$/.exec(window.location.hash || '');
    if (m) redirect = decodeURIComponent(m[1]);
    window.location.hash = redirect ? `#/login?redirect=${encodeURIComponent(redirect)}` : '#/login';
    setTimeout(() => { sseRedirecting = false; }, 1000);
  } catch (e) {
    sseRedirecting = false;
  }
}

/**
 * SSE 非 2xx 响应统一处理：解析错误体、401 时跳登录、并清理连接记录
 * @returns {Promise<string>} 错误信息
 */
function handleSSEHttpError(response, key) {
  cleanupSSE(key);
  if (response.status === 401) {
    handleSSEUnauthorized();
    return Promise.resolve('登录已过期，请重新登录');
  }
  return response.text().then(body => {
    try {
      const parsed = JSON.parse(body);
      return parsed.message || parsed.error || `HTTP ${response.status}`;
    } catch (e) {
      return `HTTP ${response.status}`;
    }
  }).catch(() => `HTTP ${response.status}`);
}

/**
 * SSE 工具函数：建立 SSE 连接，通过 EventsEmit 将数据分发到前端事件系统
 * @param {string} url         - SSE 接口路径（相对于 baseURL）
 * @param {object} body        - POST body
 * @param {string} eventName   - 对应的 Wails 事件名（通过 EventsEmit 触发）
 * @param {Function} doneMsg   - 生成"完成"时的消息对象，默认 'DONE'
 */
function connectSSE(url, body, eventName, doneMsg = 'DONE') {
  // ===== 创建连接标识，自动取消旧连接 =====
  const connKey = `sse_${eventName}`;
  const conn = createSSEConnection(connKey);

  const baseURL = import.meta.env.VITE_API_BASE_URL || '/api/v1';
  const token = localStorage.getItem('token');
  const fullUrl = baseURL.startsWith('http') ? `${baseURL}${url}` : `${window.location.origin}${baseURL}${url}`;

  const controller = new AbortController();
  conn.controller = controller;

  fetch(fullUrl, {
    method: 'POST',
    headers: {
      'Content-Type': 'application/json',
      ...(token ? { Authorization: `Bearer ${token}` } : {}),
    },
    body: JSON.stringify(body),
    signal: controller.signal,
  }).then(response => {
    if (!response.ok) {
      // ===== 修复：401 清 token 跳登录 + 清理连接记录 + 提取错误体 =====
      handleSSEHttpError(response, connKey).then(errorDetail => {
        EventsEmit(eventName, { error: errorDetail, status: response.status });
      });
      return;
    }
    const reader = response.body.getReader();
    conn.reader = reader; // ===== 保存 reader 以便取消 =====
    const decoder = new TextDecoder('utf-8');
    let buffer = '';

    function processLine(line) {
      if (!line.trim()) return;
      if (line.startsWith('event:')) return;
      if (line.startsWith('data:')) {
        const raw = line.slice(5).trim();
        if (raw.startsWith('{')) {
          try {
            const parsed = JSON.parse(raw);
            if (parsed.chatId !== undefined) {
              EventsEmit(eventName, doneMsg);
              return;
            }
          } catch (e) { /* ignore */ }
        }
        if (raw) {
          EventsEmit(eventName, { content: raw });
        }
      }
    }

    function read() {
      // ===== 新增：检查是否已被取消 =====
      if (conn.aborted) {
        try { reader.releaseLock(); } catch(e) { /* ignore */ }
        cleanupSSE(connKey, conn); // 身份校验：不误删同 key 新连接
        return;
      }
      reader.read().then(({ done, value }) => {
        if (done) {
          if (buffer.trim()) processLine(buffer);
          try { reader.releaseLock(); } catch(e) { /* ignore */ }
          EventsEmit(eventName, doneMsg);
          cleanupSSE(connKey, conn);
          return;
        }
        buffer += decoder.decode(value, { stream: true });
        const lines = buffer.split('\n');
        buffer = lines.pop();
        lines.forEach(processLine);
        read();
      }).catch(err => {
        try { reader.releaseLock(); } catch(e) { /* ignore */ }
        // 043 Phase6 M5：主动取消（abort）不 emit error，避免用户点"停止"却闪红错误卡片
        if (conn.aborted || (err && err.name === 'AbortError')) {
          cleanupSSE(connKey, conn);
          return;
        }
        console.error('SSE read error:', err);
        EventsEmit(eventName, { content: doneMsg, truncated: true, error: err.message });
        cleanupSSE(connKey, conn);
      });
    }
    read();
  }).catch(err => {
    if (err.name === 'AbortError') return; // 主动取消不报错
    console.error('SSE connect error:', err);
    cleanupSSE(connKey);
    // ===== 修复：区分异常中断 =====
    EventsEmit(eventName, { content: doneMsg, truncated: true, error: err.message });
  });
}

// ========== 股票相关 ==========

export function GetGroupList() {
  if (isWailsMode()) {
    return window.go.main.App.GetGroupList();
  }
  return apiService.client.get('/groups', { headers: getAuthHeaders() })
    .then(extractApiData)
    .catch(err => {
      console.warn('GetGroupList web fallback failed:', err.message);
      return [];
    });
}

export function GetStockList(keyword) {
  if (isWailsMode()) {
    return window.go.main.App.GetStockList(keyword || '');
  }
  // Web 模式：空关键词获取全部股票（用于预加载后客户端 filter 搜索）
  const params = {};
  if (keyword) {
    params.keyword = keyword;
  }
  return apiService.client.get('/stocks/search', { params, headers: getAuthHeaders() })
    .then(res => {
      if (res.data && res.data.data) {
        return res.data.data
      }
      return []
    })
    .catch(err => {
      console.warn('GetStockList web fallback failed:', err.message);
      return [];
    });
}

export function GetFollowList(groupId) {
  if (isWailsMode()) {
    return window.go.main.App.GetFollowList(groupId || 0);
  }
  const params = groupId ? { groupId } : {};
  return apiService.client.get('/stocks/follow/list', { params, headers: getAuthHeaders() })
    .then(res => {
      console.log('[GetFollowList] Raw response:', res);
      console.log('[GetFollowList] Response data:', res.data);
      const extracted = extractApiData(res);
      console.log('[GetFollowList] Extracted data:', extracted);
      return extracted;
    })
    .catch(err => {
      console.error('[GetFollowList] Error:', err);
      console.warn('GetFollowList web fallback failed:', err.message);
      return [];
    });
}

export function Follow(code) {
  if (isWailsMode()) {
    return window.go.main.App.Follow(code);
  }
  return apiService.client.post('/stocks/follow', { stockCode: code }, { headers: getAuthHeaders() })
    .then(res => res.data?.message || res.data?.data || '关注成功')
    .catch(err => err.message || '关注失败');
}

export function UnFollow(code) {
  if (isWailsMode()) {
    return window.go.main.App.UnFollow(code);
  }
  return apiService.client.delete('/stocks/unfollow', {
    data: { stockCode: code },
    headers: getAuthHeaders()
  })
    .then(res => {
      // 根据 API 响应结构适配返回值
      if (res.data?.code === 0 || res.data?.success) {
        return res.data?.message || res.data?.data || '取消关注成功';
      } else {
        // 如果后端返回了具体错误信息，直接使用
        const errorMsg = res.data?.message || res.data?.error || '取消关注失败';
        console.error('取消关注失败:', errorMsg);
        throw new Error(errorMsg);
      }
    })
    .catch(err => {
      // 提取更详细的错误信息
      if (err.response) {
        // 服务器返回了错误响应
        if (err.response.data?.message) {
          console.error('API错误:', err.response.data.message);
          throw new Error(err.response.data.message);
        } else if (err.response.data?.error) {
          console.error('API错误:', err.response.data.error);
          throw new Error(err.response.data.error);
        } else {
          const errorMsg = `取消关注失败: ${err.response.status} ${err.response.statusText}`;
          console.error('API错误:', errorMsg);
          throw new Error(errorMsg);
        }
      } else if (err.request) {
        // 请求已发出但没有收到响应
        const errorMsg = '网络错误，无法连接到服务器';
        console.error('网络错误:', errorMsg);
        throw new Error(errorMsg);
      } else {
        // 其他错误
        const errorMsg = err.message || '取消关注失败';
        console.error('请求错误:', errorMsg);
        throw new Error(errorMsg);
      }
    });
}

export function Greet(code) {
  if (isWailsMode()) {
    return window.go.main.App.Greet(code);
  }
  console.log('[Greet] Requesting realtime data for code:', code);
  // Web端：调用实时行情API，获取单只股票数据
  return apiService.client.get('/stocks/realtime', { params: { codes: code }, headers: getAuthHeaders() })
    .then(res => {
      console.log('[Greet] Raw response:', res);
      console.log('[Greet] Response data:', res.data);
      
      if (res.data && res.data.code === 0 && res.data.data) {
        // 后端返回的是数组格式 [{...}]
        const stockList = Array.isArray(res.data.data) ? res.data.data : [];
        console.log('[Greet] Stock list:', stockList);
        
        if (stockList.length > 0) {
          const stockInfo = stockList[0];
          console.log('[Greet] First stock info:', stockInfo);
          
          // 转换为前端期望的格式（与桌面端保持一致）
          // 注意：后端StockInfo结构体使用中文JSON标签
          const result = {
            '股票代码': stockInfo['股票代码'] || code,
            '股票名称': stockInfo['股票名称'] || '',
            '当前价格': stockInfo['当前价格'] || 0,
            '今日最高价': stockInfo['今日最高价'] || 0,
            '今日最低价': stockInfo['今日最低价'] || 0,
            '今日开盘价': stockInfo['今日开盘价'] || 0,
            '昨日收盘价': stockInfo['昨日收盘价'] || 0,
            '上次当前价格': stockInfo['上次当前价格'] || 0,
            changePercent: stockInfo['changePercent'] || 0,
            '涨跌值': stockInfo['changePrice'] || 0,
            '成交量': stockInfo['成交的股票数'] || 0,
            '成交额': stockInfo['成交金额'] || 0,
            '买一报价': stockInfo['买一报价'] || 0,
            '卖一报价': stockInfo['卖一报价'] || 0,
            '买一申报': stockInfo['买一申报'] || 0,
            '卖一申报': stockInfo['卖一申报'] || 0,
            '买二报价': stockInfo['买二报价'] || 0,
            '卖二报价': stockInfo['卖二报价'] || 0,
            '买三报价': stockInfo['买三报价'] || 0,
            '卖三报价': stockInfo['卖三报价'] || 0,
            '买四报价': stockInfo['买四报价'] || 0,
            '卖四报价': stockInfo['卖四报价'] || 0,
            '买五报价': stockInfo['买五报价'] || 0,
            '卖五报价': stockInfo['卖五报价'] || 0,
            sort: stockInfo['sort'] || 999,
            costPrice: stockInfo['costPrice'] || 0,
            volume: stockInfo['costVolume'] || 0,
            profit: stockInfo['profit'] || 0,
            profitAmount: stockInfo['profitAmount'] || 0,
            profitAmountToday: stockInfo['profitAmountToday'] || 0,
            highRate: stockInfo['highRate'] || 0,
            lowRate: stockInfo['lowRate'] || 0,
            date: stockInfo['日期'] || '',
            time: stockInfo['时间'] || '',
            ...stockInfo // 保留其他字段
          };
          console.log('[Greet] Converted result:', result);
          return result;
        }
      }
      console.warn('[Greet] No valid data found, returning empty object');
      return {};
    })
    .catch(err => {
      console.error('[Greet] Error:', err);
      return {};
    });
}

export function GetConfig() {
  if (isWailsMode()) {
    return window.go.main.App.GetConfig();
  }
  return apiService.client.get('/config', { headers: getAuthHeaders() })
    .then(res => res.data?.data)
    .catch(err => {
      console.warn('GetConfig web fallback failed:', err.message);
      return {};
    });
}

export function GetPromptTemplates(type, keyword) {
  if (isWailsMode()) {
    return window.go.main.App.GetPromptTemplates(type || '', keyword || '');
  }
  const params = {};
  if (type) params.type = type;
  if (keyword) params.keyword = keyword;
  return apiService.client.get('/prompts/templates', { params, headers: getAuthHeaders() })
    .then(extractApiData)
    .catch(err => {
      console.warn('GetPromptTemplates web fallback failed:', err.message);
      return [];
    });
}

export function GetAiConfigs() {
  if (isWailsMode()) {
    return window.go.main.App.GetAiConfigs();
  }
  return apiService.client.get('/ai/configs', { headers: getAuthHeaders() })
    .then(extractApiData)
    .catch(err => {
      console.warn('GetAiConfigs web fallback failed:', err.message);
      return [];
    });
}

export function GetStockKLine(code, name, days) {
  if (isWailsMode()) {
    return window.go.main.App.GetStockKLine(code, name, days);
  }
  return apiService.client.get(`/stocks/${code}/kline`, { params: { name, days }, headers: getAuthHeaders() })
    .then(extractApiData)
    .catch(err => {
      console.warn('GetStockKLine web fallback failed:', err.message);
      return [];
    });
}

export function GetStockKLineWithFallback(stockCode, stockName, klt, limit, adjust) {
  if (isWailsMode()) {
    return window.go.main.App.GetStockKLineWithFallback(stockCode, stockName, klt, limit, adjust || '');
  }
  return apiService.client.get(`/stocks/${stockCode}/kline`, {
    params: { name: stockName, klt, limit, adjust: adjust || '' },
    headers: getAuthHeaders()
  })
    .then(res => {
      const data = res.data?.data || [];
      return { data, source: 'web' };
    })
    .catch(err => {
      console.warn('GetStockKLineWithFallback web fallback failed:', err.message);
      return { data: [], source: 'web' };
    });
}

export function GetStockKLinePageWithFallback(stockCode, stockName, klt, limit, end, adjust) {
  if (isWailsMode()) {
    return window.go.main.App.GetStockKLinePageWithFallback(stockCode, stockName, klt, limit, end, adjust || '');
  }
  return apiService.client.get(`/stocks/${stockCode}/kline/page`, {
    params: { name: stockName, klt, limit, end, adjust: adjust || '' },
    headers: getAuthHeaders()
  })
    .then(res => {
      const data = res.data?.data || [];
      return { data, source: 'web' };
    })
    .catch(err => {
      console.warn('GetStockKLinePageWithFallback web fallback failed:', err.message);
      return { data: [], source: 'web' };
    });
}

export function GetStockMinutePriceLineData(code, name) {
  if (isWailsMode()) {
    return window.go.main.App.GetStockMinutePriceLineData(code, name);
  }
  let stockCode = code;
  if (code.startsWith('sh') || code.startsWith('sz')) {
    stockCode = code;
  } else if (code.startsWith('hk')) {
    stockCode = 'hk' + code.replace('hk', '');
  } else if (code.startsWith('gb_')) {
    stockCode = code.replace('gb_', '').toUpperCase() + '.OQ';
  } else {
    stockCode = 'sh' + code;
  }
  // 外部API调用加30秒超时，防止永久挂起
  const controller = new AbortController();
  const timeoutId = setTimeout(() => controller.abort(), 30000);
  return fetch(`https://web.ifzq.gtimg.cn/appstock/app/minute/query?code=${stockCode}`, {
    signal: controller.signal,
  })
    .then(res => res.json())
    .then(res => {
      const data = res.data;
      if (!data) return { priceData: [] };
      const stockData = data[stockCode];
      if (!stockData || !stockData.data || !stockData.data.data) return { priceData: [] };
      const minuteData = stockData.data.data;
      const date = stockData.date || stockData.qh_date || stockData.data.qh_date || stockData.data.date || '';
      const priceData = minuteData.map(item => {
        const parts = item.split(' ');
        return {
          time: parts[0],
          price: parseFloat(parts[1]) || 0,
          volume: parseFloat(parts[2]) || 0,
          amount: parseFloat(parts[3]) || 0
        };
      });
      return { priceData, date: date, stockName: name, stockCode: code };
    })
    .catch(err => {
      clearTimeout(timeoutId);
      if (err.name === 'AbortError') {
        console.error('GetStockMinutePriceLineData timeout');
      } else {
        console.error('GetStockMinutePriceLineData error:', err);
      }
      return { priceData: [] };
    });
}

export function SetCostPriceAndVolume(code, price, volume) {
  if (isWailsMode()) {
    return window.go.main.App.SetCostPriceAndVolume(code, price, volume);
  }
  return apiService.client.post('/stocks/cost', { code, price, volume }, { headers: getAuthHeaders() })
    .then(res => res.data?.message || res.data?.data || '设置成功')
    .catch(err => err.message || '设置失败');
}

export function SetAlarmChangePercent(alarm, alarmPrice, code) {
  if (isWailsMode()) {
    return window.go.main.App.SetAlarmChangePercent(alarm, alarmPrice, code);
  }
  return apiService.client.post('/stocks/alarm', { alarm, alarmPrice, code }, { headers: getAuthHeaders() })
    .then(res => res.data?.message || res.data?.data || '设置成功')
    .catch(err => err.message || '设置失败');
}

export function SetStockSort(sort, code) {
  if (isWailsMode()) {
    return window.go.main.App.SetStockSort(sort, code);
  }
  return apiService.client.post('/stocks/sort', { sort, code }, { headers: getAuthHeaders() })
    .then(res => res.data?.message || res.data?.data || '设置成功')
    .catch(err => err.message || '设置失败');
}

export function SetStockAICron(cron, code) {
  if (isWailsMode()) {
    return window.go.main.App.SetStockAICron(cron, code);
  }
  // [021] Web 端原先硬编码返回「设置成功」（假成功）：实际什么也没做。
  // 现改为真实落库：写关注股 cron + upsert stock_analysis 定时任务 + 调度器同步。
  // userID 由后端认证上下文注入，不采信 body。
  return apiService.client.post('/stocks/ai-cron', {
    code: code || '',
    cron: cron || '',
  }, { headers: getAuthHeaders() })
    .then(extractApiData)
    .catch(err => wiringFail('SetStockAICron', '', err));
}

export function SetTradingPrice(code, entryPrice, takeProfitPrice, stopLossPrice, costPrice) {
  if (isWailsMode()) {
    return window.go.main.App.SetTradingPrice(code, entryPrice, takeProfitPrice, stopLossPrice, costPrice);
  }
  // [018] 真接线：Web 分支原先固定返回「设置成功」，实际未落库（013 §3.6 假 stub）。
  return apiService.client.post('/stocks/trading-price', { stockCode: code, entryPrice, takeProfitPrice, stopLossPrice, costPrice }, { headers: getAuthHeaders() })
    .then(extractApiData)
    .catch(err => wiringFail('SetTradingPrice', '', err));
}

export function AddGroup(group) {
  if (isWailsMode()) {
    return window.go.main.App.AddGroup(group);
  }
  return apiService.client.post('/groups', { name: group.name, sort: group.sort, desc: group.desc }, { headers: getAuthHeaders() })
    .then(res => res.data?.message || res.data?.data || '添加成功')
    .catch(err => err.message || '添加失败');
}

export function RemoveGroup(id) {
  if (isWailsMode()) {
    return window.go.main.App.RemoveGroup(id);
  }
  return apiService.client.delete(`/groups/${id}`, { headers: getAuthHeaders() })
    .then(res => res.data?.message || '删除成功')
    .catch(err => err.message || '删除失败');
}

export function AddStockGroup(groupId, stockCode) {
  if (isWailsMode()) {
    return window.go.main.App.AddStockGroup(groupId, stockCode);
  }
  return apiService.client.post(`/groups/${groupId}/stocks`, { stockCode }, { headers: getAuthHeaders() })
    .then(res => res.data?.message || res.data?.data || '添加成功')
    .catch(err => err.message || '添加失败');
}

export function RemoveStockGroup(groupId, stockCode, index) {
  if (isWailsMode()) {
    return window.go.main.App.RemoveStockGroup(groupId, stockCode, index);
  }
  return apiService.client.delete(`/groups/${groupId}/stocks?stockCode=${encodeURIComponent(stockCode)}`, { headers: getAuthHeaders() })
    .then(res => res.data?.message || '移除成功')
    .catch(err => err.message || '移除失败');
}

export function UpdateGroupSort(id, newSort) {
  if (isWailsMode()) {
    return window.go.main.App.UpdateGroupSort(id, newSort);
  }
  return apiService.client.put(`/groups/${id}/sort`, { newSort }, { headers: getAuthHeaders() })
    .then(res => res.data?.code === 0)
    .catch(() => false);
}

export function InitializeGroupSort() {
  if (isWailsMode()) {
    return window.go.main.App.InitializeGroupSort();
  }
  // [019] 真接线：Web 分支原先固定返回 true，实际未落库（018 §1.2 #9 刻意不接，本批补隔离变体）。
  return apiService.client.post('/groups/initialize-sort', {}, { headers: getAuthHeaders() })
    .then(extractApiData)
    .catch(err => wiringFail('InitializeGroupSort', false, err));
}

export function GetGroupStockList(groupId) {
  if (isWailsMode()) {
    return window.go.main.App.GetGroupStockList(groupId);
  }
  return apiService.client.get(`/groups/${groupId}/stocks`, { headers: getAuthHeaders() })
    .then(extractApiData)
    .catch(err => {
      console.warn('GetGroupStockList web fallback failed:', err.message);
      return [];
    });
}

export function GetAllGroupStocks() {
  if (isWailsMode()) {
    return window.go.main.App.GetAllGroupStocks();
  }
  return apiService.client.get('/groups/all-stocks', { headers: getAuthHeaders() })
    .then(res => res.data?.data || {})
    .catch(() => ({}));
}

export function UpdateGroup(group) {
  if (isWailsMode()) {
    return window.go.main.App.UpdateGroup(group);
  }
  return apiService.client.put(`/groups/${group.id || group.ID}`, group, { headers: getAuthHeaders() })
    .then(res => res.data?.message || '更新成功')
    .catch(err => err.message || '更新失败');
}

export function GetUserManual() {
  if (isWailsMode()) {
    return window.go.main.App.GetUserManual();
  }
  // Web 模式：从后端 API 获取用户手册
  return apiService.client.get('/manual', { headers: getAuthHeaders() })
    .then(res => res.data?.data || '')
    .catch(err => {
      console.warn('GetUserManual web fallback failed:', err.message);
      return '';
    });
}

// ========== AI 相关 ==========

/**
 * NewChatStream - 个股 AI 分析（流式）
 * Web 模式下：使用 SSE 连接 /api/v1/ai/analyze，通过 EventsEmit('newChatStream') 分发事件
 * 消息格式与 Wails 桌面模式保持一致：
 *   - { chatId: string }  → 首条消息，通知 chatId
 *   - { content: string } → 流式文字内容
 *   - 'DONE'             → 完成信号
 */
export function NewChatStream(stock, stockCode, question, aiConfigId, sysPromptId, enableTools, think) {
  if (isWailsMode()) {
    return window.go.main.App.NewChatStream(stock, stockCode, question, aiConfigId, sysPromptId, enableTools, think);
  }
  // ===== 创建连接标识，自动取消旧同键连接 =====
  const connKey = 'newChatStream';
  const conn = createSSEConnection(connKey);

  const baseURL = import.meta.env.VITE_API_BASE_URL || '/api/v1';
  const token = localStorage.getItem('token');
  const origin = window.location.origin;
  const fullUrl = baseURL.startsWith('http') ? `${baseURL}/ai/analyze` : `${origin}${baseURL}/ai/analyze`;

  const controller = new AbortController();
  conn.controller = controller;

  fetch(fullUrl, {
    method: 'POST',
    headers: {
      'Content-Type': 'application/json',
      ...(token ? { Authorization: `Bearer ${token}` } : {}),
    },
    body: JSON.stringify({
      stockCode: stockCode,
      stockName: stock,
      question: question || '',
      aiConfigId: Number(aiConfigId) || 0,
      sysPromptId: sysPromptId != null ? Number(sysPromptId) : null,
    }),
    signal: controller.signal,
  }).then(response => {
    if (!response.ok) {
      // ===== 修复：401 清 token 跳登录 + 清理连接记录 + 提取错误体 =====
      handleSSEHttpError(response, connKey).then(errorDetail => {
        EventsEmit('newChatStream', { error: errorDetail, status: response.status });
      });
      return;
    }
    const reader = response.body.getReader();
    conn.reader = reader;
    const decoder = new TextDecoder('utf-8');
    let buffer = '';
    let eventType = '';

    function processLine(line) {
      if (!line.trim()) {
        eventType = '';
        return;
      }
      if (line.startsWith('event:')) {
        eventType = line.slice(6).trim();
        return;
      }
      if (line.startsWith('data:')) {
        const raw = line.slice(5).trim();
        if (eventType === 'chat_id') {
          EventsEmit('newChatStream', { chatId: raw });
        } else if (eventType === 'done' || (eventType === '' && raw.startsWith('{'))) {
          EventsEmit('newChatStream', 'DONE');
        } else if (raw) {
          EventsEmit('newChatStream', { content: raw });
        }
      }
    }

    function read() {
      if (conn.aborted) {
        try { reader.releaseLock(); } catch(e) { /* ignore */ }
        sseConnections.delete(connKey);
        sseKeys.delete(connKey);
        return;
      }
      reader.read().then(({ done, value }) => {
        if (done) {
          if (buffer.trim()) processLine(buffer);
          try { reader.releaseLock(); } catch(e) { /* ignore */ }
          EventsEmit('newChatStream', 'DONE');
          sseConnections.delete(connKey);
          sseKeys.delete(connKey);
          return;
        }
        buffer += decoder.decode(value, { stream: true });
        const lines = buffer.split('\n');
        buffer = lines.pop();
        lines.forEach(processLine);
        read();
      }).catch(err => {
        console.error('NewChatStream SSE read error:', err);
        try { reader.releaseLock(); } catch(e) { /* ignore */ }
        // ===== 修复：区分异常中断 =====
        EventsEmit('newChatStream', { content: 'DONE', error: err.message });
        cleanupSSE(connKey);
      });
    }
    read();
  }).catch(err => {
    if (err.name === 'AbortError') return;
    console.error('NewChatStream SSE connect error:', err);
    cleanupSSE(connKey);
    EventsEmit('newChatStream', { content: 'DONE', error: err.message });
  });

  return Promise.resolve();
}

export function SaveAIResponseResult(code, name, result, chatId, question, aiConfigId) {
  if (isWailsMode()) {
    return window.go.main.App.SaveAIResponseResult(code, name, result, chatId, question, aiConfigId);
  }
  // Web 模式下 AI 结果已由后端自动保存，前端无需重复保存
  return Promise.resolve(true);
}

export function GetAIResponseResult(id) {
  if (isWailsMode()) {
    return window.go.main.App.GetAIResponseResult(id);
  }
  return apiService.client.get('/ai/responses', { params: { stockCode: id }, headers: getAuthHeaders() })
    .then(res => {
      const d = res.data?.data;
      if (d && d.list && d.list.length > 0) return d.list[0];
      if (Array.isArray(d) && d.length > 0) return d[0];
      return null;
    })
    .catch(() => null);
}

export function GetAIResponseResultList(arg1) {
  if (isWailsMode()) return window.go.main.App.GetAIResponseResultList(arg1);
  return apiService.client.get('/ai/responses', { params: arg1, headers: getAuthHeaders() })
    .then(res => {
      const d = res.data?.data;
      if (d && d.list) return d;
      if (Array.isArray(d)) return { list: d, total: d.length };
      return { list: [], total: 0 };
    })
    .catch(() => ({ list: [], total: 0 }));
}

export function SaveAsMarkdown(filename, content) {
  if (isWailsMode()) {
    return window.go.main.App.SaveAsMarkdown(filename, content);
  }
  const safeName = String(filename || 'export').endsWith('.md') ? filename : `${filename || 'export'}.md`;
  const blob = new Blob([content || ''], { type: 'text/markdown;charset=utf-8' });
  downloadBlob(safeName, blob);
  return Promise.resolve(`已下载：${safeName}`);
}

export function SaveImage(filename, imageData) {
  if (isWailsMode()) {
    return window.go.main.App.SaveImage(filename, imageData);
  }
  const safeName = String(filename || 'export').endsWith('.png') ? filename : `${filename || 'export'}.png`;
  const imgSrc = normalizeBase64Payload(imageData, 'image/png');
  if (!imgSrc) {
    return Promise.resolve('图片数据为空，无法导出');
  }
  const a = document.createElement('a');
  a.href = imgSrc;
  a.download = safeName;
  a.click();
  a.remove();
  return Promise.resolve(safeName);
}

export async function SaveWordFile(filename, content) {
  if (isWailsMode()) {
    return window.go.main.App.SaveWordFile(filename, content);
  }
  const safeName = String(filename || 'export').endsWith('.docx') ? filename : `${filename || 'export'}.docx`;
  const html = (() => {
    try {
      const binary = atob(String(content || '').replace(/^data:[^;]+;base64,/, ''));
      const bytes = Uint8Array.from(binary, c => c.charCodeAt(0));
      return new TextDecoder('utf-8').decode(bytes);
    } catch {
      return String(content || '');
    }
  })();
  const blob = await asBlob(html || '<p></p>', { orientation: 'portrait' });
  downloadBlob(safeName, blob);
  return `已下载：${safeName}`;
}

export function ShareAnalysis(code, name) {
  if (isWailsMode()) {
    return window.go.main.App.ShareAnalysis(code, name);
  }
  return apiService.client.post('/share/analysis', { text: code, title: name }, { headers: getAuthHeaders() })
    .then(res => res.data?.data || '')
    .catch(() => '');
}

// ========== 通知相关 ==========

export function SendDingDingMessageByType(msg, code, type) {
  if (isWailsMode()) {
    return window.go.main.App.SendDingDingMessageByType(msg, code, type);
  }
  // Web端：调用 /dingding/message 接口，传入标题和消息
  const typeNames = { 1: '涨跌报警', 2: '股价报警', 3: '成本价报警' };
  const title = code || '通知';
  return apiService.client.post('/dingding/message', {
    message: msg,
    stockCode: code,
    title: typeNames[type] ? `${typeNames[type]} - ${title}` : title,
  }, { headers: getAuthHeaders() })
    .then(res => res.data?.data || '发送成功')
    .catch(() => '发送失败');
}

export function SendDingDingMessage(arg1, arg2) {
  if (isWailsMode()) return window.go.main.App.SendDingDingMessage(arg1, arg2);
  return apiService.client.post('/dingding/message', { message: arg1, stockCode: arg2 }, { headers: getAuthHeaders() })
    .then(res => res.data?.data || '发送成功')
    .catch(() => '发送成功');
}

export function SendFeishuMessageByType(msg, code, type) {
  if (isWailsMode()) {
    return window.go.main.App.SendFeishuMessageByType(msg, code, type);
  }
  return apiService.client.post('/feishu/message', { message: msg, stockCode: code, msgType: type }, { headers: getAuthHeaders() })
    .then(res => res.data?.data || '发送成功')
    .catch(() => '发送失败');
}

// ========== 版本信息 ==========

export function GetVersionInfo() {
  if (isWailsMode()) {
    return window.go.main.App.GetVersionInfo();
  }
  return Promise.resolve({ icon: '', version: 'web' });
}

export function GetEffectiveSponsorVip() {
  if (isWailsMode()) {
    return window.go.main.App.GetEffectiveSponsorVip();
  }
  // Web端：未登录时不请求 /user/profile（避免登录页/未认证状态刷 401），直接返回非 VIP
  if (!localStorage.getItem('token')) {
    return Promise.resolve({ active: false, vipLevel: 0 });
  }
  // Web端：调用 /user/profile 接口获取用户信息和VIP等级
  return apiService.client.get('/user/profile', { headers: getAuthHeaders() })
    .then(res => {
      const user = res.data || {};
      const role = user.role || 'user';
      // 管理员/超级管理员直接返回VIP2
      if (role === 'admin' || role === 'super_admin') {
        return { active: true, vipLevel: 2 };
      }
      // 普通用户：根据vipLevel和vipEndAt判断
      const vipLevel = Number(user.vipLevel ?? 0);
      const vipEndAt = user.vipEndAt || '';
      let active = false;
      if (vipLevel > 0 && vipEndAt) {
        const endDate = new Date(vipEndAt);
        active = endDate > new Date();
      }
      return { active, vipLevel };
    })
    .catch(err => {
      console.error('[GetEffectiveSponsorVip] Error:', err);
      return { active: false, vipLevel: 0 };
    });
}

export function OpenURL(url) {
  if (isWailsMode()) {
    return window.go.main.App.OpenURL(url);
  }
  window.open(url, '_blank');
  return Promise.resolve(true);
}

// ========== 事件相关 (Web 模式：客户端事件走 CustomEvent；服务端事件经 SSE 总线并入同一通路) ==========

// --- Web 服务端事件总线（004 批3）---
// 桌面的节拍由 Go cron 经 Wails 事件推送；Web 的等价物是这条 SSE 长连接：
// GET /events/stream 每 60s 广播 signalMonitorTick，解析后按同款 CustomEvent 分发，
// 下游 EventsOn 消费者（kline/signalMonitor.ts 等）零改动；promptBacktestProgress
// 等桌面事件后续也可由服务端经同一总线并入。
// 注意：客户端 EventsEmit 同样走 'web-event-*' CustomEvent，服务端事件与客户端事件共用分发通道（同名即同义）。
let webEventStreamController = null
let webEventStreamStarted = false
let webEventReconnectTimer = null

/** 拉起服务端事件流（幂等）：首个 EventsOn 注册时触发，页面生命周期内存活 */
function startWebEventStream() {
  if (webEventStreamStarted) return
  // 未登录（无 token）时不建立 SSE，避免登录页/未认证状态刷 401；登录后再次注册 EventsOn 时会重新拉起
  if (!localStorage.getItem('token')) return
  webEventStreamStarted = true
  connectWebEventStream()
}

function connectWebEventStream() {
  const baseURL = import.meta.env.VITE_API_BASE_URL || '/api/v1';
  const token = localStorage.getItem('token');
  const origin = window.location.origin;
  const fullUrl = baseURL.startsWith('http') ? `${baseURL}/events/stream` : `${origin}${baseURL}/events/stream`;
  const controller = new AbortController();
  webEventStreamController = controller;
  fetch(fullUrl, {
    headers: { ...(token ? { Authorization: `Bearer ${token}` } : {}) },
    signal: controller.signal,
  }).then(async (res) => {
    if (!res.ok || !res.body) throw new Error(`SSE HTTP ${res.status}`);
    const reader = res.body.getReader();
    const decoder = new TextDecoder();
    let buf = '';
    for (;;) {
      const { done, value } = await reader.read();
      if (done) break;
      buf += decoder.decode(value, { stream: true });
      let idx;
      while ((idx = buf.indexOf('\n\n')) >= 0) {
        const block = buf.slice(0, idx);
        buf = buf.slice(idx + 2);
        const ev = parseSSEBlock(block);
        if (ev) window.dispatchEvent(new CustomEvent('web-event-' + ev.name, { detail: ev.data }));
      }
    }
  }).catch(() => { /* 断线/未授权由下方统一重连（重连时会取到最新 token） */ })
    .finally(() => {
      if (controller.signal.aborted) return; // 主动关闭不重连
      webEventStreamController = null;
      // 未登录/已登出：不重连，等下次登录后 EventsOn 重新拉起
      if (!localStorage.getItem('token')) {
        webEventStreamStarted = false;
        return;
      }
      // 断线重连：5-10s 随机抖动，防服务端重启后的重连雪崩
      if (!webEventReconnectTimer) {
        webEventReconnectTimer = setTimeout(() => {
          webEventReconnectTimer = null;
          connectWebEventStream();
        }, 5000 + Math.random() * 5000);
      }
    });
}

/** 解析一个 SSE 块（event/data 行；'-' 前缀注释行跳过）；data 尽力 JSON 化，纯文本原样 */
function parseSSEBlock(block) {
  let name = 'message';
  const dataLines = [];
  for (const line of block.split('\n')) {
    if (line.startsWith(':') || !line.trim()) continue;
    if (line.startsWith('event:')) name = line.slice(6).trim();
    else if (line.startsWith('data:')) dataLines.push(line.slice(5).trim());
  }
  if (!dataLines.length) return null;
  const raw = dataLines.join('\n');
  let data = raw;
  try { data = JSON.parse(raw); } catch { /* 纯文本原样 */ }
  return { name, data };
}

export function EventsOn(eventName, callback) {
  if (isWailsMode()) {
    return window.runtime.EventsOn(eventName, callback);
  }
  // Web 模式使用 CustomEvent；首个监听注册时拉起服务端 SSE 事件总线（幂等）
  startWebEventStream()
  const handler = (e) => callback(e.detail);
  window.addEventListener('web-event-' + eventName, handler);
  return () => window.removeEventListener('web-event-' + eventName, handler);
}

export function EventsOff(eventName) {
  if (isWailsMode()) {
    return window.runtime.EventsOff(eventName);
  }
  // Web 模式下不需要处理（每次 EventsOn 返回的 cleanup 函数负责移除）
}

export function EventsEmit(eventName, data) {
  if (isWailsMode()) {
    return window.runtime.EventsEmit(eventName, data);
  }
  // Web 模式下使用 CustomEvent
  window.dispatchEvent(new CustomEvent('web-event-' + eventName, { detail: data }));
}

// ========== 窗口相关 ==========

export function WindowFullscreen() {
  if (isWailsMode()) {
    return window.runtime.WindowFullscreen();
  }
  document.documentElement.requestFullscreen?.();
}

export function WindowUnfullscreen() {
  if (isWailsMode()) {
    return window.runtime.WindowUnfullscreen();
  }
  document.exitFullscreen?.();
}

export function WindowReload() {
  if (isWailsMode()) {
    return window.runtime.WindowReload();
  }
  window.location.reload();
}

export function Environment() {
  if (isWailsMode()) {
    return window.runtime.Environment();
  }
  return Promise.resolve({ platform: 'web', buildType: 'web' });
}

export function WindowSetTitle(title) {
  if (isWailsMode()) {
    return window.runtime.WindowSetTitle(title);
  }
  // Web 模式下设置文档标题
  document.title = title;
}

export function Quit() {
  if (isWailsMode()) {
    return window.runtime.Quit();
  }
  // Web 模式下无法直接退出，提示用户关闭浏览器窗口
  if (confirm('确定要退出应用吗？')) {
    window.close();
  }
}

export function Hide() {
  if (isWailsMode()) {
    return window.runtime.Hide();
  }
  // Web 模式下隐藏应用（最小化到系统托盘不可用）
  console.log('Web 模式下不支持隐藏功能');
}

// ========== 额外函数 (按字母顺序) ==========

export function AbortChatWithAgent() {
  if (isWailsMode()) return window.go.main.App.AbortChatWithAgent();
  // 043 T08：无参中止 = 中止所有会话的 Agent 流（含按 sessionId 派生的 key）。
  for (const key of Array.from(sseKeys)) {
    if (key === 'ChatWithAgent' || key.startsWith('ChatWithAgent:')) abortSSEByKey(key);
  }
  return Promise.resolve();
}

// ========== 知识库 (knowledge-base-manager.vue) ==========
// 028 批次：Web 端知识库 / 知识图谱**真实接线**（此前全部是「暂未启用」占位）。
//
// 响应约定：后端统一 {code:0, message:"success", data:...}。
// kbData() 负责解包，并把业务错误(code!=0)转成异常 —— 否则组件 catch 里只有
// "失败: undefined"，用户看不到真正原因（028 实测发现的接线断点之一）。
function kbData(body) {
  if (body && typeof body === 'object' && 'code' in body) {
    if (body.code !== 0) {
      throw new Error(body.message || '知识库操作失败');
    }
    return body.data;
  }
  return body;
}

export function ListKnowledgeBases() {
  if (isWailsMode()) return window.go.main.App.ListKnowledgeBases();
  return apiService.client.get('/knowledge-base/list', { headers: getAuthHeaders() })
    .then(r => kbData(r.data) || []);
}

// ⚠️ 桌面端分支保持原样（只传 name/description）：
// 028 实测发现桌面端 `App.CreateKnowledgeBase` 虽接受 aiConfigID/embeddingModel，
// 但 bridge 历史上只转发前两个 → 桌面端建库时**丢弃用户选择的向量服务**。
// 这是桌面侧缺陷，本批遵守「桌面端不改动」铁律**不修复**，留待桌面端专项批次处理。
export function CreateKnowledgeBase(name, desc, aiConfigID, embeddingModel) {
  if (isWailsMode()) return window.go.main.App.CreateKnowledgeBase(name, desc);
  return apiService.client.post('/knowledge-base/create',
    { name, description: desc, aiConfigId: aiConfigID, embeddingModel },
    { headers: getAuthHeaders() })
    .then(r => kbData(r.data));
}

export function DeleteKnowledgeBase(name) {
  if (isWailsMode()) return window.go.main.App.DeleteKnowledgeBase(name);
  return apiService.client.post('/knowledge-base/delete', { name }, { headers: getAuthHeaders() })
    .then(r => kbData(r.data));
}

// 批量导入文件。
// - 桌面端：files = 本地路径数组，走 window.go.main.App.UploadKBFiles（原生文件对话框已选好路径）。
// - Web 端：files = File 对象数组（来自浏览器 <input type=file multiple>），
//   构造 multipart/form-data 上传到 /knowledge-base/import-files，由后端 ingestion 链入库。
//   031 批次补齐（详见 .devflow/031-kb-file-import-2026-11-14/00-design.md）。
export function UploadKBFiles(name, files) {
  if (isWailsMode()) return window.go.main.App.UploadKBFiles(name, files);
  const form = new FormData();
  form.append('kbName', name);
  for (const f of (files || [])) {
    form.append('files', f);
  }
  // ⚠️ 不要手写 Content-Type：让浏览器为 FormData 自动带 boundary。
  // 显式置 undefined 覆盖 apiService 实例默认的 application/json（否则 multipart 无 boundary，后端解析失败）。
  return apiService.client
    .post('/knowledge-base/import-files', form, {
      headers: { ...getAuthHeaders(), 'Content-Type': undefined },
    })
    .then((r) => kbData(r.data));
}

export function AddKBDocument(name, text, source) {
  if (isWailsMode()) return window.go.main.App.AddKBDocument(name, text, source);
  return apiService.client.post('/knowledge-base/add-doc',
    { kbName: name, content: text, source },
    { headers: getAuthHeaders() })
    .then(r => kbData(r.data) || []);
}

export function SearchKnowledgeBase(name, query, topK) {
  if (isWailsMode()) return window.go.main.App.SearchKnowledgeBase(name, query, topK);
  return apiService.client.post('/knowledge-base/search',
    { kbName: name, query, topK },
    { headers: getAuthHeaders() })
    .then(r => kbData(r.data) || []);
}

export function ListKBDocuments(name, page, pageSize) {
  if (isWailsMode()) return window.go.main.App.ListKBDocuments(name);
  return apiService.client.get('/knowledge-base/documents',
    { params: { name, page: page || 1, pageSize: pageSize || 20 }, headers: getAuthHeaders() })
    .then(r => kbData(r.data) || []);
}

// 返回 {items, total}
export function ListKBDocumentsPaged(name, page, pageSize) {
  if (isWailsMode()) return window.go.main.App.ListKBDocumentsPaged(name, page, pageSize);
  return apiService.client.get('/knowledge-base/documents-paged',
    { params: { name, page: page || 1, pageSize: pageSize || 20 }, headers: getAuthHeaders() })
    .then(r => kbData(r.data) || { items: [], total: 0 });
}

export function DeleteKBDocument(name, docId) {
  if (isWailsMode()) return window.go.main.App.DeleteKBDocument(name, docId);
  return apiService.client.post('/knowledge-base/delete-doc',
    { kbName: name, docId },
    { headers: getAuthHeaders() })
    .then(r => kbData(r.data));
}

export function PickKBFilePaths() {
  if (isWailsMode()) return window.go.main.App.PickKBFilePaths();
  return Promise.resolve({ code: 1, message: 'Web端暂不支持文件选择' });
}

// 列出可用 AI 服务（供 KB 选择向量模型）
//
// ⚠️ 形状归一：桌面端返回 agent.KBAIServiceOption（{id,name,modelName,modelType}），
// Web 端 /ai/configs 返回 data.AIConfig 的 JSON（ID 字段无 json tag → 键名是 "ID"）。
// 组件两侧都按 svc.id / svc.modelType 取值 → 这里统一归一成同一形状。
export function ListAIServicesForKB() {
  if (isWailsMode()) return window.go.main.App.ListAIServicesForKB();
  return apiService.client.get('/ai/configs', { headers: getAuthHeaders() })
    .then(r => {
      const body = r && r.data !== undefined ? r.data : r;
      const list = Array.isArray(body) ? body : (body && Array.isArray(body.data) ? body.data : []);
      return list.map(cfg => ({
        id: cfg.id ?? cfg.ID ?? 0,
        name: cfg.name || '',
        baseUrl: cfg.baseUrl || '',
        modelName: cfg.modelName || '',
        modelType: cfg.modelType || 'chat',
        embeddingModel: cfg.embeddingModel || ''
      }));
    });
}

export function GetLongTermMemoryAiConfigId() {
  if (isWailsMode()) return window.go.main.App.GetLongTermMemoryAiConfigId();
  return apiService.client.get('/settings/long-term-memory-ai-config-id', { headers: getAuthHeaders() }).then(r => r.data);
}

export function SetLongTermMemoryAiConfigId(id) {
  if (isWailsMode()) return window.go.main.App.SetLongTermMemoryAiConfigId(id);
  return apiService.client.post('/settings/long-term-memory-ai-config-id', { id }, { headers: getAuthHeaders() }).then(r => r.data);
}

export function GetAllKBVectorizingStatuses() {
  if (isWailsMode()) return window.go.main.App.GetAllKBVectorizingStatuses();
  return apiService.client.get('/knowledge-base/vectorizing-statuses', { headers: getAuthHeaders() })
    .then(r => kbData(r.data) || {});
}

export function GetKBVectorizingStatus(name) {
  if (isWailsMode()) return window.go.main.App.GetKBVectorizingStatus(name);
  return apiService.client.get('/knowledge-base/vectorizing-status', { params: { name }, headers: getAuthHeaders() })
    .then(r => kbData(r.data));
}

export function GetKnowledgeBase(name) {
  if (isWailsMode()) return window.go.main.App.GetKnowledgeBase(name);
  return apiService.client.get('/knowledge-base/info', { params: { name }, headers: getAuthHeaders() })
    .then(r => kbData(r.data));
}

export function GetLongTermMemoryInfo() {
  if (isWailsMode()) return window.go.main.App.GetLongTermMemoryInfo();
  return apiService.client.get('/knowledge-base/long-term-memory-info', { headers: getAuthHeaders() }).then(r => r.data);
}

export function SearchLongTermMemory(query, topK) {
  if (isWailsMode()) return window.go.main.App.SearchLongTermMemory(query, topK);
  return apiService.client.post('/knowledge-base/search-long-term-memory', { query, topK }, { headers: getAuthHeaders() }).then(r => r.data);
}

export function SearchAllKnowledge(query, topK) {
  if (isWailsMode()) return window.go.main.App.SearchAllKnowledge(query, topK);
  return apiService.client.post('/knowledge-base/search-all', { query, topK }, { headers: getAuthHeaders() })
    .then(r => kbData(r.data) || []);
}

export function ChatWithAgentKBQA(message, kbName) {
  if (isWailsMode()) return window.go.main.App.ChatWithAgentKBQA(message, kbName);
  return apiService.client.post('/knowledge-base/chat-qa', { message, kbName }, { headers: getAuthHeaders() }).then(r => r.data);
}

// ========== 知识图谱 (028 批次新增接线) ==========
// 013 批次欠账的 4 项：此前 Web 端 handler / 路由 / bridge / UI 四层全缺。

export function BuildKBGraph(kbName, aiConfigId) {
  if (isWailsMode()) return window.go.main.App.BuildKBGraph(kbName, aiConfigId);
  return apiService.client.post('/knowledge-base/graph/build',
    { kbName, aiConfigId },
    { headers: getAuthHeaders() })
    .then(r => kbData(r.data));
}

// 返回 {kbName, nodes[], edges[], builtAt, docCount}；未构建时为 null
export function GetKBGraph(kbName) {
  if (isWailsMode()) return window.go.main.App.GetKBGraph(kbName);
  return apiService.client.get('/knowledge-base/graph',
    { params: { name: kbName }, headers: getAuthHeaders() })
    .then(r => kbData(r.data));
}

// 返回 {isBuilding, totalDocs, processedDocs, nodeCount, edgeCount, error}
export function GetKBGraphBuildStatus(kbName) {
  if (isWailsMode()) return window.go.main.App.GetKBGraphBuildStatus(kbName);
  return apiService.client.get('/knowledge-base/graph/status',
    { params: { name: kbName }, headers: getAuthHeaders() })
    .then(r => kbData(r.data));
}

export function DeleteKBGraph(kbName) {
  if (isWailsMode()) return window.go.main.App.DeleteKBGraph(kbName);
  return apiService.client.post('/knowledge-base/graph/delete',
    { kbName },
    { headers: getAuthHeaders() })
    .then(r => kbData(r.data));
}

// ========== 用户画像 (user-profile.vue) ==========

export function GetUserProfile() {
  if (isWailsMode()) return window.go.main.App.GetUserProfile();
  return apiService.client.get('/user-profile', { headers: getAuthHeaders() }).then(r => r.data);
}

export function SaveUserProfile(profile) {
  if (isWailsMode()) return window.go.main.App.SaveUserProfile(profile);
  return apiService.client.post('/user-profile/save', profile, { headers: getAuthHeaders() }).then(r => r.data);
}

export function RelearnUserProfile() {
  if (isWailsMode()) return window.go.main.App.RelearnUserProfile();
  return apiService.client.post('/user-profile/relearn', {}, { headers: getAuthHeaders() }).then(r => r.data);
}

export function ClearUserProfile() {
  if (isWailsMode()) return window.go.main.App.ClearUserProfile();
  return apiService.client.post('/user-profile/clear', {}, { headers: getAuthHeaders() }).then(r => r.data);
}

export function GetAgentFeedbackStats() {
  if (isWailsMode()) return window.go.main.App.GetAgentFeedbackStats();
  return apiService.client.get('/user-profile/feedback-stats', { headers: getAuthHeaders() }).then(r => r.data);
}

export function ListAgentFeedback(page, pageSize) {
  if (isWailsMode()) return window.go.main.App.ListAgentFeedback(page, pageSize);
  return apiService.client.get('/user-profile/feedback-list', { params: { page: page || 1, pageSize: pageSize || 20 }, headers: getAuthHeaders() }).then(r => r.data);
}

// [019] 用户隔离变体：仅清空/删除当前用户反馈（替代跨用户全表 ClearFeedback/DeleteFeedback，018 §1.2 #1/#2）。
export function ClearAgentFeedback() {
  if (isWailsMode()) return window.go.main.App.ClearAgentFeedback();
  return apiService.client.post('/user-profile/feedback/clear', {}, { headers: getAuthHeaders() })
    .then(extractApiData)
    .catch(err => wiringFail('ClearAgentFeedback', false, err));
}

export function DeleteAgentFeedback(arg1) {
  if (isWailsMode()) return window.go.main.App.DeleteAgentFeedback(arg1);
  return apiService.client.delete(`/user-profile/feedback/${arg1}`, { headers: getAuthHeaders() })
    .then(extractApiData)
    .catch(err => wiringFail('DeleteAgentFeedback', false, err));
}

export function GetUserProfileEnabled() {
  if (isWailsMode()) return window.go.main.App.GetUserProfileEnabled();
  return apiService.client.get('/user-profile/enabled', { headers: getAuthHeaders() }).then(r => r.data);
}

export function SetUserProfileEnabled(enabled) {
  if (isWailsMode()) return window.go.main.App.SetUserProfileEnabled(enabled);
  return apiService.client.post('/user-profile/enabled', { enabled }, { headers: getAuthHeaders() }).then(r => r.data);
}

export function GetUserProfileUpdatedAt() {
  if (isWailsMode()) return window.go.main.App.GetUserProfileUpdatedAt();
  return apiService.client.get('/user-profile/updated-at', { headers: getAuthHeaders() }).then(r => r.data);
}

export function AbortSummaryStockNews() {
  if (isWailsMode()) return window.go.main.App.AbortSummaryStockNews();
  abortSSEByKey('SummaryStockNews_summary-news');
  return Promise.resolve();
}

export function AddPrompt(arg1) {
  if (isWailsMode()) return window.go.main.App.AddPrompt(arg1);
  // [018] 复用 data.PromptTemplateApi.AddPrompt(template, userID)；userID 由后端认证上下文注入，不采信 body。
  return apiService.client.post('/prompts/legacy-add', {
    ID: arg1?.ID ?? arg1?.id ?? 0,
    name: arg1?.name || '',
    content: arg1?.content || '',
    type: arg1?.type || '',
  }, { headers: getAuthHeaders() })
    .then(extractApiData)
    .catch(err => wiringFail('AddPrompt', '', err));
}

export function AddPromptTemplate(arg1) {
  if (isWailsMode()) return window.go.main.App.AddPromptTemplate(arg1);
  return apiService.client.post('/prompts/templates', arg1, { headers: getAuthHeaders() })
    .then(res => res.data?.message || '添加成功')
    .catch(err => {
      const msg = err.response?.data?.message || err.response?.data?.error || err.message || '添加失败';
      throw new Error(msg);
    });
}

export function AddTradingRecord(arg1) {
  if (isWailsMode()) return window.go.main.App.AddTradingRecord(arg1);
  return apiService.client.post('/trades', arg1)
    .then(res => res.data?.message || '添加成功')
    .catch(err => err.message || '添加失败');
}

export function AnalyzeSentimentWithFreqWeight(arg1) {
  if (isWailsMode()) return window.go.main.App.AnalyzeSentimentWithFreqWeight(arg1);
  // Web 模式：直接调 /market/hot-words
  // 后端 GetHotWords 会自动判断 DB 是否有数据，无数据时主动触发爬取
  return apiService.client.get('/market/hot-words', { headers: getAuthHeaders() })
    .then(res => {
      const apiData = res.data || {};
      const d = (apiData.code === 0 ? apiData.data : apiData) || {};
      const resultData = (d.result && typeof d.result.Score === 'number')
        ? d.result
        : { Score: 0, Category: 0, PositiveCount: 0, NegativeCount: 0, Description: '' };
      return {
        frequencies: Array.isArray(d.frequencies) ? d.frequencies : [],
        result: resultData,
      };
    })
    .catch(() => {
      console.error('AnalyzeSentimentWithFreqWeight failed');
      return { frequencies: [], result: { Score: 0 } };
    });
}

export function CalculateNextRunTime(arg1) {
  if (isWailsMode()) return window.go.main.App.CalculateNextRunTime(arg1);
  return apiService.client.get('/cron-task/calculate-next-run', {
    params: { expr: arg1 },
    headers: getAuthHeaders(),
  })
    .then(res => res.data?.data || '')
    .catch(() => '');
}

export function CalculateNextRunTimes(arg1, arg2) {
  if (isWailsMode()) return window.go.main.App.CalculateNextRunTimes(arg1, arg2);
  return apiService.client.get('/cron-task/calculate-next-runs', {
    params: { expr: arg1, count: arg2 || 5 },
    headers: getAuthHeaders(),
  })
    .then(res => res.data?.data || [])
    .catch(() => []);
}

/**
 * ChatWithAgent - Agent 模式流式对话
 * Web 模式下：使用 SSE 连接 /api/v1/ai/agent-chat
 * 事件通过 EventsEmit('agent-message') 分发，格式与桌面模式一致
 */
// [Web 移植] 桌面 Wails 绑定会把 JS 值自动转成 Go 期望的类型，而 Web JSON 反序列化是严格的：
// agent-chat.vue 的 selectValue 默认是字符串 "default"（无 AI 配置时不会被覆盖成数字 ID），
// 直接发字符串会让后端 `aiConfigId int` 解析失败。这里统一强制转成 int。
function toIntOrZero(v) {
  if (typeof v === 'number') return Math.trunc(v)
  const n = parseInt(v, 10)
  return Number.isNaN(n) ? 0 : n
}

export function ChatWithAgent(arg1, arg2, arg3, arg4, arg5, arg6, arg7, arg8, arg9, arg10) {
  if (isWailsMode()) return window.go.main.App.ChatWithAgent(arg1, arg2, arg3, arg4, arg5, arg6, arg7, arg8, arg9, arg10);

  // ===== 使用 SSE 管理器替代全局 window._abortAgentStream =====
  // 043 T08：connKey 按 sessionId 派生，避免多会话并发时互相顶掉连接。
  const connKey = arg8 ? `ChatWithAgent:${arg8}` : 'ChatWithAgent';
  const conn = createSSEConnection(connKey);

  // 视觉理解：arg10 = 图片列表 JSON 字符串（http(s) 外链或 base64 data URL），解析为数组随请求体下发
  let images = [];
  if (arg10) {
    try {
      const parsed = typeof arg10 === 'string' ? JSON.parse(arg10) : arg10;
      if (Array.isArray(parsed)) images = parsed.filter(u => typeof u === 'string' && u);
    } catch (e) { /* 忽略非法 imagesJSON，按无图处理 */ }
  }

  const baseURL = import.meta.env.VITE_API_BASE_URL || '/api/v1';
  const token = localStorage.getItem('token');
  const origin = window.location.origin;
  const fullUrl = baseURL.startsWith('http')
    ? `${baseURL}/ai/agent-chat`
    : `${origin}${baseURL}/ai/agent-chat`;

  const controller = new AbortController();
  conn.controller = controller;

  fetch(fullUrl, {
    method: 'POST',
    headers: {
      'Content-Type': 'application/json',
      ...(token ? { Authorization: `Bearer ${token}` } : {}),
    },
    // 007 对齐上游桌面签名：question, aiConfigId, sysPromptId, memoryMode, memoryCount,
    // thinking, agentMode, sessionId, skillDirName, imagesJSON
    body: JSON.stringify({
      question: arg1,
      aiConfigId: toIntOrZero(arg2),
      sysPromptId: arg3 || null,
      memoryMode: arg4,
      memoryCount: arg5 || 10,
      thinking: arg6 || false,
      agentMode: arg7 || '',
      sessionId: arg8 || '',
      skillDirName: arg9 || '',
      images,
    }),
    signal: controller.signal,
  }).then(response => {
    if (!response.ok) {
      // ===== 修复：401 清 token 跳登录 + 清理连接记录 + 提取错误体 =====
      handleSSEHttpError(response, connKey).then(errorMsg => {
        EventsEmit('agent-message', { role: 'assistant', content: '', error: errorMsg, sessionId: arg8 || '' });
        EventsEmit('agent-message', { content: 'agent-DONE', sessionId: arg8 || '' });
      });
      return;
    }
    const reader = response.body.getReader();
    conn.reader = reader;
    const decoder = new TextDecoder('utf-8');
    let buffer = '';
    let eventType = '';

    function processLine(line) {
      if (conn.aborted) return;
      if (!line.trim()) { eventType = ''; return; }
      if (line.startsWith('event:')) { eventType = line.slice(6).trim(); return; }
      if (line.startsWith('data:')) {
        const raw = line.slice(5).trim();
        try {
          const parsedData = JSON.parse(raw);
          // 007 协议：服务端完成哨兵为 {content:"agent-DONE", sessionId}，每条载荷均带 sessionId
          if (parsedData && parsedData.content === 'agent-DONE') {
            EventsEmit('agent-message', parsedData);
          } else if (parsedData && (parsedData.done || parsedData.finish_reason === 'stop')) {
            EventsEmit('agent-message', { content: 'agent-DONE', sessionId: parsedData.sessionId });
          } else {
            EventsEmit('agent-message', parsedData);
          }
        } catch (e) {
          if (eventType === 'done' || raw === '{}' || raw === '[DONE]') {
            EventsEmit('agent-message', { content: 'agent-DONE', sessionId: arg8 || '' });
          } else if (raw) {
            EventsEmit('agent-message', { content: raw, sessionId: arg8 || '' });
          }
        }
      }
    }

    function read() {
      if (conn.aborted) {
        try { reader.releaseLock(); } catch(e) { /* ignore */ }
        cleanupSSE(connKey, conn);
        return;
      }
      reader.read().then(({ done, value }) => {
        if (done) {
          if (buffer.trim()) processLine(buffer);
          try { reader.releaseLock(); } catch(e) { /* ignore */ }
          // 服务端正常流应有 agent-DONE 哨兵；流意外截断时兜底补发（带 sessionId 供前端路由）
          EventsEmit('agent-message', { content: 'agent-DONE', sessionId: arg8 || '' });
          cleanupSSE(connKey, conn);
          return;
        }
        buffer += decoder.decode(value, { stream: true });
        const lines = buffer.split('\n');
        buffer = lines.pop();
        lines.forEach(processLine);
        read();
      }).catch(err => {
        try { reader.releaseLock(); } catch(e) { /* ignore */ }
        // 043 Phase6 M5/Y2：主动取消不 emit error，不误删同 key 新连接
        if (conn.aborted || (err && err.name === 'AbortError')) {
          cleanupSSE(connKey, conn);
          return;
        }
        console.error('ChatWithAgent SSE read error:', err);
        EventsEmit('agent-message', { role: 'assistant', content: '', error: `流式读取错误: ${err.message || '连接中断'}`, sessionId: arg8 || '' });
        EventsEmit('agent-message', { content: 'agent-DONE', sessionId: arg8 || '' });
        cleanupSSE(connKey, conn);
      });
    }
    read();
  }).catch(err => {
    if (err.name === 'AbortError') return;
    console.error('ChatWithAgent SSE connect error:', err);
    cleanupSSE(connKey);
    EventsEmit('agent-message', { role: 'assistant', content: '', error: `连接失败: ${err.message || '网络错误'}`, sessionId: arg8 || '' });
    EventsEmit('agent-message', { content: 'agent-DONE', sessionId: arg8 || '' });
  });

  return Promise.resolve();
}

// ===== 044 断点续跑 =====
// ListResumableAgentRuns：列出当前用户可恢复的运行快照（桌面端无此能力，返回空数组）
export function ListResumableAgentRuns() {
  if (isWailsMode()) return Promise.resolve([]);
  return apiService.client.get('/ai/agent-runs', { headers: getAuthHeaders() })
    .then(r => {
      const body = r.data;
      if (body && body.code !== 0) return [];
      return Array.isArray(body?.data) ? body.data : [];
    })
    .catch(() => []);
}

// ResumeAgentChat：恢复指定 runID 的运行，SSE 事件沿用 agent-message（带 sessionId 供组件路由）。
// 签名对齐 ChatWithAgent 的 sessionId/配置参数，返回 Promise<void>；中止走 AbortChatWithAgentBySession。
export function ResumeAgentChat(runId, aiConfigId, sessionId, thinking, agentMode) {
  if (isWailsMode()) return Promise.resolve();
  const sid = sessionId || '';
  const key = sid ? `ChatWithAgent:${sid}` : 'ChatWithAgent';
  const conn = createSSEConnection(key);
  const controller = new AbortController();
  conn.controller = controller;
  const baseURL = import.meta.env.VITE_API_BASE_URL || '/api/v1';
  const token = localStorage.getItem('token');
  const origin = window.location.origin;
  const fullUrl = baseURL.startsWith('http')
    ? `${baseURL}/ai/agent-resume`
    : `${origin}${baseURL}/ai/agent-resume`;

  fetch(fullUrl, {
    method: 'POST',
    headers: {
      'Content-Type': 'application/json',
      ...(token ? { Authorization: `Bearer ${token}` } : {}),
    },
    body: JSON.stringify({
      runId,
      aiConfigId: toIntOrZero(aiConfigId),
      sessionId: sid,
      thinking: !!thinking,
      agentMode: agentMode || '',
    }),
    signal: controller.signal,
  }).then(response => {
    if (!response.ok) {
      handleSSEHttpError(response, key).then(errorMsg => {
        EventsEmit('agent-message', { role: 'assistant', content: '', error: errorMsg, sessionId: sid });
        EventsEmit('agent-message', { content: 'agent-DONE', sessionId: sid });
      });
      return;
    }
    const reader = response.body.getReader();
    conn.reader = reader;
    const decoder = new TextDecoder('utf-8');
    let buffer = '';
    function processLine(line) {
      if (conn.aborted) return;
      if (!line.trim()) return;
      if (!line.startsWith('data:')) return;
      const raw = line.slice(5).trim();
      try {
        const parsed = JSON.parse(raw);
        EventsEmit('agent-message', parsed);
      } catch {
        if (raw) EventsEmit('agent-message', { role: 'assistant', content: raw, sessionId: sid });
      }
    }
    function read() {
      if (conn.aborted) {
        try { reader.releaseLock(); } catch (e) { /* ignore */ }
        cleanupSSE(key, conn);
        return;
      }
      reader.read().then(({ done, value }) => {
        if (done) {
          if (buffer.trim()) processLine(buffer);
          try { reader.releaseLock(); } catch (e) { /* ignore */ }
          EventsEmit('agent-message', { content: 'agent-DONE', sessionId: sid });
          cleanupSSE(key, conn);
          return;
        }
        buffer += decoder.decode(value, { stream: true });
        const lines = buffer.split('\n');
        buffer = lines.pop();
        lines.forEach(processLine);
        read();
      }).catch(err => {
        try { reader.releaseLock(); } catch (e) { /* ignore */ }
        if (conn.aborted || (err && err.name === 'AbortError')) { cleanupSSE(key, conn); return; }
        EventsEmit('agent-message', { role: 'assistant', content: '', error: `恢复读取失败: ${err.message || '连接中断'}`, sessionId: sid });
        EventsEmit('agent-message', { content: 'agent-DONE', sessionId: sid });
        cleanupSSE(key, conn);
      });
    }
    read();
  }).catch(err => {
    if (err.name === 'AbortError') return;
    EventsEmit('agent-message', { role: 'assistant', content: '', error: `恢复连接失败: ${err.message || '网络错误'}`, sessionId: sid });
    EventsEmit('agent-message', { content: 'agent-DONE', sessionId: sid });
  });
  return Promise.resolve();
}

export function CheckFrequentTrading(arg1) {
  if (isWailsMode()) return window.go.main.App.CheckFrequentTrading(arg1);
  return apiService.client.get('/trades/check-frequent', { params: { stockCode: arg1 } })
    .then(res => res.data?.data || false)
    .catch(() => false);
}

export function CheckSponsorCode(arg1) {
  if (isWailsMode()) return window.go.main.App.CheckSponsorCode(arg1);
  // Web 端赞助码可能以字符串或 {sponsorCode} 对象形式传入，统一拆包后 POST /sponsor/check
  const code = typeof arg1 === 'string' ? arg1 : arg1?.sponsorCode;
  return apiService.client.post('/sponsor/check', { sponsorCode: code }, { headers: getAuthHeaders() })
    .then(res => res.data?.data || res.data || { code: 0, msg: '赞助码验证失败' })
    .catch(() => ({ code: 0, msg: '赞助码验证失败' }));
}

export function CheckUpdate(arg1) {
  if (isWailsMode()) return window.go.main.App.CheckUpdate(arg1);
  return Promise.resolve({ hasUpdate: false });
}

export function ClsCalendar() {
  if (isWailsMode()) return window.go.main.App.ClsCalendar();
  return apiService.client.get('/calendar/cls', { headers: getAuthHeaders() })
    .then(res => res.data?.data || [])
    .catch(() => []);
}

export function CreateCronTask(arg1) {
  if (isWailsMode()) return window.go.main.App.CreateCronTask(arg1);
  return apiService.client.post('/cron-task', arg1, { headers: getAuthHeaders() })
    .then(res => res.data?.message || '创建成功')
    .catch(err => err.message || '创建失败');
}

export function DeleteAIResponseResult(arg1) {
  if (isWailsMode()) return window.go.main.App.DeleteAIResponseResult(arg1);
  return apiService.client.delete(`/ai/responses/${arg1}`, { headers: getAuthHeaders() })
    .then(() => true)
    .catch(() => false);
}

export function DeleteCronTask(arg1) {
  if (isWailsMode()) return window.go.main.App.DeleteCronTask(arg1);
  return apiService.client.delete(`/cron-task/${arg1}`, { headers: getAuthHeaders() })
    .then(res => res.data?.message || '删除成功')
    .catch(err => err.message || '删除失败');
}

export function DeletePromptTemplate(arg1) {
  if (isWailsMode()) return window.go.main.App.DeletePromptTemplate(arg1);
  return apiService.client.delete(`/prompts/templates/${arg1}`, { headers: getAuthHeaders() })
    .then(res => res.data?.message || '删除成功')
    .catch(err => {
      const msg = err.response?.data?.message || err.response?.data?.error || err.message || '删除失败';
      throw new Error(msg);
    });
}

export function DeleteTradingRecord(arg1) {
  if (isWailsMode()) return window.go.main.App.DeleteTradingRecord(arg1);
  return apiService.client.delete(`/trades/${arg1}`, { headers: getAuthHeaders() })
    .then(() => true)
    .catch(() => false);
}

export function DelPrompt(arg1) {
  if (isWailsMode()) return window.go.main.App.DelPrompt(arg1);
  // [018] 复用 data.PromptTemplateApi.DelPrompt(id, userID)；userID 由后端认证上下文注入。
  return apiService.client.post('/prompts/legacy-del', { id: Number(arg1?.id ?? arg1) || 0 }, { headers: getAuthHeaders() })
    .then(extractApiData)
    .catch(err => wiringFail('DelPrompt', '', err));
}

export function EMDictCode(arg1) {
  if (isWailsMode()) return window.go.main.App.EMDictCode(arg1);
  return apiService.client.get(`/market/em-dict/${arg1}`, { headers: getAuthHeaders() })
    .then(res => res.data?.data || arg1)
    .catch(() => arg1);
}

export function EnableCronTask(arg1, arg2) {
  if (isWailsMode()) return window.go.main.App.EnableCronTask(arg1, arg2);
  return apiService.client.post(`/cron-task/${arg1}/enable`, { enable: arg2 }, { headers: getAuthHeaders() })
    .then(res => res.data?.message || (arg2 ? '已启用' : '已暂停'))
    .catch(err => err.message || '操作失败');
}

export function ExecuteCronTaskNow(arg1) {
  if (isWailsMode()) return window.go.main.App.ExecuteCronTaskNow(arg1);
  return apiService.client.post(`/cron-task/${arg1}/execute`, {}, { headers: getAuthHeaders() })
    .then(res => res.data?.message || '执行成功')
    .catch(err => err.message || '执行失败');
}

export function ExportConfig() {
  if (isWailsMode()) return window.go.main.App.ExportConfig();
  // [021] Web 端原先返回空字符串（导出无反应）；桌面端返回含明文密钥的 JSON，
  // Web 端必须脱敏 —— 后端只返回 <字段>Configured 布尔位，不含任何密钥明文。
  return apiService.client.get('/config/export', { headers: getAuthHeaders() })
    .then(extractApiData)
    .catch(err => wiringFail('ExportConfig', '', err));
}

// [048] 上游扩展：extraHeaders（JSON 字符串）+ 该配置自身的 HTTP 代理（httpProxyEnabled/httpProxy）
export function FetchAiModels(arg1, arg2, arg3, arg4, arg5) {
  if (isWailsMode()) return window.go.main.App.FetchAiModels(arg1, arg2, arg3, arg4, arg5);
  return apiService.client.get('/ai/models', {
    params: { baseUrl: arg1, apiKey: arg2, extraHeaders: arg3 || '', httpProxyEnabled: !!arg4, httpProxy: arg5 || '' },
    headers: getAuthHeaders()
  })
    .then(res => res.data?.data || [])
    .catch(() => []);
}

// [048] TestAiAPI：测试模型服务接口连通性（返回人类可读字符串）
export function TestAiAPI(arg1, arg2, arg3, arg4, arg5) {
  if (isWailsMode()) return window.go.main.App.TestAiAPI(arg1, arg2, arg3, arg4, arg5);
  return apiService.client.post('/ai/test', { baseUrl: arg1, apiKey: arg2, extraHeaders: arg3 || '', httpProxyEnabled: !!arg4, httpProxy: arg5 || '' }, { headers: getAuthHeaders() })
    .then(res => res.data?.data || '')
    .catch(err => '测试失败：' + (err.response?.data?.message || err.message || '请求失败'));
}

// [048] 上游扩展：extraHeaders + 该配置自身的 HTTP 代理；响应新增 contextWindow
export function FetchAiModelInfo(arg1, arg2, arg3, arg4, arg5, arg6) {
  if (isWailsMode()) return window.go.main.App.FetchAiModelInfo(arg1, arg2, arg3, arg4, arg5, arg6);
  return apiService.client.get('/ai/model-info', {
    params: { baseUrl: arg1, apiKey: arg2, modelName: arg3, extraHeaders: arg4 || '', httpProxyEnabled: !!arg5, httpProxy: arg6 || '' },
    headers: getAuthHeaders()
  })
    .then(res => res.data?.data || { modelName: arg3 || '', maxTokens: 0, contextWindow: 0, source: 'fallback' })
    .catch(err => {
      console.warn('FetchAiModelInfo web fallback failed:', err.message);
      return { modelName: arg3 || '', maxTokens: 0, contextWindow: 0, source: 'fallback' };
    });
}

export function FetchAndSaveMarketStatistic() {
  if (isWailsMode()) return window.go.main.App.FetchAndSaveMarketStatistic();
  return apiService.client.post('/market/statistic/fetch', {}, { headers: getAuthHeaders() })
    .then(res => res.data?.message || '获取成功')
    .catch(err => err.message || '获取失败');
}

export function GetTodayMarketStatistic() {
  if (isWailsMode()) return window.go.main.App.GetTodayMarketStatistic();
  return apiService.client.get('/market/statistic/today', { headers: getAuthHeaders() })
    .then(res => res.data?.data || [])
    .catch(() => []);
}

export function GetRecentDaysMarketStatistic(arg1) {
  if (isWailsMode()) return window.go.main.App.GetRecentDaysMarketStatistic(arg1);
  const days = arg1 || 7;
  return apiService.client.get('/market/statistic/recent', { params: { days }, headers: getAuthHeaders() })
    .then(res => res.data?.data || [])
    .catch(() => []);
}

export function GetDailyChangeStats(arg1) {
  if (isWailsMode()) return window.go.main.App.GetDailyChangeStats(arg1);
  return apiService.client.get('/stock-changes/daily-stats', { params: { days: arg1 }, headers: getAuthHeaders() })
    .then(res => res.data?.data || [])
    .catch(() => []);
}

export function GetChangeTypeDailyStats(arg1) {
  if (isWailsMode()) return window.go.main.App.GetChangeTypeDailyStats(arg1);
  return apiService.client.get('/stock-changes/type-stats', { params: { days: arg1 }, headers: getAuthHeaders() })
    .then(res => res.data?.data || [])
    .catch(() => []);
}

export function GetDailyDimensionStats(arg1, arg2, arg3) {
 if (isWailsMode()) return window.go.main.App.GetDailyDimensionStats(arg1, arg2, arg3);
 // Web端：对齐桌面端按维度(股票/行业/概念/异动类型)每日趋势接口
 return apiService.client.get('/stock-changes/dimension-stats', { params: { dimension: arg1, name: arg2, days: arg3 }, headers: getAuthHeaders() })
 .then(res => res.data?.data || [])
 .catch(() => []);
}

export function GetTypeStatsByDate(arg1) {
 if (isWailsMode()) return window.go.main.App.GetTypeStatsByDate(arg1);
 // Web端：对齐桌面端指定日期按异动类型统计接口
 return apiService.client.get('/stock-changes/type-stats-by-date', { params: { date: arg1 }, headers: getAuthHeaders() })
 .then(res => res.data?.data || [])
 .catch(() => []);
}

export function GetChangeRank(arg1, arg2) {
  if (isWailsMode()) return window.go.main.App.GetChangeRank(arg1, arg2);
  return apiService.client.get('/market/change-rank', { params: { days: arg1, topN: arg2 }, headers: getAuthHeaders() })
    .then(res => res.data?.data || { topStocks: [], topIndustries: [], topConcepts: [] })
    .catch(() => ({ topStocks: [], topIndustries: [], topConcepts: [] }));
}

export function GetMarketStatisticByDate(arg1) {
  if (isWailsMode()) return window.go.main.App.GetMarketStatisticByDate(arg1);
  return apiService.client.get('/market/statistic/by-date', { params: { date: arg1 }, headers: getAuthHeaders() })
    .then(res => res.data?.data || [])
    .catch(() => []);
}

// ========== 市场快讯「市场概览」区块（上游新版 AnalyzeMartket 所需 7 个端点） ==========
// 后端 handler: internal/handlers/market_overview_handler.go
// 路由: /market/index-quotes | index-tline | sector-anchors | emotion | global-index-trend | korea-day-kline | rzrq-trend
// 错误时返回 null/[]（不抛异常），由组件判空后保持原有界面，不破坏 Web 版异动分析模块。

export function GetIndexQuotes() {
  if (isWailsMode()) return window.go.main.App.GetIndexQuotes();
  return apiService.client.get('/market/index-quotes', { headers: getAuthHeaders() })
    .then(res => res.data?.data ?? [])
    .catch(() => []);
}

export function GetIndexTline(arg1) {
  if (isWailsMode()) return window.go.main.App.GetIndexTline(arg1);
  return apiService.client.get('/market/index-tline', { params: { date: arg1 || '' }, headers: getAuthHeaders() })
    .then(res => res.data?.data ?? null)
    .catch(() => null);
}

export function GetSectorAnchors(arg1) {
  if (isWailsMode()) return window.go.main.App.GetSectorAnchors(arg1);
  return apiService.client.get('/market/sector-anchors', { params: { date: arg1 || '' }, headers: getAuthHeaders() })
    .then(res => res.data?.data ?? [])
    .catch(() => []);
}

export function GetMarketEmotion() {
  if (isWailsMode()) return window.go.main.App.GetMarketEmotion();
  return apiService.client.get('/market/emotion', { headers: getAuthHeaders() })
    .then(res => res.data?.data ?? null)
    .catch(() => null);
}

export function GetGlobalIndexTrend(arg1) {
  if (isWailsMode()) return window.go.main.App.GetGlobalIndexTrend(arg1);
  return apiService.client.get('/market/global-index-trend', { params: { code: arg1 }, headers: getAuthHeaders() })
    .then(res => res.data?.data ?? null)
    .catch(() => null);
}

export function GetKoreaDayKLine(arg1, arg2) {
  if (isWailsMode()) return window.go.main.App.GetKoreaDayKLine(arg1, arg2);
  return apiService.client.get('/market/korea-day-kline', { params: { code: arg1, days: arg2 || 250 }, headers: getAuthHeaders() })
    .then(res => res.data?.data ?? [])
    .catch(() => []);
}

export function RzrqTrend(arg1, arg2) {
  if (isWailsMode()) return window.go.main.App.RzrqTrend(arg1, arg2);
  return apiService.client.get('/market/rzrq-trend', { params: { type: arg1 || '', code: arg2 || '' }, headers: getAuthHeaders() })
    .then(res => res.data?.data ?? null)
    .catch(() => null);
}

export function GetBKFundFlowTopListByDate(arg1, arg2) {
  if (isWailsMode()) return window.go.main.App.GetBKFundFlowTopListByDate(arg1, arg2);
  return apiService.client.get('/market/bk-fund-flow/top', {
    params: { date: arg1, topN: arg2 },
    headers: getAuthHeaders(),
  })
    .then(res => res.data?.data || [])
    .catch(() => []);
}

export function GetBKFundFlowListByDate(arg1, arg2) {
  if (isWailsMode()) return window.go.main.App.GetBKFundFlowListByDate(arg1, arg2);
  return apiService.client.get('/market/bk-fund-flow/list', {
    params: { code: arg1, date: arg2 },
    headers: getAuthHeaders(),
  })
    .then(res => res.data?.data || [])
    .catch(() => []);
}

export function FetchAndSaveBKFundFlow() {
  if (isWailsMode()) return window.go.main.App.FetchAndSaveBKFundFlow?.();
  return apiService.client.post('/market/bk-fund-flow/fetch', {}, { headers: getAuthHeaders() })
    .then(res => res.data?.message || '获取成功')
    .catch(err => err.response?.data?.message || err.message || '获取失败');
}

// 获取所有板块代码（供下拉选择）
export function GetAllBKCodes() {
  if (isWailsMode()) return window.go.main.App.GetAllBKCodes?.();
  return apiService.client.get('/market/bk-fund-flow/codes', { headers: getAuthHeaders() })
    .then(res => res.data?.data || [])
    .catch(() => []);
}

// 获取板块资金流向历史数据（折线图用，不指定日期）
export function GetBKFundFlowList(arg1, arg2) {
  if (isWailsMode()) return window.go.main.App.GetBKFundFlowList?.(arg1, arg2);
  return apiService.client.get('/market/bk-fund-flow/history', {
    params: { code: arg1, limit: arg2 },
    headers: getAuthHeaders(),
  })
    .then(res => res.data?.data || [])
    .catch(() => []);
}

// 获取最新板块资金排名（不指定日期）
export function GetBKFundFlowTopList(arg1) {
  if (isWailsMode()) return window.go.main.App.GetBKFundFlowTopList?.(arg1);
  return apiService.client.get('/market/bk-fund-flow/top-latest', {
    params: { topN: arg1 },
    headers: getAuthHeaders(),
  })
    .then(res => res.data?.data || [])
    .catch(() => []);
}

// 概念资金流向桥接函数

// GetAllConceptCodes 获取所有概念代码（供下拉选择）
export function GetAllConceptCodes() {
  if (isWailsMode()) return window.go.main.App.GetAllConceptCodes?.();
  return apiService.client.get('/market/concept-fund-flow/codes', { headers: getAuthHeaders() })
    .then(res => res.data?.data || [])
    .catch(() => []);
}

// GetConceptFundFlowListByDate 获取某个概念指定日期的资金流向历史数据
export function GetConceptFundFlowListByDate(arg1, arg2) {
  if (isWailsMode()) return window.go.main.App.GetConceptFundFlowListByDate?.(arg1, arg2);
  return apiService.client.get('/market/concept-fund-flow/list', {
    params: { code: arg1, date: arg2 },
    headers: getAuthHeaders(),
  })
    .then(res => res.data?.data || [])
    .catch(() => []);
}

// GetConceptFundFlowTopListByDate 获取指定日期最新快照的概念资金排名
export function GetConceptFundFlowTopListByDate(arg1, arg2) {
  if (isWailsMode()) return window.go.main.App.GetConceptFundFlowTopListByDate?.(arg1, arg2);
  return apiService.client.get('/market/concept-fund-flow/top', {
    params: { date: arg1, topN: arg2 },
    headers: getAuthHeaders(),
  })
    .then(res => res.data?.data || [])
    .catch(() => []);
}

export function CreateMCPServer(arg1) {
  if (isWailsMode()) return window.go.main.App.CreateMCPServer(arg1);
  return apiService.client.post('/mcp/servers', arg1, { headers: getAuthHeaders() })
    .then(res => res.data?.message || '创建成功')
    .catch(err => err.response?.data?.message || err.message || '创建失败');
}

export function UpdateMCPServer(arg1) {
  if (isWailsMode()) return window.go.main.App.UpdateMCPServer(arg1);
  return apiService.client.put(`/mcp/servers/${arg1?.id || arg1?.ID}`, arg1, { headers: getAuthHeaders() })
    .then(res => res.data?.message || '更新成功')
    .catch(err => err.response?.data?.message || err.message || '更新失败');
}

export function DeleteMCPServer(arg1) {
  if (isWailsMode()) return window.go.main.App.DeleteMCPServer(arg1);
  return apiService.client.delete(`/mcp/servers/${arg1}`, { headers: getAuthHeaders() })
    .then(res => res.data?.message || '删除成功')
    .catch(err => err.response?.data?.message || err.message || '删除失败');
}

export function GetMCPServerByID(arg1) {
  if (isWailsMode()) return window.go.main.App.GetMCPServerByID(arg1);
  return apiService.client.get(`/mcp/servers/${arg1}`, { headers: getAuthHeaders() })
    .then(res => res.data?.data || null)
    .catch(() => null);
}

export function GetMCPServerList(arg1) {
  if (isWailsMode()) return window.go.main.App.GetMCPServerList(arg1);
  const params = {
    page: arg1?.page || 1,
    pageSize: arg1?.pageSize || 10,
    name: arg1?.name || '',
    status: arg1?.status || '',
  };
  if (arg1?.enable !== undefined && arg1?.enable !== null && arg1?.enable !== '') {
    params.enable = arg1.enable;
  }
  return apiService.client.get('/mcp/servers', { params, headers: getAuthHeaders() })
    .then(res => res.data?.data || { data: [], total: 0 })
    .catch(() => ({ data: [], total: 0 }));
}

export function EnableMCPServer(arg1, arg2) {
  if (isWailsMode()) return window.go.main.App.EnableMCPServer(arg1, arg2);
  return apiService.client.post(`/mcp/servers/${arg1}/enable`, { enable: arg2 }, { headers: getAuthHeaders() })
    .then(res => res.data?.message || (arg2 ? '已启用' : '已禁用'))
    .catch(err => err.response?.data?.message || err.message || '操作失败');
}

export function TestMCPServer(arg1) {
  if (isWailsMode()) return window.go.main.App.TestMCPServer(arg1);
  return apiService.client.post(`/mcp/servers/${arg1}/test`, {}, { headers: getAuthHeaders() })
    .then(res => res.data?.data || res.data?.message || '测试完成')
    .catch(err => err.response?.data?.message || err.message || '测试失败');
}

export function GetMCPToolsByServerID(arg1) {
  if (isWailsMode()) return window.go.main.App.GetMCPToolsByServerID(arg1);
  return apiService.client.get(`/mcp/servers/${arg1}/tools`, { headers: getAuthHeaders() })
    .then(res => res.data?.data || [])
    .catch(() => []);
}

export function GetAllMCPTools() {
  if (isWailsMode()) return window.go.main.App.GetAllMCPTools();
  return apiService.client.get('/mcp/tools', { headers: getAuthHeaders() })
    .then(res => res.data?.data || [])
    .catch(() => []);
}

export function FollowFund(arg1, arg2) {
  if (isWailsMode()) return window.go.main.App.FollowFund(arg1);
  return apiService.client.post('/funds/follow', { fundCode: arg1, fundName: arg2 || '' }, { headers: getAuthHeaders() })
    .then(res => res.data?.message || '关注成功')
    .catch(err => err.message || '关注失败');
}

export function GlobalStockIndexes() {
  if (isWailsMode()) return window.go.main.App.GlobalStockIndexes();
  return apiService.client.get('/market/global-indexes', { headers: getAuthHeaders() })
    .then(res => res.data?.data || {})
    .catch(() => ({}));
}

export function ListAiAssistantSessions(keyword, limit) {
  if (isWailsMode()) return window.go.main.App.ListAiAssistantSessions ? window.go.main.App.ListAiAssistantSessions(keyword, limit) : Promise.resolve([]);
  // Web 模式：调用后端 API（keyword 模糊搜索 / limit 条数，均可选）
  const params = {};
  if (keyword) params.keyword = keyword;
  if (limit) params.limit = limit;
  return apiService.client.get('/ai/assistant/sessions', { headers: getAuthHeaders(), params })
    .then(res => res.data?.data || [])
    .catch(() => []);
}

export function DeleteAiAssistantSession(sessionId) {
  if (isWailsMode()) return window.go.main.App.DeleteAiAssistantSession ? window.go.main.App.DeleteAiAssistantSession(sessionId) : Promise.resolve('ok');
  // Web 模式：调用后端 API
  return apiService.client.delete('/ai/assistant/session/' + sessionId, { headers: getAuthHeaders() })
    .then(res => res.data?.message || '删除成功')
    .catch(err => err.message || '删除失败');
}

export function GetAiAssistantSession(arg1) {
  if (isWailsMode()) return window.go.main.App.GetAiAssistantSession(arg1);
  // Web 模式：调用后端 API
  const sessionId = arg1 || '';
  return apiService.client.get('/ai/assistant/session', { 
    params: sessionId ? { sessionId } : {},
    headers: getAuthHeaders() 
  })
    .then(res => res.data?.data || { messages: [], sessionId: '' })
    .catch(() => ({ messages: [], sessionId: '' }));
}

export function GetAiRecommendStocksList(arg1) {
  if (isWailsMode()) return window.go.main.App.GetAiRecommendStocksList(arg1);
  // Web 模式：调用后端 API
  return apiService.client.get('/ai/recommend-stocks', { params: arg1, headers: getAuthHeaders() })
    .then(res => {
      const d = res.data?.data;
      if (d && d.list) return d;
      if (Array.isArray(d)) return { list: d, total: d.length };
      return { list: [], total: 0 };
    })
    .catch(() => ({ list: [], total: 0 }));
}

export function DeleteAiRecommendStocks(id) {
  if (isWailsMode()) return window.go.main.App.DeleteAiRecommendStocks(id);
  // Web 模式：调用后端 API
  return apiService.client.delete(`/ai/recommend-stocks/${id}`, { headers: getAuthHeaders() })
    .then(res => res.data?.message || '删除成功')
    .catch(err => err.message || '删除失败');
}

export function UpdateAiRecommendStocksAlert(id, enableAlert) {
  if (isWailsMode()) return window.go.main.App.UpdateAiRecommendStocksAlert(id, enableAlert);
  // Web 模式：调用后端 API
  return apiService.client.put('/ai/recommend-stocks/alert', { id, enableAlert }, { headers: getAuthHeaders() })
    .then(res => res.data?.message || '更新成功')
    .catch(err => err.message || '更新失败');
}

export function GetAllConcepts() {
  if (isWailsMode()) return window.go.main.App.GetAllConcepts();
  return apiService.client.get('/stocks/concepts', { headers: getAuthHeaders() })
    .then(res => res.data?.data || [])
    .catch(() => []);
}

export function GetAllIndustries() {
  if (isWailsMode()) return window.go.main.App.GetAllIndustries();
  return apiService.client.get('/stocks/industries', { headers: getAuthHeaders() })
    .then(res => res.data?.data || [])
    .catch(() => []);
}

export function GetAllMarkets() {
  if (isWailsMode()) return window.go.main.App.GetAllMarkets();
  return apiService.client.get('/stocks/markets', { headers: getAuthHeaders() })
    .then(res => res.data?.data || [])
    .catch(() => []);
}

export function GetStockChanges(arg1, arg2, arg3) {
  if (isWailsMode()) return window.go.main.App.GetStockChanges(arg1, arg2, arg3);
  // Web 模式：调用后端 API
  const changeTypes = Array.isArray(arg1) ? arg1 : [];
  const pageIndex = arg2 || 0;
  const pageSize = arg3 || 50;
  
  const params = {
    pageIndex,
    pageSize,
  };
  if (changeTypes.length > 0) {
    params.changeTypes = changeTypes.join(',');
  }
  
  return apiService.client.get('/stock-changes', { params, headers: getAuthHeaders() })
    .then(res => {
      if (res.data) {
        return { data: res.data.data || [], totalCount: res.data.totalCount || 0 }
      }
      return { data: [], totalCount: 0 }
    })
    .catch(() => ({ data: [], totalCount: 0 }));
}

export function GetAllStockChangesWithPaging(arg1) {
  if (isWailsMode()) return window.go.main.App.GetAllStockChangesWithPaging(arg1);
  // Web 模式：调用后端 API
  const pageSize = arg1 || 500;
  return apiService.client.get('/stock-changes/all', { params: { pageSize }, headers: getAuthHeaders() })
    .then(res => res.data?.data || { data: [], totalCount: 0 })
    .catch(() => ({ data: [], totalCount: 0 }));
}

export function GetStockChangeHistory(arg1) {
  if (isWailsMode()) return window.go.main.App.GetStockChangeHistory(arg1);
  // Web 模式：调用后端 API
  return apiService.client.get('/stock-changes/history', { params: arg1, headers: getAuthHeaders() })
    .then(res => {
      const d = res.data?.data;
      if (d && d.list) return d;
      if (Array.isArray(d)) return { list: d, total: d.length };
      return { list: [], total: 0 };
    })
    .catch(() => ({ list: [], total: 0 }));
}

export function GetAllStockInfoById(arg1) {
  if (isWailsMode()) return window.go.main.App.GetAllStockInfoById(arg1);
  // [019] 真接线：全局主数据只读（AllStockInfo 无 user_id），替代固定返回 null。
  return apiService.client.get(`/stocks/all-info/${arg1}`, { headers: getAuthHeaders() })
    .then(extractApiData)
    .catch(err => wiringFail('GetAllStockInfoById', null, err));
}

export function GetAllStockInfoList(arg1) {
  if (isWailsMode()) return window.go.main.App.GetAllStockInfoList(arg1);
  return apiService.client.get('/stocks/all-info/list', { params: { page: arg1?.page || 1, pageSize: arg1?.pageSize || 50 }, headers: getAuthHeaders() })
    .then(res => res.data?.data || { list: [], total: 0 })
    .catch(() => ({ list: [], total: 0 }));
}

export function GetAllStocks(arg1, arg2, arg3, arg4) {
  if (isWailsMode()) return window.go.main.App.GetAllStocks(arg1, arg2, arg3, arg4);
  const params = {
    page: arg1 || 1,
    pageSize: arg2 || 50,
    keyword: arg3 || '',
  };
  // 将技术指标对象转换为查询参数
  if (arg4) {
    Object.keys(arg4).forEach(key => {
      if (arg4[key] === true) {
        params[key] = 'true';
      } else if (typeof arg4[key] === 'number' && arg4[key] > 0) {
        params[key] = arg4[key].toString();
      }
    });
  }
  return apiService.client.get('/stocks/all', { params, headers: getAuthHeaders() })
    .then(res => {
      console.log('GetAllStocks web response:', res.data)
      return res.data?.data || { result: { data: [], count: 0 } }
    })
    .catch(() => ({ result: { data: [], count: 0 } }));
}

export function GetCronTaskByID(arg1) {
  if (isWailsMode()) return window.go.main.App.GetCronTaskByID(arg1);
  return apiService.client.get(`/cron-task/${arg1}`, { headers: getAuthHeaders() })
    .then(res => res.data?.data || null)
    .catch(() => null);
}

export function GetCronTaskList(arg1) {
  if (isWailsMode()) return window.go.main.App.GetCronTaskList(arg1);
  const params = {
    page: arg1?.page || 1,
    pageSize: arg1?.pageSize || 10,
  };
  if (arg1?.name) params.name = arg1.name;
  if (arg1?.taskType) params.taskType = arg1.taskType;
  if (arg1?.status && arg1.status !== '') params.status = arg1.status;
  return apiService.client.get('/cron-task', { params, headers: getAuthHeaders() })
    .then(res => res.data?.data || { data: [], total: 0 })
    .catch(() => ({ data: [], total: 0 }));
}

export function GetCronTaskTypes() {
  if (isWailsMode()) return window.go.main.App.GetCronTaskTypes();
  return apiService.client.get('/cron-task/types', { headers: getAuthHeaders() })
    .then(res => res.data?.data || [])
    .catch(() => []);
}

export function GetFollowedFund() {
  if (isWailsMode()) return window.go.main.App.GetFollowedFund();
  return apiService.client.get('/funds/follow/list', { headers: getAuthHeaders() })
    .then(extractApiData)
    .catch(() => []);
}

export function GetfundList(arg1) {
  if (isWailsMode()) return window.go.main.App.GetfundList(arg1);
  // 桌面端 arg1 是搜索关键字；Web 端转成 q 参数（模糊匹配 code/name/full_name）
  return apiService.client.get('/funds', { params: { q: arg1 || '' }, headers: getAuthHeaders() })
    .then(extractApiData)
    .catch(() => []);
}

export function GetHotStrategy() {
  if (isWailsMode()) return window.go.main.App.GetHotStrategy();
  return apiService.client.get('/market/hot-strategy', { headers: getAuthHeaders() })
    .then(res => res.data)
    .catch(() => ({}));
}

export function GetIndustryRank(arg1, arg2) {
  if (isWailsMode()) return window.go.main.App.GetIndustryRank(arg1, arg2);
  return apiService.client.get('/market/industry-rank', { params: { sort: arg1, cnt: arg2 }, headers: getAuthHeaders() })
    .then(res => res.data?.data || [])
    .catch(() => []);
}

export function GetIndustryMoneyRankSina(arg1, arg2) {
  if (isWailsMode()) return window.go.main.App.GetIndustryMoneyRankSina(arg1, arg2);
  return apiService.client.get('/market/industry-money-rank', { params: { fenlei: arg1, sort: arg2 }, headers: getAuthHeaders() })
    .then(res => res.data?.data || [])
    .catch(() => []);
}

export function GetMoneyRankSina(arg1) {
  if (isWailsMode()) return window.go.main.App.GetMoneyRankSina(arg1);
  return apiService.client.get('/market/money-rank', { params: { sort: arg1 }, headers: getAuthHeaders() })
    .then(res => res.data?.data || [])
    .catch(() => []);
}

export function GetStockMoneyTrendByDay(arg1, arg2) {
  if (isWailsMode()) return window.go.main.App.GetStockMoneyTrendByDay(arg1, arg2);
  return apiService.client.get(`/market/stocks/${arg1}/money-trend`, { params: { days: arg2 }, headers: getAuthHeaders() })
    .then(res => res.data?.data || [])
    .catch(() => []);
}

export function GetPromptTemplateList(arg1) {
  if (isWailsMode()) return window.go.main.App.GetPromptTemplateList(arg1);
  return apiService.client.get('/prompts/templates', { params: arg1, headers: getAuthHeaders() })
    .then(res => res.data?.data || { list: [], total: 0, totalPages: 0 })
    .catch(() => ({ list: [], total: 0, totalPages: 0 }));
}

export function GetSponsorInfo() {
  if (isWailsMode()) return window.go.main.App.GetSponsorInfo();
  return apiService.client.get('/sponsor/info', { headers: getAuthHeaders() })
    .then(res => res.data?.data || { sponsor: false })
    .catch(() => ({ sponsor: false }));
}

export function GetStockEastMoneyKLine(arg1, arg2, arg3, arg4) {
  if (isWailsMode()) return window.go.main.App.GetStockEastMoneyKLine(arg1, arg2, arg3, arg4);
  // arg1=code, arg2=stockName, arg3=klt, arg4=limit
  return apiService.client.get(`/stocks/${arg1}/kline`, { params: { klt: arg3, days: arg4 }, headers: getAuthHeaders() })
    .then(res => res.data?.data?.kline || [])
    .catch(() => []);
}

export function GetStockEastMoneyKLinePage(arg1, arg2, arg3, arg4, arg5) {
  if (isWailsMode()) return window.go.main.App.GetStockEastMoneyKLinePage(arg1, arg2, arg3, arg4, arg5);
  // arg1=code, arg2=stockName, arg3=klt, arg4=limit, arg5=end
  return apiService.client.get(`/stocks/${arg1}/kline`, { params: { klt: arg3, days: arg4, page: arg5 }, headers: getAuthHeaders() })
    .then(res => res.data?.data || { kline: [], total: 0 })
    .catch(() => ({ kline: [], total: 0 }));
}

export function GetStockRealTimePrice(arg1) {
  if (isWailsMode()) return window.go.main.App.GetStockRealTimePrice(arg1);
  // 归一化结构：与 Wails 端返回 {code, price, preClose, changePercent} 保持一致
  return apiService.client.get('/stocks/price-info', { params: { stockCode: arg1 }, headers: getAuthHeaders() })
    .then(res => res.data?.data || { code: -1, price: 0 })
    .catch(() => ({ code: -1, price: 0 }));
}

// GetDailyOperationPlanList 分页查询每日操作计划
export function GetDailyOperationPlanList(arg1) {
  if (isWailsMode()) return window.go.main.App.GetDailyOperationPlanList(arg1);
  const params = {};
  if (arg1) {
    if (arg1.page) params.page = arg1.page;
    if (arg1.pageSize) params.pageSize = arg1.pageSize;
    if (arg1.stockCode) params.stockCode = arg1.stockCode;
    if (arg1.stockName) params.stockName = arg1.stockName;
    if (arg1.planDate) params.planDate = arg1.planDate;
    if (arg1.status) params.status = arg1.status;
  }
  return apiService.client.get('/daily-operation-plans', { params, headers: getAuthHeaders() })
    .then(res => res.data?.data || { list: [], total: 0 })
    .catch(() => ({ list: [], total: 0 }));
}

// SaveDailyOperationPlan 新增或更新每日操作计划
export function SaveDailyOperationPlan(arg1) {
  if (isWailsMode()) return window.go.main.App.SaveDailyOperationPlan(arg1);
  return apiService.client.post('/daily-operation-plans', arg1, { headers: getAuthHeaders() })
    .then(res => res.data?.message || '保存成功')
    .catch(err => err.message || '保存失败');
}

// DeleteDailyOperationPlan 根据 ID 删除每日操作计划
export function DeleteDailyOperationPlan(arg1) {
  if (isWailsMode()) return window.go.main.App.DeleteDailyOperationPlan(arg1);
  return apiService.client.delete(`/daily-operation-plans/${arg1}`, { headers: getAuthHeaders() })
    .then(res => res.data?.message || '删除成功')
    .catch(err => err.message || '删除失败');
}

// UpdateDailyOperationPlanStatus 更新每日操作计划状态
export function UpdateDailyOperationPlanStatus(arg1, arg2) {
  if (isWailsMode()) return window.go.main.App.UpdateDailyOperationPlanStatus(arg1, arg2);
  return apiService.client.put(`/daily-operation-plans/${arg1}/status`, { status: arg2 }, { headers: getAuthHeaders() })
    .then(res => res.data?.message || '更新成功')
    .catch(err => err.message || '更新失败');
}

// UpdateDailyOperationPlanAlert 更新每日操作计划盘中预警开关
export function UpdateDailyOperationPlanAlert(arg1, arg2) {
  if (isWailsMode()) return window.go.main.App.UpdateDailyOperationPlanAlert(arg1, arg2);
  return apiService.client.put(`/daily-operation-plans/${arg1}/alert`, { enableAlert: arg2 }, { headers: getAuthHeaders() })
    .then(res => res.data?.message || '更新成功')
    .catch(err => err.message || '更新失败');
}

// GetTdxMinuteTimeData 获取 TDX 分时数据
export function GetTdxMinuteTimeData(arg1) {
  if (isWailsMode()) return window.go.main.App.GetTdxMinuteTimeData(arg1);
  return apiService.client.get('/tdx/minute', { params: { stockCode: arg1 }, headers: getAuthHeaders() })
    .then(res => res.data?.data || { items: [] })
    .catch(() => ({ items: [] }));
}

// GetAllTdxTransactionData 获取 TDX 成交明细
export function GetAllTdxTransactionData(arg1) {
  if (isWailsMode()) return window.go.main.App.GetAllTdxTransactionData(arg1);
  return apiService.client.get('/tdx/transactions', { params: { stockCode: arg1 }, headers: getAuthHeaders() })
    .then(res => res.data?.data || [])
    .catch(() => []);
}

// UpdateAiConfigs 更新 AI 模型服务配置
export function UpdateAiConfigs(arg1) {
  if (isWailsMode()) return window.go.main.App.UpdateAiConfigs(arg1);
  return apiService.client.put('/ai/configs', arg1, { headers: getAuthHeaders() })
    .then(res => res.data?.message || '保存成功')
    .catch(err => err.message || '保存失败');
}

export function GetTelegraphList(arg1) {
  if (isWailsMode()) return window.go.main.App.GetTelegraphList(arg1);
  return apiService.client.get('/telegraph', { params: { source: arg1 }, headers: getAuthHeaders() })
    .then(extractApiData)
    .catch(() => []);
}

export function GetTradingRecordList(arg1) {
  if (isWailsMode()) return window.go.main.App.GetTradingRecordList(arg1);
  // Web 模式：调用后端 API
  return apiService.client.get('/trades', { params: arg1, headers: getAuthHeaders() })
    .then(res => {
      const d = res.data?.data;
      if (d && d.list) return d;
      if (Array.isArray(d)) return { list: d, total: d.length };
      return { list: [], total: 0 };
    })
    .catch(() => ({ list: [], total: 0 }));
}

export function GetTradingRecordStatistics() {
  if (isWailsMode()) return window.go.main.App.GetTradingRecordStatistics();
  return apiService.client.get('/trades/statistics', { headers: getAuthHeaders() })
    .then(res => res.data?.data || {})
    .catch(() => ({}));
}

// UploadImageToImageBed 把 base64 图片（data URL 或纯 base64）托管到免费图床（img.scdn.io）换外链。
// Wails 模式：桌面绑定直调。Web 模式：POST /ai/upload-image。
export function UploadImageToImageBed(base64Data, filename) {
  if (isWailsMode()) return window.go.main.App.UploadImageToImageBed(base64Data, filename);
  return apiService.client.post('/ai/upload-image', { base64Data, fileName: filename || 'image.png' }, { headers: getAuthHeaders() })
    .then(extractApiData)
    .then(d => d?.url || d);
}

// ImportTradingRecordsFromExcel 导入交易记录。
// Wails 模式：忽略 file 参数，弹原生文件选择框（桌面绑定无参）。
// Web 模式：需要传入用户选择的 File 对象，multipart 上传到 /trades/import。
export function ImportTradingRecordsFromExcel(file) {
  if (isWailsMode()) return window.go.main.App.ImportTradingRecordsFromExcel();
  if (!file) return Promise.reject(new Error('请先选择要导入的文件'));
  const formData = new FormData();
  formData.append('file', file);
  return apiService.client.post('/trades/import', formData, {
    headers: { ...getAuthHeaders(), 'Content-Type': 'multipart/form-data' }
  }).then(extractApiData);
}

// ExportTradingRecordTemplate 下载交易记录导入模板（.xlsx）。
// Wails 模式：弹保存对话框，返回保存路径（空串=用户取消）。
// Web 模式：拉取附件流触发浏览器下载，返回下载文件名。
export function ExportTradingRecordTemplate() {
  if (isWailsMode()) return window.go.main.App.ExportTradingRecordTemplate();
  return apiService.client.get('/trades/template', {
    headers: getAuthHeaders(),
    responseType: 'blob'
  }).then(res => {
    const fileName = decodeURIComponent(contentDispositionFilename(res.headers?.get('Content-Disposition'))) || '交易记录导入模板.xlsx';
    downloadBlob(fileName, new Blob([res.data], { type: 'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet' }));
    return fileName;
  });
}

// ExportTableToXLSX 通用表格导出 Excel（.xlsx，支持二级表头）。
// Wails 模式：弹保存对话框，返回保存路径（空串=用户取消）。
// Web 模式：POST 表格 JSON 到 /export/table-xlsx，附件流触发浏览器下载，返回下载文件名。
export function ExportTableToXLSX(fileName, table) {
  if (isWailsMode()) return window.go.main.App.ExportTableToXLSX(fileName, table);
  const name = fileName || '导出数据.xlsx';
  return apiService.client.post('/export/table-xlsx', { fileName: name, table }, {
    headers: getAuthHeaders(),
    responseType: 'blob'
  }).then(res => {
    downloadBlob(name, new Blob([res.data], { type: 'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet' }));
    return name;
  });
}

export function GlobalStockIndexesReadable() {
  if (isWailsMode()) return window.go.main.App.GlobalStockIndexesReadable();
  return GlobalStockIndexes().then(data => {
    if (Array.isArray(data)) return data;
    if (!data || typeof data !== 'object') return [];
    return Object.keys(data).map(key => ({ name: key, value: data[key] }));
  });
}

export function HotStock(arg1) {
  if (isWailsMode()) return window.go.main.App.HotStock(arg1);
  return apiService.client.get('/market/hot-stock', { params: { marketType: arg1 }, headers: getAuthHeaders() })
    .then(res => res.data?.data || [])
    .catch(() => []);
}

export function HotEvent(arg1) {
  if (isWailsMode()) return window.go.main.App.HotEvent(arg1);
  return apiService.client.get('/market/hot-event', { params: { size: arg1 }, headers: getAuthHeaders() })
    .then(res => res.data?.data || [])
    .catch(() => []);
}

export function HotTopic(arg1) {
  if (isWailsMode()) return window.go.main.App.HotTopic(arg1);
  return apiService.client.get('/market/hot-topic', { params: { size: arg1 }, headers: getAuthHeaders() })
    .then(res => res.data?.data || [])
    .catch(() => []);
}

export function InvestCalendarTimeLine(arg1) {
  if (isWailsMode()) return window.go.main.App.InvestCalendarTimeLine(arg1);
  return apiService.client.get('/calendar/invest', { params: { yearMonth: arg1 }, headers: getAuthHeaders() })
    .then(res => res.data?.data || [])
    .catch(() => []);
}

export function IndustryResearchReport(arg1) {
  if (isWailsMode()) return window.go.main.App.IndustryResearchReport(arg1);
  return apiService.client.get('/research/industry-report', { params: { industryCode: arg1 }, headers: getAuthHeaders() })
    .then(res => res.data?.data || [])
    .catch(() => []);
}

export function LongTigerRank(arg1) {
  if (isWailsMode()) return window.go.main.App.LongTigerRank(arg1);
  return apiService.client.get('/market/long-tiger', { params: { date: arg1 }, headers: getAuthHeaders() })
    .then(res => res.data?.data || [])
    .catch(() => []);
}

export function ReFleshTelegraphList(arg1) {
  if (isWailsMode()) return window.go.main.App.ReFleshTelegraphList(arg1);
  return apiService.client.get('/telegraph/refresh', { params: { source: arg1 }, headers: getAuthHeaders() })
    .then(extractApiData)
    .catch(() => []);
}

export function SaveAiAssistantSession(arg1, arg2) {
  if (isWailsMode()) return window.go.main.App.SaveAiAssistantSession(arg1, arg2);
  // Web 模式：调用后端 API
  const sessionId = arg1;
  const messages = arg2;
  return apiService.client.post('/ai/assistant/session', 
    { sessionId, messages }, 
    { headers: getAuthHeaders() }
  )
    .then(res => res.data?.message || '保存成功')
    .catch(err => err.message || '保存失败');
}

export function SaveStockChangesToHistory(arg1) {
  if (isWailsMode()) return window.go.main.App.SaveStockChangesToHistory(arg1);
  const changeTypes = Array.isArray(arg1) ? arg1 : [];
  const params = {};
  if (changeTypes.length > 0) {
    params.changeTypes = changeTypes.join(',');
  }
  return apiService.client.post('/stock-changes/save', {}, { params, headers: getAuthHeaders() })
    .then(res => res.data?.message || '保存成功')
    .catch(err => err.message || '保存失败');
}

export function SearchCronTasks(arg1) {
  if (isWailsMode()) return window.go.main.App.SearchCronTasks(arg1);
  return apiService.client.get('/cron-task/search', { params: { keyword: arg1 || '' }, headers: getAuthHeaders() })
    .then(res => res.data?.data || [])
    .catch(() => []);
}

export function SearchStock(arg1) {
  if (isWailsMode()) return window.go.main.App.SearchStock(arg1);
  return apiService.client.get('/stocks/indicator-search', { params: { keyword: arg1 }, headers: getAuthHeaders() })
    .then(res => res.data)
    .catch(() => ({}));
}

export function ShareText(arg1, arg2) {
  if (isWailsMode()) return window.go.main.App.ShareText(arg1, arg2);
  return apiService.client.post('/share/text', { text: arg1, title: arg2 }, { headers: getAuthHeaders() })
    .then(res => res.data?.data || '')
    .catch(() => '');
}

export function StockNotice(arg1) {
  if (isWailsMode()) return window.go.main.App.StockNotice(arg1);
  return apiService.client.get('/research/stock-notice', { params: { stockCode: arg1 }, headers: getAuthHeaders() })
    .then(res => res.data?.data || [])
    .catch(() => []);
}

export function StockResearchReport(arg1) {
  if (isWailsMode()) return window.go.main.App.StockResearchReport(arg1);
  return apiService.client.get('/research/stock-report', { params: { stockCode: arg1 }, headers: getAuthHeaders() })
    .then(res => res.data?.data || [])
    .catch(() => []);
}

/**
 * SummaryStockNews - 市场资讯 AI 总结（流式）
 * Web 模式下复用 /api/v1/ai/analyze 接口，将股票新闻摘要问题传入
 * 事件通过 EventsEmit('summary-news') 分发
 */
export function SummaryStockNews(arg1, arg2, arg3, arg4, arg5, arg6, arg7) {
  if (isWailsMode()) return window.go.main.App.SummaryStockNews(arg1, arg2, arg3, arg4, arg5, arg6, arg7);

  // Wails 参数签名: SummaryStockNews(question, aiConfigId, sysPromptId, enableTools, think, eventName, historyJSON)
  const question = arg1 || '';
  const aiConfigId = Number(arg2) || 0;
  const sysPromptId = arg3 != null ? Number(arg3) : null;
  const eventName = arg6 || 'summary-news';

  // ===== 使用 SSE 管理器替代全局 window._abortNewsStream =====
  const connKey = `SummaryStockNews_${eventName}`;
  const conn = createSSEConnection(connKey);

  const baseURL = import.meta.env.VITE_API_BASE_URL || '/api/v1';
  const token = localStorage.getItem('token');
  const origin = window.location.origin;
  const fullUrl = baseURL.startsWith('http')
    ? `${baseURL}/ai/analyze`
    : `${origin}${baseURL}/ai/analyze`;

  const controller = new AbortController();
  conn.controller = controller;

  fetch(fullUrl, {
    method: 'POST',
    headers: {
      'Content-Type': 'application/json',
      ...(token ? { Authorization: `Bearer ${token}` } : {}),
    },
    body: JSON.stringify({
      stockCode: '',
      stockName: '',
      question: question,
      aiConfigId: aiConfigId,
      sysPromptId: sysPromptId,
    }),
    signal: controller.signal,
  }).then(response => {
    if (!response.ok) {
      // ===== 修复：401 清 token 跳登录 + 清理连接记录 + 提取错误体 =====
      handleSSEHttpError(response, connKey).then(errorDetail => {
        EventsEmit(eventName, { error: errorDetail, status: response.status });
      });
      return;
    }
    const reader = response.body.getReader();
    conn.reader = reader;
    const decoder = new TextDecoder('utf-8');
    let buffer = '';
    let eventType = '';

    function processLine(line) {
      if (conn.aborted) return;
      if (!line.trim()) { eventType = ''; return; }
      if (line.startsWith('event:')) { eventType = line.slice(6).trim(); return; }
      if (line.startsWith('data:')) {
        const raw = line.slice(5).trim();
        if (eventType === 'chat_id') {
          // 忽略 chatId 事件
        } else if (eventType === 'done') {
          EventsEmit(eventName, 'DONE');
        } else if (raw) {
          EventsEmit(eventName, { content: raw });
        }
      }
    }

    function read() {
      if (conn.aborted) {
        try { reader.releaseLock(); } catch(e) { /* ignore */ }
        sseConnections.delete(connKey);
        sseKeys.delete(connKey);
        return;
      }
      reader.read().then(({ done, value }) => {
        if (done) {
          if (buffer.trim()) processLine(buffer);
          try { reader.releaseLock(); } catch(e) { /* ignore */ }
          EventsEmit(eventName, 'DONE');
          sseConnections.delete(connKey);
          sseKeys.delete(connKey);
          return;
        }
        buffer += decoder.decode(value, { stream: true });
        const lines = buffer.split('\n');
        buffer = lines.pop();
        lines.forEach(processLine);
        read();
      }).catch(err => {
        console.error('SummaryStockNews SSE read error:', err);
        try { reader.releaseLock(); } catch(e) { /* ignore */ }
        EventsEmit(eventName, { content: 'DONE', error: err.message });
        sseConnections.delete(connKey);
        sseKeys.delete(connKey);
      });
    }
    read();
  }).catch(err => {
    if (err.name === 'AbortError') return;
    console.error('SummaryStockNews SSE connect error:', err);
    cleanupSSE(connKey);
    EventsEmit(eventName, { content: 'DONE', error: err.message });
  });

  return Promise.resolve();
}

export function UnFollowFund(arg1) {
  if (isWailsMode()) return window.go.main.App.UnFollowFund(arg1);
  return apiService.client.delete('/funds/unfollow', { params: { code: arg1 }, headers: getAuthHeaders() })
    .then(res => res.data?.message || '取消关注成功')
    .catch(err => err.message || '取消关注失败');
}

export function UpdateConfig(arg1) {
  if (isWailsMode()) return window.go.main.App.UpdateConfig(arg1);
  return apiService.client.post('/config', arg1, { headers: getAuthHeaders() })
    .then(res => res.data?.message || '更新成功')
    .catch(err => err.message || '更新失败');
}

export function UpdateCronTask(arg1) {
  if (isWailsMode()) return window.go.main.App.UpdateCronTask(arg1);
  const taskId = arg1.ID || arg1.id;
  return apiService.client.put(`/cron-task/${taskId}`, arg1, { headers: getAuthHeaders() })
    .then(res => res.data?.message || '更新成功')
    .catch(err => err.message || '更新失败');
}

export function UpdatePromptTemplate(arg1) {
  if (isWailsMode()) return window.go.main.App.UpdatePromptTemplate(arg1);
  return apiService.client.put(`/prompts/templates/${arg1.ID || arg1}`, arg1, { headers: getAuthHeaders() })
    .then(res => res.data?.message || '更新成功')
    .catch(err => {
      const msg = err.response?.data?.message || err.response?.data?.error || err.message || '更新失败';
      throw new Error(msg);
    });
}

export function UpdateTradingRecord(arg1) {
  if (isWailsMode()) return window.go.main.App.UpdateTradingRecord(arg1);
  return apiService.client.put(`/trades/${arg1.ID || arg1}`, arg1, { headers: getAuthHeaders() })
    .then(res => res.data?.message || '更新成功')
    .catch(err => err.message || '更新失败');
}

export function ValidateCronExpr(arg1) {
  if (isWailsMode()) return window.go.main.App.ValidateCronExpr(arg1);
  return apiService.client.get('/cron-task/validate', { params: { expr: arg1 }, headers: getAuthHeaders() })
    .then(res => res.data?.valid ? 'Cron 表达式有效' : res.data?.message || '无效')
    .catch(err => err.message || '验证失败');
}

export function BrowserOpenURL(url) {
  if (isWailsMode()) return window.runtime.BrowserOpenURL(url);
  window.open(url, '_blank');
}

// ────────────────────────────────────────────────────────────────────
// 028 批次定性：以下 5 个函数是**桌面专用**的股票基础信息管理操作，
// Web 端**不接**（且前端零消费方 —— `grep frontend/src/` 除本文件外无任何调用）。
//
//   AddAllStockInfo / BatchDeleteAllStockInfo / CheckStockBaseInfo
//   DeleteAllStockInfo / DeleteStockChangeHistory
//
// 理由：
//   · 桌面语义 = 拉全量 stock_basic.json + TDX 增量校准 + 清理历史；
//     Web 端无对应 UI 入口，接了也没有用户价值。
//   · `stock_basic` 是**共享型**数据（无 user_id，股票基础信息天然全局），
//     不存在「按用户隔离」语义，接线也不会带来隔离收益。
//
// Web 分支保留为**显式占位**（返回 falsy / "Web mode not supported"），
// 而不是删除导出 —— 删除会一并削掉桌面端经 bridge 的调用路径，
// 与「桌面端不改动」铁律冲突。审计口径：**已定性为桌面专用，不接**。
// ────────────────────────────────────────────────────────────────────
export function AddAllStockInfo(arg1) {
  if (isWailsMode()) return window.go.main.App.AddAllStockInfo(arg1);
  return Promise.resolve(false);
}

export function AddCronTask(arg1) {
  if (isWailsMode()) return window.go.main.App.AddCronTask(arg1);
  return CreateCronTask(arg1);
}

export function AnalyzeSentiment(arg1) {
  if (isWailsMode()) return window.go.main.App.AnalyzeSentiment(arg1);
  return apiService.client.get('/market/sentiment', { params: { text: arg1 || '' }, headers: getAuthHeaders() })
    .then(res => res.data?.data ?? res.data)
    .catch(() => null);
}

export function BatchDeleteAIResponseResult(arg1) {
  if (isWailsMode()) return window.go.main.App.BatchDeleteAIResponseResult(arg1);
  const ids = Array.isArray(arg1) ? arg1 : [];
  return Promise.all(ids.map(id => DeleteAIResponseResult(id)))
    .then(results => results.every(Boolean) ? '删除成功' : '部分删除失败')
    .catch(() => '删除失败');
}

export function BatchDeleteAllStockInfo(arg1) {
  if (isWailsMode()) return window.go.main.App.BatchDeleteAllStockInfo(arg1);
  return Promise.resolve('Web mode not supported');
}

export function CheckStockBaseInfo() {
  if (isWailsMode()) return window.go.main.App.CheckStockBaseInfo();
  return Promise.resolve(false);
}

export function CreateSkill(arg1) {
  if (isWailsMode()) return window.go.main.App.CreateSkill(arg1);
  return apiService.client.post('/skills', arg1, { headers: getAuthHeaders() })
    .then(res => res.data?.message || '创建成功')
    .catch(err => err.response?.data?.message || err.message || '创建失败');
}

export function DeleteAllStockInfo(arg1) {
  if (isWailsMode()) return window.go.main.App.DeleteAllStockInfo(arg1);
  return Promise.resolve(false);
}

export function DeleteSkill(arg1) {
  if (isWailsMode()) return window.go.main.App.DeleteSkill(arg1);
  return apiService.client.delete(`/skills/${arg1}`, { headers: getAuthHeaders() })
    .then(res => res.data?.message || '删除成功')
    .catch(err => err.response?.data?.message || err.message || '删除失败');
}

export function DeleteStockChangeHistory() {
  if (isWailsMode()) return window.go.main.App.DeleteStockChangeHistory();
  return Promise.resolve();
}

export function EnableSkill(arg1, arg2) {
  if (isWailsMode()) return window.go.main.App.EnableSkill(arg1, arg2);
  return apiService.client.post(`/skills/${arg1}/enable`, { enable: arg2 }, { headers: getAuthHeaders() })
    .then(res => res.data?.message || (arg2 ? '已启用' : '已禁用'))
    .catch(err => err.response?.data?.message || err.message || '操作失败');
}

export function GetAllSkills() {
  if (isWailsMode()) return window.go.main.App.GetAllSkills();
  return apiService.client.get('/skills/all', { headers: getAuthHeaders() })
    .then(res => res.data?.data || [])
    .catch(() => []);
}

export function GetLatestTradingDay() {
  if (isWailsMode()) return window.go.main.App.GetLatestTradingDay();
  // [018] 移植 app_common.go 的最近交易日逻辑，交易日判定复用 data.IsTradingDay（含节假日缓存）。
  return apiService.client.get('/market/latest-trading-day', { headers: getAuthHeaders() })
    .then(extractApiData)
    .catch(err => wiringFail('GetLatestTradingDay', '', err));
}

export function IsTradingDay(date) {
  if (isWailsMode()) return window.go.main.App.IsTradingDay(date);
  // [018] Web 分支原硬编码 false，与同域 IsTradingTime 早已解桩形成「半套功能」。
  return apiService.client.get('/market/is-trading-day', { params: { date: date || '' }, headers: getAuthHeaders() })
    .then(extractApiData)
    .catch(err => wiringFail('IsTradingDay', false, err));
}

export function GetSkillByID(arg1) {
  if (isWailsMode()) return window.go.main.App.GetSkillByID(arg1);
  return apiService.client.get(`/skills/${arg1}`, { headers: getAuthHeaders() })
    .then(res => res.data?.data || null)
    .catch(() => null);
}

export function GetSkillList(arg1) {
  if (isWailsMode()) return window.go.main.App.GetSkillList(arg1);
  const params = {
    page: arg1?.page || 1,
    pageSize: arg1?.pageSize || 10,
    name: arg1?.name || '',
    category: arg1?.category || '',
  };
  if (arg1?.enable !== undefined && arg1?.enable !== null && arg1?.enable !== '') {
    params.enable = arg1.enable;
  }
  return apiService.client.get('/skills', { params, headers: getAuthHeaders() })
    .then(res => res.data?.data || { data: [], total: 0 })
    .catch(() => ({ data: [], total: 0 }));
}

export function GetStockCommonKLine(arg1, arg2, arg3) {
  if (isWailsMode()) return window.go.main.App.GetStockCommonKLine(arg1, arg2, arg3);
  // [018] 上游 stockName 参数未使用，仅按 code + days 调 GetCommonKLineData(code, "day", days)。
  return apiService.client.get('/stocks/common-kline', { params: { stockCode: arg1, days: arg3 || 365 }, headers: getAuthHeaders() })
    .then(extractApiData)
    .catch(err => wiringFail('GetStockCommonKLine', [], err));
}

export function GetTimezone() {
  if (isWailsMode()) return window.go.main.App.GetTimezone();
  return Promise.resolve('Asia/Shanghai');
}

export function GetTradingRecordById(arg1) {
  if (isWailsMode()) return window.go.main.App.GetTradingRecordById(arg1);
  // [019] 真接线：用户隔离读取（替代固定返回 null，018 §1.2 #17）。
  return apiService.client.get(`/stocks/trading-record/${arg1}`, { headers: getAuthHeaders() })
    .then(extractApiData)
    .catch(err => wiringFail('GetTradingRecordById', null, err));
}

export function GetUplimitHot(date, limit = 20) {
  if (isWailsMode()) return window.go.main.App.GetUplimitHot(date, limit);
  return apiService.client.get('/market/uplimit-hot', { params: { date: date || '', limit }, headers: getAuthHeaders() })
    .then(res => res.data)
    .catch(() => null);
}

export function InitCronTasks() {
  if (isWailsMode()) return window.go.main.App.InitCronTasks();
  return Promise.resolve();
}

// IsTradingTime/IsHKTradingTime/IsUSTradingTime 交易时段判定（004 批1 复活）。
// 原 Web 模式硬编码返回 false——信号引擎的 anyMarketOpen() 恒 false，一轮扫描都不会执行；
// 现走后端统一实现 GET /market/trading-time（与桌面同一份口径，含节假日校验）。
// 失败回退 false（与桌面引擎对单市场判定失败的容错语义一致）。
export function IsTradingTime() {
  if (isWailsMode()) return window.go.main.App.IsTradingTime();
  return apiService.client.get('/market/trading-time', { params: { market: 'a' }, headers: getAuthHeaders() })
    .then(extractApiData)
    .then((d) => !!d?.trading)
    .catch(() => false);
}

export function IsHKTradingTime() {
  if (isWailsMode()) return window.go.main.App.IsHKTradingTime();
  return apiService.client.get('/market/trading-time', { params: { market: 'hk' }, headers: getAuthHeaders() })
    .then(extractApiData)
    .then((d) => !!d?.trading)
    .catch(() => false);
}

export function IsUSTradingTime() {
  if (isWailsMode()) return window.go.main.App.IsUSTradingTime();
  return apiService.client.get('/market/trading-time', { params: { market: 'us' }, headers: getAuthHeaders() })
    .then(extractApiData)
    .then((d) => !!d?.trading)
    .catch(() => false);
}

export function NewsPush(arg1, arg2) {
  if (isWailsMode()) return window.go.main.App.NewsPush(arg1, arg2);
  return Promise.resolve();
}

export function UpdateSkill(arg1) {
  if (isWailsMode()) return window.go.main.App.UpdateSkill(arg1);
  return apiService.client.put(`/skills/${arg1?.id || arg1?.ID}`, arg1, { headers: getAuthHeaders() })
    .then(res => res.data?.message || '更新成功')
    .catch(err => err.response?.data?.message || err.message || '更新失败');
}

export function ImportSkills(fileOrData) {
  if (isWailsMode()) {
    // 桌面端：如果传的是文件对象，先读取内容
    if (fileOrData instanceof File) {
      return fileOrData.text().then(text => {
        const skills = JSON.parse(text);
        return window.go.main.App.ImportSkills(skills);
      });
    }
    return window.go.main.App.ImportSkills(fileOrData);
  }
  // Web 端：文件上传
  if (fileOrData instanceof File) {
    const formData = new FormData();
    formData.append('file', fileOrData);
    return apiService.client.post('/skills/import', formData, {
      headers: { ...getAuthHeaders(), 'Content-Type': 'multipart/form-data' }
    }).then(res => res.data)
      .catch(err => err.response?.data || { code: 1, message: err.message || '导入失败' });
  }
  // Web 端：直接传 JSON 数组
  return apiService.client.post('/skills/import', fileOrData, { headers: getAuthHeaders() })
    .then(res => res.data)
    .catch(err => err.response?.data || { code: 1, message: err.message || '导入失败' });
}

export function ExportAllSkills() {
  if (isWailsMode()) return window.go.main.App.ExportAllSkills();
  const baseURL = import.meta.env.VITE_API_BASE_URL || '/api/v1';
  const token = localStorage.getItem('token');
  const url = baseURL.startsWith('http') ? `${baseURL}/skills/export` : `/api/v1/skills/export`;
  // 下载文件
  return fetch(url, {
    headers: { ...(token ? { Authorization: `Bearer ${token}` } : {}) }
  }).then(res => res.blob()).then(blob => {
    const a = document.createElement('a');
    a.href = URL.createObjectURL(blob);
    const disposition = res.headers?.get('Content-Disposition') || '';
    const match = disposition.match(/filename=(.+)/);
    a.download = match ? match[1] : 'skills-export.json';
    a.click();
    URL.revokeObjectURL(a.href);
    return '导出成功';
  }).catch(err => '导出失败: ' + (err?.message || err));
}

export function ExportSkillByID(id) {
  if (isWailsMode()) return window.go.main.App.ExportSkillByID(id);
  const baseURL = import.meta.env.VITE_API_BASE_URL || '/api/v1';
  const token = localStorage.getItem('token');
  const url = baseURL.startsWith('http') ? `${baseURL}/skills/${id}/export` : `/api/v1/skills/${id}/export`;
  return fetch(url, {
    headers: { ...(token ? { Authorization: `Bearer ${token}` } : {}) }
  }).then(res => res.blob()).then(blob => {
    const a = document.createElement('a');
    a.href = URL.createObjectURL(blob);
    const disposition = res.headers?.get('Content-Disposition') || '';
    const match = disposition.match(/filename=(.+)/);
    a.download = match ? match[1] : `skill-${id}.json`;
    a.click();
    URL.revokeObjectURL(a.href);
    return '导出成功';
  }).catch(err => '导出失败: ' + (err?.message || err));
}

// ========== 桌面端专用功能（Web 端 no-op） ==========

export function RestartAsAdmin() {
  if (isWailsMode()) return window.go.main.App.RestartAsAdmin();
  // Web 模式下不支持以管理员身份重启
  console.warn('Web 模式下不支持 RestartAsAdmin');
  return Promise.resolve();
}

// ========== 基金相关新增 ==========

export function GetFollowedFundPaged(arg1, arg2, arg3) {
  if (isWailsMode()) return window.go.main.App.GetFollowedFundPaged(arg1, arg2, arg3);
  const params = {
    page: arg1 || 1,
    pageSize: arg2 || 20,
    keyword: arg3 || '',
  };
  return apiService.client.get('/funds/follow/paged', { params, headers: getAuthHeaders() })
    .then(res => res.data?.data || { list: [], total: 0 })
    .catch(() => ({ list: [], total: 0 }));
}

export function SearchFundCodes(arg1) {
  if (isWailsMode()) return window.go.main.App.SearchFundCodes(arg1);
  return apiService.client.get('/funds/search', { params: { keyword: arg1 }, headers: getAuthHeaders() })
    .then(res => res.data?.data || [])
    .catch(() => []);
}

export function GetFundKLine(arg1, arg2, arg3) {
  if (isWailsMode()) return window.go.main.App.GetFundKLine(arg1, arg2, arg3);
  return apiService.client.get(`/funds/${arg1}/kline`, { params: { klt: arg2, limit: arg3 }, headers: getAuthHeaders() })
    .then(res => res.data?.data || null)
    .catch(() => null);
}

export function GetFundRanking(arg1, arg2, arg3, arg4, arg5, arg6) {
  if (isWailsMode()) return window.go.main.App.GetFundRanking(arg1, arg2, arg3, arg4, arg5, arg6);
  const params = {
    marketType: arg1 || 'kf',
    fundType: arg2 || 'all',
    sortField: arg3 || 'jnzf',
    sortOrder: arg4 || 'desc',
    pageIndex: arg5 || 1,
    pageSize: arg6 || 50,
  };
  return apiService.client.get('/funds/ranking', { params, headers: getAuthHeaders() })
    .then(res => res.data?.data || { items: [], totalCount: 0 })
    .catch(() => ({ items: [], totalCount: 0 }));
}

export function GetFundHistoryNetValue(arg1, arg2, arg3, arg4, arg5) {
  if (isWailsMode()) return window.go.main.App.GetFundHistoryNetValue(arg1, arg2, arg3, arg4, arg5);
  // 桌面端第 2 参语义是 pageSize（取最近 N 条，Go 方法为 (fundCode, pageSize, startDate, endDate)），
  // Web 端对齐：pageIndex 固定 1，否则深翻页会取到陈旧数据且易触发上游超时
  const params = {
    pageIndex: 1,
    pageSize: arg2 || 30,
    startDate: arg3 || '',
    endDate: arg4 || '',
  };
  return apiService.client.get(`/funds/${arg1}/history`, { params, headers: getAuthHeaders() })
    .then(res => res.data?.data || [])
    .catch(() => []);
}

export function GetFundTop10Holdings(arg1) {
  if (isWailsMode()) return window.go.main.App.GetFundTop10Holdings(arg1);
  return apiService.client.get(`/funds/${arg1}/holdings`, { headers: getAuthHeaders() })
    .then(res => res.data?.data || [])
    .catch(() => []);
}

// ========== 自定义策略相关 ==========

export function GetAllCustomStrategies() {
  if (isWailsMode()) return window.go.main.App.GetAllCustomStrategies();
  return apiService.client.get('/custom-strategies', { headers: getAuthHeaders() })
    .then(res => res.data?.data || [])
    .catch(() => []);
}

export function GetCustomStrategyList(arg1) {
  if (isWailsMode()) return window.go.main.App.GetCustomStrategyList(arg1);
  const params = {
    page: arg1?.page || 1,
    pageSize: arg1?.pageSize || 10,
  };
  if (arg1?.name) params.name = arg1.name;
  return apiService.client.get('/custom-strategies/list', { params, headers: getAuthHeaders() })
    .then(res => res.data?.data || { list: [], total: 0 })
    .catch(() => ({ list: [], total: 0 }));
}

export function SaveCustomStrategy(arg1) {
  if (isWailsMode()) return window.go.main.App.SaveCustomStrategy(arg1);
  return apiService.client.post('/custom-strategies', arg1, { headers: getAuthHeaders() })
    .then(res => res.data?.message || '保存成功')
    .catch(err => err.message || '保存失败');
}

export function DeleteCustomStrategy(arg1) {
  if (isWailsMode()) return window.go.main.App.DeleteCustomStrategy(arg1);
  return apiService.client.delete(`/custom-strategies/${arg1}`, { headers: getAuthHeaders() })
    .then(res => res.data?.message || '删除成功')
    .catch(err => err.message || '删除失败');
}

// ========== 筹码分布 / 通达信 F10（[017] 013 §3 F7 处置） ==========
//
// 这 7 个函数在 Web 分支原本请求 server.go 未注册的路由，且后端 data 层也无对应实现，
// 再用 .catch(() => []) 把 404 静默吞掉 —— 故障完全不可观测。按 012 P0-B 范式改为
// 明确 no-op + console.warn；补齐真实实现登记到 013 批次（不在 017 范围）。
// 桌面 Wails 分支原样保留，不影响桌面端。
function unsupportedWebApi(name, fallback) {
  console.warn('[Web 未接线] ' + name + '：该能力在 Web 端尚未实现（登记 013 批次）')
  return Promise.resolve(fallback)
}

export function GetChipDistribution(arg1, arg2, arg3, arg4) {
  if (isWailsMode()) return window.go.main.App.GetChipDistribution(arg1, arg2, arg3, arg4);
  return unsupportedWebApi('GetChipDistribution', {});
}

export function GetTdxCallAuction(arg1, arg2, arg3) {
  if (isWailsMode()) return window.go.main.App.GetTdxCallAuction(arg1, arg2, arg3);
  return unsupportedWebApi('GetTdxCallAuction', []);
}

export function GetTdxCompanyCategoryContent(arg1, arg2) {
  if (isWailsMode()) return window.go.main.App.GetTdxCompanyCategoryContent(arg1, arg2);
  return unsupportedWebApi('GetTdxCompanyCategoryContent', '');
}

export function GetTdxCompanyCategoryList(arg1) {
  if (isWailsMode()) return window.go.main.App.GetTdxCompanyCategoryList(arg1);
  return unsupportedWebApi('GetTdxCompanyCategoryList', []);
}

export function GetTdxCompanyInfo(arg1) {
  if (isWailsMode()) return window.go.main.App.GetTdxCompanyInfo(arg1);
  return unsupportedWebApi('GetTdxCompanyInfo', {});
}

export function GetTdxFinanceInfo(arg1) {
  if (isWailsMode()) return window.go.main.App.GetTdxFinanceInfo(arg1);
  return unsupportedWebApi('GetTdxFinanceInfo', {});
}

export function GetTdxXDXRInfo(arg1) {
  if (isWailsMode()) return window.go.main.App.GetTdxXDXRInfo(arg1);
  return unsupportedWebApi('GetTdxXDXRInfo', []);
}

// ========== 桌面端托盘功能（Web 端 no-op） ==========

export function HideToTray() {
  if (isWailsMode()) return window.go.main.App.HideToTray();
  console.warn('Web 模式下不支持 HideToTray');
  return Promise.resolve();
}

export function ShowFromTray() {
  if (isWailsMode()) return window.go.main.App.ShowFromTray();
  console.warn('Web 模式下不支持 ShowFromTray');
  return Promise.resolve();
}

// ========== 设备绑定相关（桌面授权专用） ==========
// [012] Web 端无本机硬件码 / 设备绑定概念。此前 Web 分支请求 /device/* 两个未注册路由，
// 会被 NoRoute 回退成 index.html（返回 HTML 而非 JSON），静默降级成空值。改为明确 no-op。

export function GetMachineId() {
  if (isWailsMode()) return window.go.main.App.GetMachineId();
  return Promise.resolve('');
}

export function CheckDeviceBinding(arg1) {
  if (isWailsMode()) return window.go.main.App.CheckDeviceBinding(arg1);
  return Promise.resolve({ bound: false });
}

export function QuitApp() {
  if (isWailsMode()) return window.go.main.App.QuitApp();
  // Web 模式下无法直接退出
  if (confirm('确定要退出应用吗？')) {
    window.close();
  }
  return Promise.resolve();
}

// ========== 概念板块/炒作题材/融资融券 ==========

// [012] 概念标签管理 8 项 + 每日操作计划详情：后端 handler 与路由早已就绪，
// 此前缺 bridge 同名导出导致整块功能在 Web 端不可达。写操作走 conceptAdmin 管理员组。
export function GetConceptList() {
  if (isWailsMode()) return window.go.main.App.GetConceptList();
  return apiService.client.get('/concepts', { headers: getAuthHeaders() })
    .then(extractApiData)
    .catch(() => []);
}

export function AddConcept(concept) {
  if (isWailsMode()) return window.go.main.App.AddConcept(concept);
  const body = typeof concept === 'string' ? { name: concept, sort: 0 } : (concept || {});
  return apiService.client.post('/concepts', { name: body.name, sort: body.sort || 0 }, { headers: getAuthHeaders() })
    .then(res => res.data?.message || '添加成功')
    .catch(err => err.response?.data?.message || err.message || '添加失败');
}

export function UpdateConcept(id, name) {
  if (isWailsMode()) return window.go.main.App.UpdateConcept(id, name);
  return apiService.client.put(`/concepts/${id}`, { name }, { headers: getAuthHeaders() })
    .then(res => res.data?.message || '修改成功')
    .catch(err => err.response?.data?.message || err.message || '修改失败');
}

export function RemoveConcept(conceptId) {
  if (isWailsMode()) return window.go.main.App.RemoveConcept(conceptId);
  return apiService.client.delete(`/concepts/${conceptId}`, { headers: getAuthHeaders() })
    .then(res => res.data?.message || '移除成功')
    .catch(err => err.response?.data?.message || err.message || '移除失败');
}

export function AddStockConcept(conceptId, stockCode) {
  if (isWailsMode()) return window.go.main.App.AddStockConcept(conceptId, stockCode);
  return apiService.client.post('/concepts/stocks', { conceptId, stockCode }, { headers: getAuthHeaders() })
    .then(res => res.data?.message || '添加成功')
    .catch(err => err.response?.data?.message || err.message || '添加失败');
}

export function RemoveStockConcept(code, name, conceptId) {
  if (isWailsMode()) return window.go.main.App.RemoveStockConcept(code, name, conceptId);
  return apiService.client.delete('/concepts/stocks', {
    data: { code, name, conceptId },
    headers: getAuthHeaders()
  })
    .then(res => res.data?.message || '移除成功')
    .catch(err => err.response?.data?.message || err.message || '移除失败');
}

export function GetAllStockConcepts() {
  if (isWailsMode()) return window.go.main.App.GetAllStockConcepts();
  return apiService.client.get('/concepts/stocks/all', { headers: getAuthHeaders() })
    .then(extractApiData)
    .catch(() => []);
}

export function GetStockConceptsByStockCode(stockCode) {
  if (isWailsMode()) return window.go.main.App.GetStockConceptsByStockCode(stockCode);
  return apiService.client.get('/concepts/stocks/by-code', {
    params: { stockCode },
    headers: getAuthHeaders()
  })
    .then(extractApiData)
    .catch(() => []);
}

export function GetDailyOperationPlanByID(id) {
  if (isWailsMode()) return window.go.main.App.GetDailyOperationPlanByID(id);
  return apiService.client.get(`/daily-operation-plans/${id}`, { headers: getAuthHeaders() })
    .then(extractApiData)
    .catch(() => null);
}

export function ConceptDetail(arg1) {
  if (isWailsMode()) return window.go.main.App.ConceptDetail(arg1);
  return apiService.client.get('/market/concept-detail', { params: { conceptCode: arg1 }, headers: getAuthHeaders() })
    .then(extractApiData)
    .catch(() => null);
}

export function ConceptKLine(arg1) {
  if (isWailsMode()) return window.go.main.App.ConceptKLine(arg1);
  return apiService.client.get('/market/concept-kline', { params: { plateCode: arg1 }, headers: getAuthHeaders() })
    .then(extractApiData)
    .catch(() => null);
}

export function ConceptRealHead(arg1) {
  if (isWailsMode()) return window.go.main.App.ConceptRealHead(arg1);
  return apiService.client.get('/market/concept-realhead', { params: { plateCode: arg1 }, headers: getAuthHeaders() })
    .then(extractApiData)
    .catch(() => null);
}

export function ConceptStocks(arg1, arg2) {
  if (isWailsMode()) return window.go.main.App.ConceptStocks(arg1, arg2);
  return apiService.client.get('/market/concept-stocks', { params: { conceptCode: arg1, page: arg2 }, headers: getAuthHeaders() })
    .then(extractApiData)
    .catch(() => []);
}

export function FindConceptCodeByName(arg1) {
  if (isWailsMode()) return window.go.main.App.FindConceptCodeByName(arg1);
  return apiService.client.get('/market/concept-code-by-name', { params: { name: arg1 }, headers: getAuthHeaders() })
    .then(extractApiData)
    .catch(() => '');
}

export function GetAllConceptPlates() {
  if (isWailsMode()) return window.go.main.App.GetAllConceptPlates();
  return apiService.client.get('/market/concept-plates', { headers: getAuthHeaders() })
    .then(extractApiData)
    .catch(() => []);
}

export function ConceptEventList(arg1) {
  if (isWailsMode()) return window.go.main.App.ConceptEventList(arg1);
  const params = arg1 ? { date: arg1 } : {};
  return apiService.client.get('/market/concept-events', { params, headers: getAuthHeaders() })
    .then(extractApiData)
    .catch(() => []);
}

export function RzrqRank(arg1, arg2, arg3, arg4, arg5, arg6) {
  if (isWailsMode()) return window.go.main.App.RzrqRank(arg1, arg2, arg3, arg4, arg5, arg6);
  return apiService.client.get('/market/rzrq-rank', {
    params: { type: arg1, sortKey: arg2, sortType: arg3, date: arg4, length: arg5, offset: arg6 },
    headers: getAuthHeaders()
  })
    .then((response) => {
      const list = extractApiData(response)
      return { type: arg1, list: Array.isArray(list) ? list : [] }
    })
    .catch(() => ({ type: arg1, list: [] }));
}

// ========== 技能广场 ==========

// [011] PlazaSession 建立当前用户的广场服务端会话：后端用服务端持有的派生凭据登录外部广场，
// Token/凭据不出后端。返回 {code, data:{user(昵称/VIP 展示信息)}}；Web 专用，桌面端有自己的凭据体系。
export function PlazaSession() {
  if (isWailsMode()) return { code: 1, message: '桌面端无需服务端会话' };
  return apiService.client.post('/plaza/session', {}, { headers: getAuthHeaders() })
    .then(res => res.data)
    .catch(err => ({ code: 1, message: err.response?.data?.message || err.message || '会话建立失败' }));
}

export function PromptPlazaRequest(method, apiBase, path, query, body, token) {
  if (isWailsMode()) return window.go.main.App.PromptPlazaRequest(method, apiBase, path, query, body, token);
  // Web 模式：走后端同源代理 /api/v1/plaza/proxy，避免浏览器直连外部 HTTP
  // （HTTPS 页面下会被混合内容拦截，且外部服务通常未配置 CORS）
  return apiService.client.post('/plaza/proxy', {
    method: method || 'GET',
    apiBase: apiBase || '',
    path: path || '',
    query: query || {},
    body: body || '',
    token: token || ''
  }, { headers: getAuthHeaders() })
    .then(res => res.data)
    .catch(() => ({ code: -1, message: '请求失败' }));
}

export function ListFilesystemSkills() {
  if (isWailsMode()) return window.go.main.App.ListFilesystemSkills();
  // Web 模式：列出服务器端技能目录（与桌面同源：agent.RootDir()/skills）
  return apiService.client.get('/skills/filesystem', { headers: getAuthHeaders() })
    .then(extractApiData)
    .then(list => (Array.isArray(list) ? list : []))
    .catch(() => []);
}

export function PackSkillToBase64(arg1) {
  if (isWailsMode()) return window.go.main.App.PackSkillToBase64(arg1);
  // Web 模式：打包服务器端 skills 目录下的技能（011 批次，与桌面同语义）
  return apiService.client.get(`/skills/filesystem/${encodeURIComponent(arg1)}/pack`, { headers: getAuthHeaders() })
    .then(res => res.data)
    .catch(err => ({ code: -1, msg: err.response?.data?.message || err.message || '打包失败', data: null }));
}

export function ImportSkillFromBase64(arg1) {
  if (isWailsMode()) return window.go.main.App.ImportSkillFromBase64(arg1);
  // Web 模式：解压写入服务器 skills 目录（011 批次；返回桌面同款结果消息字符串，
  // skillPlaza 下载流程按 result.includes('成功') 判定）
  return apiService.client.post('/skills/filesystem/import', { contentBase64: arg1 }, { headers: getAuthHeaders() })
    .then(res => (res.data?.code === 0 ? res.data.message : (res.data?.message || '导入失败')))
    .catch(err => err.response?.data?.message || err.message || '导入失败');
}

// [011] 文件系统技能管理（对齐桌面 Enable/Disable/DeleteFilesystemSkill/UpdateFilesystemSkillDescription）。
// 返回桌面同款结果消息字符串；AdminRequired（Web 端写操作仅管理员）。
export function EnableFilesystemSkill(dirName) {
  if (isWailsMode()) return window.go.main.App.EnableFilesystemSkill(dirName);
  return apiService.client.post(`/skills/filesystem/${encodeURIComponent(dirName)}/enable`, {}, { headers: getAuthHeaders() })
    .then(res => (res.data?.code === 0 ? res.data.message : Promise.reject(new Error(res.data?.message || '启用失败'))))
    .catch(err => { throw new Error(err.response?.data?.message || err.message || '启用失败'); });
}

export function DisableFilesystemSkill(dirName) {
  if (isWailsMode()) return window.go.main.App.DisableFilesystemSkill(dirName);
  return apiService.client.post(`/skills/filesystem/${encodeURIComponent(dirName)}/disable`, {}, { headers: getAuthHeaders() })
    .then(res => (res.data?.code === 0 ? res.data.message : Promise.reject(new Error(res.data?.message || '停用失败'))))
    .catch(err => { throw new Error(err.response?.data?.message || err.message || '停用失败'); });
}

export function DeleteFilesystemSkill(dirName) {
  if (isWailsMode()) return window.go.main.App.DeleteFilesystemSkill(dirName);
  return apiService.client.delete(`/skills/filesystem/${encodeURIComponent(dirName)}`, { headers: getAuthHeaders() })
    .then(res => (res.data?.code === 0 ? res.data.message : Promise.reject(new Error(res.data?.message || '删除失败'))))
    .catch(err => { throw new Error(err.response?.data?.message || err.message || '删除失败'); });
}

export function UpdateFilesystemSkillDescription(dirName, description) {
  if (isWailsMode()) return window.go.main.App.UpdateFilesystemSkillDescription(dirName, description);
  return apiService.client.put(`/skills/filesystem/${encodeURIComponent(dirName)}/description`, { description }, { headers: getAuthHeaders() })
    .then(res => (res.data?.code === 0 ? res.data.message : Promise.reject(new Error(res.data?.message || '修改失败'))))
    .catch(err => { throw new Error(err.response?.data?.message || err.message || '修改失败'); });
}

// ========== 股指期货持仓 ==========

export function GetFuturesPositionTrend(arg1, arg2, arg3) {
  if (isWailsMode()) return window.go.main.App.GetFuturesPositionTrend(arg1, arg2, arg3);
  return apiService.client.get('/market/futures-position', {
    params: { variety: arg1, contract: arg2, days: arg3 },
    headers: getAuthHeaders()
  })
    .then(extractApiData)
    .catch(() => null);
}

// ==================== B-merge 上游新增方法桥接桩 ====================

// [004 批2 解桩 / 007 补 source] ClearSignalRecords 清空当前用户的信号流水（服务端按 user_id 过滤）。
// source（crypto/stock/空=全部）：007 同步后股票/OKX 两套监控各自的「清空」只清自己视角的流水。
export function ClearSignalRecords(source, env) {
  if (isWailsMode()) return window.go.main.App.ClearSignalRecords(source || '', env || '');
  return apiService.client.delete('/signals/records', {
    params: { source: source || '', env: env || '' },
    headers: getAuthHeaders()
  })
    .then(extractApiData)
    .then(() => '');
}

// [B-merge 桥接] CreatePromptBacktestTask: Web 端点已接入（/api/v1）。
export function CreatePromptBacktestTask(params) {
  if (isWailsMode()) return window.go.main.App.CreatePromptBacktestTask(params);
  return apiService.client.post('/agent/prompt-backtest/tasks', params, { headers: getAuthHeaders() })
    .then(res => res.data?.data ?? null)
    .catch(err => {
      const msg = err.response?.data?.message || err.message;
      console.warn('CreatePromptBacktestTask web fallback failed:', msg);
      throw msg;
    });
}

// [B-merge 桥接] DeleteDailyReview: Web 端点已接入（/api/v1）。
export function DeleteDailyReview(id) {
  if (isWailsMode()) return window.go.main.App.DeleteDailyReview(id);
  return apiService.client.post('/agent/daily-review/delete', { id: id }, { headers: getAuthHeaders() })
    .then(res => res.data?.message || '')
    .catch(err => {
      const msg = err.response?.data?.message || err.message;
      console.warn('DeleteDailyReview web fallback failed:', msg);
      return '删除失败：' + msg;
    });
}

// [B-merge 桥接] DeleteMorningStrategy: Web 端点已接入（/api/v1）。
export function DeleteMorningStrategy(id) {
  if (isWailsMode()) return window.go.main.App.DeleteMorningStrategy(id);
  return apiService.client.post('/agent/morning-strategy/delete', { id: id }, { headers: getAuthHeaders() })
    .then(res => res.data?.message || '')
    .catch(err => {
      const msg = err.response?.data?.message || err.message;
      console.warn('DeleteMorningStrategy web fallback failed:', msg);
      return '删除失败：' + msg;
    });
}

// [B-merge 桥接] DeletePromptBacktestTask: Web 端点已接入（/api/v1）。
export function DeletePromptBacktestTask(taskId) {
  if (isWailsMode()) return window.go.main.App.DeletePromptBacktestTask(taskId);
  return apiService.client.post('/agent/prompt-backtest/tasks/' + taskId + '/delete', {}, { headers: getAuthHeaders() })
    .then(res => null)
    .catch(err => {
      const msg = err.response?.data?.message || err.message;
      console.warn('DeletePromptBacktestTask web fallback failed:', msg);
      throw msg;
    });
}

// [B-merge 桥接] GenerateDailyReviewNow: Web 端点已接入（/api/v1）。
export function GenerateDailyReviewNow(date, aiConfigId, sysPromptId, agentMode) {
  if (isWailsMode()) return window.go.main.App.GenerateDailyReviewNow(date, aiConfigId, sysPromptId, agentMode);
  return apiService.client.post('/agent/daily-review/generate', { date: date, aiConfigId: toIntOrZero(aiConfigId), sysPromptId: sysPromptId, agentMode: agentMode }, { headers: getAuthHeaders() })
    .then(res => res.data?.message || '')
    .catch(err => {
      const msg = err.response?.data?.message || err.message;
      console.warn('GenerateDailyReviewNow web fallback failed:', msg);
      return '生成失败：' + msg;
    });
}

// [B-merge 桥接] GenerateMorningStrategyNow: Web 端点已接入（/api/v1）。
export function GenerateMorningStrategyNow(date, aiConfigId, sysPromptId, agentMode) {
  if (isWailsMode()) return window.go.main.App.GenerateMorningStrategyNow(date, aiConfigId, sysPromptId, agentMode);
  return apiService.client.post('/agent/morning-strategy/generate', { date: date, aiConfigId: toIntOrZero(aiConfigId), sysPromptId: sysPromptId, agentMode: agentMode }, { headers: getAuthHeaders() })
    .then(res => res.data?.message || '')
    .catch(err => {
      const msg = err.response?.data?.message || err.message;
      console.warn('GenerateMorningStrategyNow web fallback failed:', msg);
      return '生成失败：' + msg;
    });
}

// [B-merge 桥接] GetAiRecommendStocksTodayStats: Web 端点已接入（/api/v1/ai/recommend-stocks/today-stats，按登录用户隔离）。
export function GetAiRecommendStocksTodayStats(arg1, arg2) {
  if (isWailsMode()) return window.go.main.App.GetAiRecommendStocksTodayStats(arg1, arg2);
  return apiService.client.get('/ai/recommend-stocks/today-stats', { params: { date: arg1 || '', days: arg2 || 1 }, headers: getAuthHeaders() })
    .then(extractApiData);
}

// [B-merge 桥接] GetAllDeptPolicyNews: Web 端点已接入（/api/v1）。
export function GetAllDeptPolicyNews(limit) {
  if (isWailsMode()) return window.go.main.App.GetAllDeptPolicyNews(limit);
  return apiService.client.get('/news/policy/all', { params: { limit: limit }, headers: getAuthHeaders() })
    .then(extractApiData)
    .catch(err => {
      console.warn('GetAllDeptPolicyNews web fallback failed:', err.message);
      return [];
    });
}

// [B-merge 桥接] GetBKConstituentStocks: Web 端点已接入（/api/v1）。
export function GetBKConstituentStocks(bkCode) {
  if (isWailsMode()) return window.go.main.App.GetBKConstituentStocks(bkCode);
  return apiService.client.get('/market/bk-constituents', { params: { bkCode: bkCode }, headers: getAuthHeaders() })
    .then(extractApiData)
    .catch(err => {
      console.warn('GetBKConstituentStocks web fallback failed:', err.message);
      return [];
    });
}

// [B-merge 桥接] GetDailyReviewByDate: Web 端点已接入（/api/v1）。
export function GetDailyReviewByDate(date) {
  if (isWailsMode()) return window.go.main.App.GetDailyReviewByDate(date);
  return apiService.client.get('/agent/daily-review', { params: { date: date }, headers: getAuthHeaders() })
    .then(res => res.data?.data ?? null)
    .catch(err => {
      console.warn('GetDailyReviewByDate web fallback failed:', err.message);
      return null;
    });
}

// [B-merge 桥接] GetDailyReviewList: Web 端点已接入（/api/v1）。
export function GetDailyReviewList(page, pageSize) {
  if (isWailsMode()) return window.go.main.App.GetDailyReviewList(page, pageSize);
  return apiService.client.get('/agent/daily-reviews', { params: { page: page, pageSize: pageSize }, headers: getAuthHeaders() })
    .then(res => res.data?.data ?? null)
    .catch(err => {
      console.warn('GetDailyReviewList web fallback failed:', err.message);
      return null;
    });
}

// [B-merge 桥接] GetGovDepartments: Web 端点已接入（/api/v1）。
export function GetGovDepartments() {
  if (isWailsMode()) return window.go.main.App.GetGovDepartments();
  return apiService.client.get('/news/policy/departments', { params: {}, headers: getAuthHeaders() })
    .then(extractApiData)
    .catch(err => {
      console.warn('GetGovDepartments web fallback failed:', err.message);
      return [];
    });
}

// [B-merge 桥接] GetHotMoneySeats: Web 端点已接入（/api/v1）。
export function GetHotMoneySeats() {
  if (isWailsMode()) return window.go.main.App.GetHotMoneySeats();
  return apiService.client.get('/settings/hot-money-seats', { params: {}, headers: getAuthHeaders() })
    .then(extractApiData)
    .catch(err => {
      console.warn('GetHotMoneySeats web fallback failed:', err.message);
      return null;
    });
}

// [B-merge 桥接] GetKeyDepartments: Web 端点已接入（/api/v1）。
export function GetKeyDepartments() {
  if (isWailsMode()) return window.go.main.App.GetKeyDepartments();
  return apiService.client.get('/news/policy/key-departments', { params: {}, headers: getAuthHeaders() })
    .then(extractApiData)
    .catch(err => {
      console.warn('GetKeyDepartments web fallback failed:', err.message);
      return [];
    });
}

// [B-merge 桥接] GetLhbDailySummary: Web 端点已接入（/api/v1）。
export function GetLhbDailySummary(date) {
  if (isWailsMode()) return window.go.main.App.GetLhbDailySummary(date);
  return apiService.client.get('/market/lhb-daily-summary', { params: { date: date }, headers: getAuthHeaders() })
    .then(extractApiData)
    .catch(err => {
      console.warn('GetLhbDailySummary web fallback failed:', err.message);
      return null;
    });
}

// [B-merge 桥接] GetMorningStrategyByDate: Web 端点已接入（/api/v1）。
export function GetMorningStrategyByDate(date) {
  if (isWailsMode()) return window.go.main.App.GetMorningStrategyByDate(date);
  return apiService.client.get('/agent/morning-strategy', { params: { date: date }, headers: getAuthHeaders() })
    .then(res => res.data?.data ?? null)
    .catch(err => {
      console.warn('GetMorningStrategyByDate web fallback failed:', err.message);
      return null;
    });
}

// [B-merge 桥接] GetMorningStrategyList: Web 端点已接入（/api/v1）。
export function GetMorningStrategyList(page, pageSize) {
  if (isWailsMode()) return window.go.main.App.GetMorningStrategyList(page, pageSize);
  return apiService.client.get('/agent/morning-strategies', { params: { page: page, pageSize: pageSize }, headers: getAuthHeaders() })
    .then(res => res.data?.data ?? null)
    .catch(err => {
      console.warn('GetMorningStrategyList web fallback failed:', err.message);
      return null;
    });
}

// [B-merge 桥接] GetPolicyNews: Web 端点已接入（/api/v1）。
export function GetPolicyNews(department, limit) {
  if (isWailsMode()) return window.go.main.App.GetPolicyNews(department, limit);
  return apiService.client.get('/news/policy', { params: { department: department, limit: limit }, headers: getAuthHeaders() })
    .then(extractApiData)
    .catch(err => {
      console.warn('GetPolicyNews web fallback failed:', err.message);
      return [];
    });
}

// [B-merge 桥接] GetProfileLearnAiConfigId: Web 端点已接入（/api/v1）。
export function GetProfileLearnAiConfigId() {
  if (isWailsMode()) return window.go.main.App.GetProfileLearnAiConfigId();
  return apiService.client.get('/user-profile/learn-ai-config', { headers: getAuthHeaders() })
    .then(res => res.data?.data ?? 0)
    .catch(err => {
      console.warn('GetProfileLearnAiConfigId web fallback failed:', err.message);
      return 0;
    });
}

// [B-merge 桥接] GetPromptBacktestPicks: Web 端点已接入（/api/v1）。
export function GetPromptBacktestPicks(taskId, templateId, page, pageSize) {
  if (isWailsMode()) return window.go.main.App.GetPromptBacktestPicks(taskId, templateId, page, pageSize);
  return apiService.client.get('/agent/prompt-backtest/picks', { params: { taskId: taskId, templateId: templateId, page: page, pageSize: pageSize }, headers: getAuthHeaders() })
    .then(res => res.data?.data ?? null)
    .catch(err => {
      console.warn('GetPromptBacktestPicks web fallback failed:', err.message);
      return null;
    });
}

// [B-merge 桥接] GetPromptBacktestTaskDetail: Web 端点已接入（/api/v1）。
export function GetPromptBacktestTaskDetail(taskId) {
  if (isWailsMode()) return window.go.main.App.GetPromptBacktestTaskDetail(taskId);
  return apiService.client.get('/agent/prompt-backtest/tasks/' + taskId, { params: {}, headers: getAuthHeaders() })
    .then(res => res.data?.data ?? null)
    .catch(err => {
      console.warn('GetPromptBacktestTaskDetail web fallback failed:', err.message);
      return null;
    });
}

// [B-merge 桥接] GetPromptBacktestTaskList: Web 端点已接入（/api/v1）。
export function GetPromptBacktestTaskList() {
  if (isWailsMode()) return window.go.main.App.GetPromptBacktestTaskList();
  return apiService.client.get('/agent/prompt-backtest/tasks', { params: {}, headers: getAuthHeaders() })
    .then(res => res.data?.data ?? [])
    .catch(err => {
      console.warn('GetPromptBacktestTaskList web fallback failed:', err.message);
      return [];
    });
}

// [B-merge 桥接] GetPromptTemplateBacktestDetail: Web 端点已接入（/api/v1）。
export function GetPromptTemplateBacktestDetail(templateId, periodDays) {
  if (isWailsMode()) return window.go.main.App.GetPromptTemplateBacktestDetail(templateId, periodDays);
  return apiService.client.get('/agent/backtest/template-detail', { params: { templateId: templateId, periodDays: periodDays }, headers: getAuthHeaders() })
    .then(res => res.data?.data ?? null)
    .catch(err => {
      console.warn('GetPromptTemplateBacktestDetail web fallback failed:', err.message);
      return null;
    });
}

// [019] 用户隔离变体：仅统计当前用户回测数据（替代无过滤 TemplateBacktestStats，018 §1.2 #7）。
export function GetPromptTemplateBacktestStats(arg1) {
  if (isWailsMode()) return window.go.main.App.GetPromptTemplateBacktestStats(arg1);
  return apiService.client.get('/agent/prompt-backtest/stats', { params: { periodDays: arg1 || 0 }, headers: getAuthHeaders() })
    .then(extractApiData)
    .catch(err => wiringFail('GetPromptTemplateBacktestStats', [], err));
}

// [B-merge 桥接] GetRecommendBacktestStats: Web 端点已接入（/api/v1）。
export function GetRecommendBacktestStats(periodDays) {
  if (isWailsMode()) return window.go.main.App.GetRecommendBacktestStats(periodDays);
  return apiService.client.get('/agent/backtest/stats', { params: { periodDays: periodDays }, headers: getAuthHeaders() })
    .then(res => res.data?.data ?? null)
    .catch(err => {
      console.warn('GetRecommendBacktestStats web fallback failed:', err.message);
      return null;
    });
}

// [004 批2 解桩] SaveSignalRecords 信号流水批量落库。
// 桌面返回空串=成功、否则为错误信息；Web 侧 HTTP 失败走 reject（引擎 catch 会记 lastError）。
export function SaveSignalRecords(arg1) {
  if (isWailsMode()) return window.go.main.App.SaveSignalRecords(arg1);
  return apiService.client.post('/signals/records', arg1, { headers: getAuthHeaders() })
    .then(extractApiData)
    .then(() => '');
}

// [004 批2 解桩] GetSignalRecordPage 信号流水分页查询。
// 错误路径与桌面一致：返回空页而非 reject，避免面板把瞬时失败渲染成报错。
export function GetSignalRecordPage(arg1) {
  if (isWailsMode()) return window.go.main.App.GetSignalRecordPage(arg1);
  return apiService.client.get('/signals/records', { params: arg1, headers: getAuthHeaders() })
    .then(extractApiData)
    .catch(() => ({ list: [], total: 0, page: 1, pageSize: 20, totalPages: 1 }));
}

// [004 批2 解桩] GetSignalStats 信号收益统计（整体 + 按股票）。
export function GetSignalStats(arg1) {
  if (isWailsMode()) return window.go.main.App.GetSignalStats(arg1);
  return apiService.client.get('/signals/stats', { params: arg1, headers: getAuthHeaders() })
    .then(extractApiData)
    .catch(() => ({ overall: {}, stocks: [] }));
}

// ==================== 007 同步新增桥接（信号 v2 / OKX / 助手会话） ====================

// [007] GetSignalScanInterval 信号扫描节拍间隔（秒）：前端启动时迁移旧版设置并按三套监控
// 各自扫描周期的最小值回写。桌面走 Wails 绑定；Web 走 REST，SSE 总线由服务端按该值节拍。
export function GetSignalScanInterval() {
  if (isWailsMode()) return window.go.main.App.GetSignalScanInterval();
  return apiService.client.get('/signals/scan-interval', { headers: getAuthHeaders() })
    .then(extractApiData)
    .catch(() => 60);
}

// [007] SetSignalScanInterval 设置扫描间隔（30~600 秒）：落库、热更新服务端节拍并经 SSE
// 通知在线前端重排兜底定时器（等价桌面 signalScanIntervalChanged 事件）。返回空串=成功。
export function SetSignalScanInterval(sec) {
  if (isWailsMode()) return window.go.main.App.SetSignalScanInterval(sec);
  return apiService.client.put('/signals/scan-interval', null, {
    params: { sec },
    headers: getAuthHeaders()
  })
    .then(extractApiData)
    .then(() => '')
    .catch(err => err.response?.data?.message || err.message || '设置失败');
}

// [007] GetSignalTradePage OKX 信号自动交易流水分页（面板「模拟交易」页签）。
export function GetSignalTradePage(arg1) {
  if (isWailsMode()) return window.go.main.App.GetSignalTradePage(arg1);
  return apiService.client.get('/signals/trades', { params: arg1, headers: getAuthHeaders() })
    .then(extractApiData)
    .catch(() => ({ list: [], total: 0, page: 1, pageSize: 20, totalPages: 1 }));
}

// [007] ClearSignalTradeRecords 清空 OKX 信号自动交易流水；env 为「模拟盘」/「实盘」时只清该环境。
export function ClearSignalTradeRecords(env) {
  if (isWailsMode()) return window.go.main.App.ClearSignalTradeRecords(env || '');
  return apiService.client.delete('/signals/trades', {
    params: env ? { env } : {},
    headers: getAuthHeaders()
  })
    .then(extractApiData)
    .then(() => '');
}

// [010] StartMarketSignalScan 启动全市场信号扫描；进度/命中经 SSE 事件推送（marketSignalScanProgress/Hit）。
export function StartMarketSignalScan(req) {
  if (isWailsMode()) return window.go.main.App.StartMarketSignalScan(req);
  return apiService.client.post('/signals/market-scan/start', req || {}, { headers: getAuthHeaders() })
    .then(extractApiData)
    .then(() => '')
    .catch(err => { throw new Error(err.response?.data?.message || err.message || '启动扫描失败'); });
}

// [010] StopMarketSignalScan 停止全市场信号扫描（异步生效）。
export function StopMarketSignalScan() {
  if (isWailsMode()) return window.go.main.App.StopMarketSignalScan();
  return apiService.client.post('/signals/market-scan/stop', {}, { headers: getAuthHeaders() })
    .then(extractApiData)
    .then(() => '');
}

// [010] GetMarketSignalScanStatus 查询全市场扫描进度快照。
export function GetMarketSignalScanStatus() {
  if (isWailsMode()) return window.go.main.App.GetMarketSignalScanStatus();
  return apiService.client.get('/signals/market-scan/status', { headers: getAuthHeaders() })
    .then(extractApiData)
    .catch(() => ({ running: false }));
}

// [016 方案 C] GetMarketSignalScanHits 拉取最近一轮扫描的命中结果快照（服务端进程内环形缓冲，
// 不落库），供面板重新挂载/页面刷新后重建结果列表。失败一律降级空快照，不破坏同页其它模块。
// 桌面根包在 010 批次未绑定 App.GetMarketSignalScanHits，故 Wails 分支安全降级。
export function GetMarketSignalScanHits() {
  const empty = { batchId: '', startedAt: 0, hits: [], truncated: false, total: 0 };
  if (isWailsMode()) {
    const fn = window.go?.main?.App?.GetMarketSignalScanHits;
    return fn ? fn() : Promise.resolve(empty);
  }
  return apiService.client.get('/signals/market-scan/hits', { headers: getAuthHeaders() })
    .then(extractApiData)
    .then(res => (res && Array.isArray(res.hits) ? res : empty))
    .catch(() => empty);
}

// [017] MASS 全市场预警扫描（上游 3aa0c20）：进度/命中经 SSE 事件
// massZoneScanProgress / massZoneScanHit 推送，与 010 的 market-scan 同款三层接线。
// 写操作端点仅 globalAdmin；status 为 protected 只读。桌面根包在 010 批次未绑定
// 这些 App 方法，故 Wails 分支用可选链安全降级，避免 Web 移植影响桌面构建。
export function StartMassZoneScan(req) {
  if (isWailsMode()) {
    const fn = window.go?.main?.App?.StartMassZoneScan;
    return fn ? fn(req) : Promise.reject(new Error('当前桌面端未启用 MASS 预警扫描'));
  }
  return apiService.client.post('/signals/mass/zone-scan/start', req || {}, { headers: getAuthHeaders() })
    .then(extractApiData)
    .then(() => '')
    .catch(err => { throw new Error(err.response?.data?.message || err.message || '启动 MASS 扫描失败'); });
}

export function StopMassZoneScan() {
  if (isWailsMode()) {
    const fn = window.go?.main?.App?.StopMassZoneScan;
    return fn ? fn() : Promise.resolve('');
  }
  return apiService.client.post('/signals/mass/zone-scan/stop', {}, { headers: getAuthHeaders() })
    .then(extractApiData)
    .then(() => '');
}

export function GetMassZoneScanStatus() {
  if (isWailsMode()) {
    const fn = window.go?.main?.App?.GetMassZoneScanStatus;
    return fn ? fn() : Promise.resolve({ running: false });
  }
  return apiService.client.get('/signals/mass/zone-scan/status', { headers: getAuthHeaders() })
    .then(extractApiData)
    .catch(() => ({ running: false }));
}

// [017] MASS 反转策略全市场回测：进度/入场事件/统计结果经 SSE 事件
// massBacktestProgress / massBacktestEvent / massBacktestResult 推送。
export function StartMassBacktest(req) {
  if (isWailsMode()) {
    const fn = window.go?.main?.App?.StartMassBacktest;
    return fn ? fn(req) : Promise.reject(new Error('当前桌面端未启用 MASS 策略回测'));
  }
  return apiService.client.post('/signals/mass/backtest/start', req || {}, { headers: getAuthHeaders() })
    .then(extractApiData)
    .then(() => '')
    .catch(err => { throw new Error(err.response?.data?.message || err.message || '启动 MASS 回测失败'); });
}

export function StopMassBacktest() {
  if (isWailsMode()) {
    const fn = window.go?.main?.App?.StopMassBacktest;
    return fn ? fn() : Promise.resolve('');
  }
  return apiService.client.post('/signals/mass/backtest/stop', {}, { headers: getAuthHeaders() })
    .then(extractApiData)
    .then(() => '');
}

export function GetMassBacktestStatus() {
  if (isWailsMode()) {
    const fn = window.go?.main?.App?.GetMassBacktestStatus;
    return fn ? fn() : Promise.resolve({ running: false });
  }
  return apiService.client.get('/signals/mass/backtest/status', { headers: getAuthHeaders() })
    .then(extractApiData)
    .catch(() => ({ running: false }));
}

// [048] 上游新增：WaveTrend(10,21,4) 极值全市场扫描。进度/命中经 SSE 事件
// waveTrendScanProgress / waveTrendScanHit 推送（与 MASS 扫描同一套广播通道）。
export function StartWaveTrendScan(req) {
  if (isWailsMode()) {
    const fn = window.go?.main?.App?.StartWaveTrendScan;
    return fn ? fn(req) : Promise.reject(new Error('当前桌面端未启用 WaveTrend 极值扫描'));
  }
  return apiService.client.post('/signals/wave-trend/scan/start', req || {}, { headers: getAuthHeaders() })
    .then(extractApiData)
    .then(() => '')
    .catch(err => { throw new Error(err.response?.data?.message || err.message || '启动 WaveTrend 扫描失败'); });
}

export function StopWaveTrendScan() {
  if (isWailsMode()) {
    const fn = window.go?.main?.App?.StopWaveTrendScan;
    return fn ? fn() : Promise.resolve('');
  }
  return apiService.client.post('/signals/wave-trend/scan/stop', {}, { headers: getAuthHeaders() })
    .then(extractApiData)
    .then(() => '');
}

export function GetWaveTrendScanStatus() {
  if (isWailsMode()) {
    const fn = window.go?.main?.App?.GetWaveTrendScanStatus;
    return fn ? fn() : Promise.resolve({ running: false });
  }
  return apiService.client.get('/signals/wave-trend/scan/status', { headers: getAuthHeaders() })
    .then(extractApiData)
    .catch(() => ({ running: false }));
}

// [010] GetStocksRealtimeQuotes 批量取标的最新价/昨收/涨跌幅（查不到的代码不出现在结果里）。
export function GetStocksRealtimeQuotes(stockCodes) {
  if (isWailsMode()) return window.go.main.App.GetStocksRealtimeQuotes(stockCodes);
  const codes = (stockCodes || []).join(',');
  if (!codes) return Promise.resolve([]);
  return apiService.client.get('/stocks/realtime-quotes', { params: { codes }, headers: getAuthHeaders() })
    .then(extractApiData)
    .catch(() => []);
}

// [007] RenameAiAssistantSession 设置会话自定义标题；空标题回退正文派生标题。
export function RenameAiAssistantSession(sessionId, title) {
  if (isWailsMode()) return window.go.main.App.RenameAiAssistantSession(sessionId, title);
  return apiService.client.put('/ai/assistant/session/rename', { sessionId, title }, { headers: getAuthHeaders() })
    .then(res => res.data?.message || '重命名成功')
    .catch(err => {
      const msg = err.response?.data?.message || err.message || '重命名失败';
      throw new Error(msg);
    });
}

// [007] SetAiAssistantSessionPinned 设置会话置顶标记；置顶会话在列表中排在最前。
export function SetAiAssistantSessionPinned(sessionId, pinned) {
  if (isWailsMode()) return window.go.main.App.SetAiAssistantSessionPinned(sessionId, pinned);
  return apiService.client.put('/ai/assistant/session/pinned', { sessionId, pinned }, { headers: getAuthHeaders() })
    .then(res => res.data?.message || '设置成功')
    .catch(err => {
      const msg = err.response?.data?.message || err.message || '设置失败';
      throw new Error(msg);
    });
}

// [007] AbortSummaryStockNewsByEvent 仅中断指定事件名（页面入口）的总结流；
// 多入口并行时互不影响（市场总结与悬浮助手各用各的事件名）。Web 端 SSE 按 key 中断。
export function AbortSummaryStockNewsByEvent(eventName) {
  if (isWailsMode()) return window.go.main.App.AbortSummaryStockNewsByEvent(eventName);
  abortSSEByKey(`SummaryStockNews_${eventName || 'summaryStockNews'}`);
  return Promise.resolve();
}

// [007] AbortChatWithAgentBySession 中断指定会话进行中的 Agent 运行。
// 043 T08：SSE key 改为按 sessionId 派生（与 ChatWithAgent 对称），实现真正的按会话中止；
// 服务端 ctx 随断连取消。无 sessionId 时回落旧固定 key。
export function AbortChatWithAgentBySession(sessionId) {
  if (isWailsMode()) return window.go.main.App.AbortChatWithAgentBySession(sessionId);
  abortSSEByKey(sessionId ? `ChatWithAgent:${sessionId}` : 'ChatWithAgent');
  return Promise.resolve();
}

// [007] SendDesktopNotification 系统桌面通知。Web 模式服务端无法弹系统通知，
// 用浏览器 Notification API 承担（等价 NotifySignal 的 app 渠道做法）。
export function SendDesktopNotification(title, content) {
  if (isWailsMode()) return window.go.main.App.SendDesktopNotification(title, content);
  try {
    if (typeof Notification === 'undefined') return Promise.resolve(false);
    const show = () => {
      try { new Notification(title || 'go-stock', { body: content || '' }); } catch { /* 参数非法忽略 */ }
    };
    if (Notification.permission === 'granted') {
      show();
      return Promise.resolve(true);
    }
    if (Notification.permission !== 'denied') {
      return Notification.requestPermission().then(p => {
        if (p === 'granted') { show(); return true; }
        return false;
      }).catch(() => false);
    }
    return Promise.resolve(false);
  } catch {
    return Promise.resolve(false);
  }
}

// [B-merge 桥接] GetStoredPolicyNews: Web 端点已接入（/api/v1）。
export function GetStoredPolicyNews(department, keyword, page, pageSize) {
  if (isWailsMode()) return window.go.main.App.GetStoredPolicyNews(department, keyword, page, pageSize);
  return apiService.client.get('/news/policy/stored', { params: { department: department, keyword: keyword, page: page, pageSize: pageSize }, headers: getAuthHeaders() })
    .then(extractApiData)
    .catch(err => {
      console.warn('GetStoredPolicyNews web fallback failed:', err.message);
      return [];
    });
}

// [B-merge 桥接] ListRecommendBacktest: Web 端点已接入（/api/v1）。
export function ListRecommendBacktest(page, pageSize, periodDays) {
  if (isWailsMode()) return window.go.main.App.ListRecommendBacktest(page, pageSize, periodDays);
  return apiService.client.get('/agent/backtest', { params: { page: page, pageSize: pageSize, periodDays: periodDays }, headers: getAuthHeaders() })
    .then(res => res.data?.data ?? null)
    .catch(err => {
      console.warn('ListRecommendBacktest web fallback failed:', err.message);
      return null;
    });
}

// [B-merge 桥接] ListRecommendBacktestByPrompt: Web 端点已接入（/api/v1）。
export function ListRecommendBacktestByPrompt(page, pageSize, prompt, promptType, periodDays) {
  if (isWailsMode()) return window.go.main.App.ListRecommendBacktestByPrompt(page, pageSize, prompt, promptType, periodDays);
  return apiService.client.get('/agent/backtest/by-prompt', { params: { page: page, pageSize: pageSize, prompt: prompt, promptType: promptType, periodDays: periodDays }, headers: getAuthHeaders() })
    .then(res => res.data?.data ?? null)
    .catch(err => {
      console.warn('ListRecommendBacktestByPrompt web fallback failed:', err.message);
      return null;
    });
}

// [B-merge 桥接] ListRecommendBacktestBySkill: Web 端点已接入（/api/v1）。
export function ListRecommendBacktestBySkill(page, pageSize, skillId, periodDays) {
  if (isWailsMode()) return window.go.main.App.ListRecommendBacktestBySkill(page, pageSize, skillId, periodDays);
  return apiService.client.get('/agent/backtest/by-skill', { params: { page: page, pageSize: pageSize, skillId: skillId, periodDays: periodDays }, headers: getAuthHeaders() })
    .then(res => res.data?.data ?? null)
    .catch(err => {
      console.warn('ListRecommendBacktestBySkill web fallback failed:', err.message);
      return null;
    });
}

// [B-merge 桥接] ListRecommendBacktestByTemplate: Web 端点已接入（/api/v1）。
export function ListRecommendBacktestByTemplate(page, pageSize, templateId, periodDays) {
  if (isWailsMode()) return window.go.main.App.ListRecommendBacktestByTemplate(page, pageSize, templateId, periodDays);
  return apiService.client.get('/agent/backtest/by-template', { params: { page: page, pageSize: pageSize, templateId: templateId, periodDays: periodDays }, headers: getAuthHeaders() })
    .then(res => res.data?.data ?? null)
    .catch(err => {
      console.warn('ListRecommendBacktestByTemplate web fallback failed:', err.message);
      return null;
    });
}

// [004 批4 解桩] NotifySignal 信号提醒推送出口（title, content(markdown), plain, channels）。
// Web 通道拆分：app 渠道 → 浏览器 Notification API（权限请求 + 降级静默）；
// feishu/dingding → 服务端 POST /signals/notify 转发（全局配置，与桌面同源）。
// 提示音/语音是纯前端（alertSound.ts），引擎侧已处理，这里不涉及。
export function NotifySignal(arg1, arg2, arg3, arg4) {
  if (isWailsMode()) return window.go.main.App.NotifySignal(arg1, arg2, arg3, arg4);
  const channels = Array.isArray(arg4) ? arg4 : [];
  if (channels.includes('app') && typeof Notification !== 'undefined') {
    const show = () => {
      try { new Notification(arg1, { body: arg3 || arg2 || '' }); } catch { /* 非法参数忽略 */ }
    };
    if (Notification.permission === 'granted') {
      show();
    } else if (Notification.permission === 'default') {
      // 授权被拒后降级为仅提示音+横幅，不打断信号流程
      Notification.requestPermission().then((p) => { if (p === 'granted') show(); }).catch(() => {});
    }
  }
  return apiService.client.post('/signals/notify', { title: arg1, content: arg2, plain: arg3, channels }, { headers: getAuthHeaders() })
    .then(extractApiData)
    .then((d) => d?.message || 'ok')
    .catch((e) => {
      console.warn('[NotifySignal] push failed:', e);
      return 'notify error';
    });
}

// [B-merge 桥接] RefreshHotMoneySeats: Web 端点已接入（/api/v1）。
export function RefreshHotMoneySeats(url) {
  if (isWailsMode()) return window.go.main.App.RefreshHotMoneySeats(url);
  return apiService.client.post('/settings/hot-money-seats/refresh', { url: url }, { headers: getAuthHeaders() })
    .then(res => null)
    .catch(err => {
      const msg = err.response?.data?.message || err.message;
      console.warn('RefreshHotMoneySeats web fallback failed:', msg);
      throw msg;
    });
}

// [B-merge 桥接] ResetHotMoneySeats: Web 端点已接入（/api/v1）。
export function ResetHotMoneySeats() {
  if (isWailsMode()) return window.go.main.App.ResetHotMoneySeats();
  return apiService.client.post('/settings/hot-money-seats/reset', {}, { headers: getAuthHeaders() })
    .then(res => null)
    .catch(err => {
      const msg = err.response?.data?.message || err.message;
      console.warn('ResetHotMoneySeats web fallback failed:', msg);
      throw msg;
    });
}

// [B-merge 桥接] RunRecommendBacktest: Web 端点已接入（/api/v1）。
export function RunRecommendBacktest(periodDays) {
  if (isWailsMode()) return window.go.main.App.RunRecommendBacktest(periodDays);
  return apiService.client.post('/agent/backtest/run', { periodDays: periodDays }, { headers: getAuthHeaders() })
    .then(res => res.data?.message || '')
    .catch(err => {
      const msg = err.response?.data?.message || err.message;
      console.warn('RunRecommendBacktest web fallback failed:', msg);
      return msg;
    });
}

// [B-merge 桥接] SaveHotMoneySeats: Web 端点已接入（/api/v1）。
export function SaveHotMoneySeats(f) {
  if (isWailsMode()) return window.go.main.App.SaveHotMoneySeats(f);
  return apiService.client.post('/settings/hot-money-seats', f, { headers: getAuthHeaders() })
    .then(res => null)
    .catch(err => {
      const msg = err.response?.data?.message || err.message;
      console.warn('SaveHotMoneySeats web fallback failed:', msg);
      throw msg;
    });
}

// [B-merge 桥接] SaveKeyDepartments: Web 端点已接入（/api/v1）。
export function SaveKeyDepartments(departments) {
  if (isWailsMode()) return window.go.main.App.SaveKeyDepartments(departments);
  return apiService.client.post('/news/policy/key-departments', { departments: departments }, { headers: getAuthHeaders() })
    .then(res => res.data?.message || '')
    .catch(err => {
      const msg = err.response?.data?.message || err.message;
      console.warn('SaveKeyDepartments web fallback failed:', msg);
      throw new Error(msg);
    });
}

// [004 批2 解桩] SaveSignalRecords 已在上方实现（/signals/records POST）。

// [B-merge 桥接] SetProfileLearnAiConfigId: Web 端点已接入（/api/v1）。
export function SetProfileLearnAiConfigId(aiConfigId) {
  if (isWailsMode()) return window.go.main.App.SetProfileLearnAiConfigId(aiConfigId);
  return apiService.client.post('/user-profile/learn-ai-config', { aiConfigId: toIntOrZero(aiConfigId) }, { headers: getAuthHeaders() })
    .then(() => null)
    .catch(err => {
      const msg = err.response?.data?.message || err.message;
      console.warn('SetProfileLearnAiConfigId web fallback failed:', msg);
      throw msg;
    });
}

// [B-merge 桥接] StartMCPOAuth: Web 端点已接入（/api/v1）。
export function StartMCPOAuth(id) {
  if (isWailsMode()) return window.go.main.App.StartMCPOAuth(id);
  return apiService.client.post('/mcp/servers/' + id + '/oauth', {}, { headers: getAuthHeaders() })
    .then(res => {
      const authUrl = res.data?.data?.authUrl;
      if (authUrl) window.open(authUrl, '_blank');
      return '已打开浏览器，请完成授权后回到 go-stock 点击「测试」验证连接';
    })
    .catch(err => {
      const msg = err.response?.data?.message || err.message;
      console.warn('StartMCPOAuth web fallback failed:', msg);
      return msg;
    });
}

// [B-merge 桥接] SubmitAgentFeedback: Web 端点已接入（/api/v1）。
export function SubmitAgentFeedback(fb) {
  if (isWailsMode()) return window.go.main.App.SubmitAgentFeedback(fb);
  return apiService.client.post('/user-profile/feedback', fb, { headers: getAuthHeaders() })
    .then(() => null)
    .catch(err => {
      const msg = err.response?.data?.message || err.message;
      console.warn('SubmitAgentFeedback web fallback failed:', msg);
      throw msg;
    });
}

// ============================================================================
// 005 批5a：合约行情桥接（币安 USDT-M 永续 / Bitget 美股永续）
//
// 桌面端走 app.go 的 Wails 绑定；Web 端改为 /api/v1/contracts/* HTTP 端点
// （internal/handlers/contract_handler.go）。刻意不写入 frontend/wailsjs/——
// 那是 Wails 自动生成物，跨版本 diff 巨大、冲突高发，本项目一律用本文件做回退映射。
//
// 后端响应统一 {code:0, message:"success", data:...}，此处剥壳后返回 data，
// 与桌面端绑定的返回类型保持一致，组件侧无需区分运行模式。
// ============================================================================

/** 剥 shell：取 data 字段；后端已按约定返回 {code,message,data} */
function unwrapContract(res) {
  return res?.data?.data
}

/** 合约代理由服务端统一持有（出网配置，非用户偏好），读写均走专用端点 */
export function GetContractProxy() {
  if (isWailsMode()) return window.go.main.App.GetConfig();
  return apiService.client.get('/contracts/proxy', { headers: getAuthHeaders() })
    .then(unwrapContract);
}

export function SetContractProxy(binanceProxy, bitgetProxy) {
  if (isWailsMode()) return window.go.main.App.GetConfig();
  return apiService.client.post('/contracts/proxy', { binanceProxy, bitgetProxy }, { headers: getAuthHeaders() })
    .then(unwrapContract);
}

export function GetBinanceFuturesSymbols() {
  if (isWailsMode()) return window.go.main.App.GetBinanceFuturesSymbols();
  return apiService.client.get('/contracts/binance/symbols', { headers: getAuthHeaders() })
    .then(unwrapContract);
}

export function GetBinanceFuturesTicker(symbols) {
  if (isWailsMode()) return window.go.main.App.GetBinanceFuturesTicker(symbols);
  return apiService.client.get('/contracts/binance/ticker', {
    headers: getAuthHeaders(),
    params: { symbols: symbols || '' },
  }).then(unwrapContract);
}

export function GetBinanceFuturesPremium() {
  if (isWailsMode()) return window.go.main.App.GetBinanceFuturesPremium();
  return apiService.client.get('/contracts/binance/premium', { headers: getAuthHeaders() })
    .then(unwrapContract);
}

export function GetBinanceFuturesDerivatives(symbol, period, limit) {
  if (isWailsMode()) return window.go.main.App.GetBinanceFuturesDerivatives(symbol, period, limit);
  return apiService.client.get('/contracts/binance/derivatives', {
    headers: getAuthHeaders(),
    params: { symbol, period: period || '1h', limit: limit || 120 },
  }).then(unwrapContract);
}

export function GetBinanceFundingRateHistory(symbol, limit) {
  if (isWailsMode()) return window.go.main.App.GetBinanceFundingRateHistory(symbol, limit);
  return apiService.client.get('/contracts/binance/funding-rate', {
    headers: getAuthHeaders(),
    params: { symbol, limit: limit || 100 },
  }).then(unwrapContract);
}

export function GetBitgetFuturesSymbols() {
  if (isWailsMode()) return window.go.main.App.GetBitgetFuturesSymbols();
  return apiService.client.get('/contracts/bitget/symbols', { headers: getAuthHeaders() })
    .then(unwrapContract);
}

export function GetBitgetFuturesTicker(symbols) {
  if (isWailsMode()) return window.go.main.App.GetBitgetFuturesTicker(symbols);
  return apiService.client.get('/contracts/bitget/ticker', {
    headers: getAuthHeaders(),
    params: { symbols: symbols || '' },
  }).then(unwrapContract);
}

// [048] 上游新增：OKX 永续衍生指标（资金费率历史 + 持仓量历史）
export function GetOKXDerivatives(symbol, period, limit) {
  if (isWailsMode()) return window.go.main.App.GetOKXDerivatives(symbol, period, limit);
  return apiService.client.get('/contracts/okx/derivatives', {
    headers: getAuthHeaders(),
    params: { symbol, period: period || '1h', limit: limit || 100 },
  }).then(unwrapContract);
}

export function GetBitgetFuturesDerivatives(symbol) {
  if (isWailsMode()) return window.go.main.App.GetBitgetFuturesDerivatives(symbol);
  return apiService.client.get('/contracts/bitget/derivatives', {
    headers: getAuthHeaders(),
    params: { symbol },
  }).then(unwrapContract);
}

export function GetBitgetFundingRateHistory(symbol, limit) {
  if (isWailsMode()) return window.go.main.App.GetBitgetFundingRateHistory(symbol, limit);
  return apiService.client.get('/contracts/bitget/funding-rate', {
    headers: getAuthHeaders(),
    params: { symbol, limit: limit || 100 },
  }).then(unwrapContract);
}

// [007] ExportSessionMarkdown 导出会话为 Markdown。桌面走系统保存对话框；
// Web 端服务端无法弹系统对话框，用浏览器 Blob 下载承担（语义一致：返回 Promise，
// '' = 成功，'cancelled' 保留给桌面语义）。
export function ExportSessionMarkdown(defaultName, content) {
  if (isWailsMode()) return window.go.main.App.ExportSessionMarkdown(defaultName, content);
  try {
    const blob = new Blob([content || ''], { type: 'text/markdown;charset=utf-8' });
    const url = URL.createObjectURL(blob);
    const a = document.createElement('a');
    a.href = url;
    a.download = (defaultName || 'AI对话') + '.md';
    a.click();
    URL.revokeObjectURL(url);
    a.remove();
    return Promise.resolve('');
  } catch (e) {
    return Promise.resolve('导出失败: ' + (e?.message || e));
  }
}

// ==================== 007 同步：OKX（欧易）交易桥接 ====================
// 与桌面 app_okx.go 的 Wails 绑定同语义；Web 走 /okx/* REST 端点。
// 查询失败返回空结构（面板渲染空态），交易失败把错误带进 result（前端弹提示）。

function okxBoolParam(simulated) {
  return simulated === false ? 'false' : 'true'; // 缺省按模拟盘语义（与桌面默认一致）
}

// GetOKXTradingOverview 合约行情总览（当前环境可交易品种 + 24h 行情）。
export function GetOKXTradingOverview() {
  if (isWailsMode()) return window.go.main.App.GetOKXTradingOverview();
  return apiService.client.get('/okx/trading-overview', {
    params: { simulated: 'true' },
    headers: getAuthHeaders(),
  }).then(extractApiData).catch(() => ({ instruments: [], tickers: [] }));
}

// GetOKXTradingOverviewEnv 按环境拉取可交易品种（simulated=true 模拟盘 / false 实盘）。
export function GetOKXTradingOverviewEnv(simulated) {
  if (isWailsMode()) return window.go.main.App.GetOKXTradingOverviewEnv(simulated);
  return apiService.client.get('/okx/trading-overview', {
    params: { simulated: okxBoolParam(simulated) },
    headers: getAuthHeaders(),
  }).then(extractApiData).catch(() => ({ instruments: [], tickers: [] }));
}

// SetOKXLeverageEnv 按环境设置合约杠杆（cross 全仓）；lever 取值 "1"~"125"。
export function SetOKXLeverageEnv(simulated, instId, lever) {
  if (isWailsMode()) return window.go.main.App.SetOKXLeverageEnv(simulated, instId, lever);
  return apiService.client.put('/okx/leverage', { simulated, instId, lever }, { headers: getAuthHeaders() })
    .then(extractApiData);
}

// GetOKXCandleList OKX 公共 K 线。
export function GetOKXCandleList(instId, bar, limit) {
  if (isWailsMode()) return window.go.main.App.GetOKXCandleList(instId, bar, limit);
  return apiService.client.get('/okx/candles', {
    params: { instId, bar, limit: limit || 500 },
    headers: getAuthHeaders(),
  }).then(extractApiData).catch(() => []);
}

// GetOKXInstTickers 按 instType 批量取行情。
export function GetOKXInstTickers(instType) {
  if (isWailsMode()) return window.go.main.App.GetOKXInstTickers(instType);
  return apiService.client.get('/okx/tickers', {
    params: { instType },
    headers: getAuthHeaders(),
  }).then(extractApiData).catch(() => []);
}

// GetOkxInstruments 公共品种表（SPOT+SWAP，免签公共接口 + 6h 缓存），K 线分析页搜索联想用；
// OKX 不可达时返回空表（前端独立降级，不影响币安/Bitget 联想）。
export function GetOkxInstruments() {
  if (isWailsMode()) return window.go.main.App.GetOkxInstruments();
  return apiService.client.get('/okx/instruments', {
    headers: getAuthHeaders(),
  }).then(extractApiData).catch(() => []);
}

// GetOKXInstTicker 单合约行情。
export function GetOKXInstTicker(instId) {
  if (isWailsMode()) return window.go.main.App.GetOKXInstTicker(instId);
  return apiService.client.get('/okx/ticker', {
    params: { instId },
    headers: getAuthHeaders(),
  }).then(extractApiData).catch(() => null);
}

// GetOKXRankings 行情榜单（涨幅/资金费率/多空比等，kind 区分）。
export function GetOKXRankings(kind, limit) {
  if (isWailsMode()) return window.go.main.App.GetOKXRankings(kind, limit);
  return apiService.client.get('/okx/rankings', {
    params: { kind, limit: limit || 20 },
    headers: getAuthHeaders(),
  }).then(extractApiData).catch(() => []);
}

// GetOKXWallet 账户余额（当前环境）。
export function GetOKXWallet() {
  if (isWailsMode()) return window.go.main.App.GetOKXWallet();
  return apiService.client.get('/okx/wallet', {
    params: { simulated: 'true' },
    headers: getAuthHeaders(),
  }).then(extractApiData).catch(() => null);
}

// GetOKXWalletEnv 按环境查余额。
export function GetOKXWalletEnv(simulated) {
  if (isWailsMode()) return window.go.main.App.GetOKXWalletEnv(simulated);
  return apiService.client.get('/okx/wallet', {
    params: { simulated: okxBoolParam(simulated) },
    headers: getAuthHeaders(),
  }).then(extractApiData).catch(() => null);
}

// GetOKXPositionList 持仓列表（当前环境）。
export function GetOKXPositionList(instId) {
  if (isWailsMode()) return window.go.main.App.GetOKXPositionList(instId);
  return apiService.client.get('/okx/positions', {
    params: { simulated: 'true', instId: instId || '' },
    headers: getAuthHeaders(),
  }).then(extractApiData).catch(() => []);
}

// GetOKXPositionListEnv 按环境查持仓。
export function GetOKXPositionListEnv(simulated, instId) {
  if (isWailsMode()) return window.go.main.App.GetOKXPositionListEnv(simulated, instId);
  return apiService.client.get('/okx/positions', {
    params: { simulated: okxBoolParam(simulated), instId: instId || '' },
    headers: getAuthHeaders(),
  }).then(extractApiData).catch(() => []);
}

// GetOKXPositionTPSLEnv 按环境查持仓止盈止损线视图（与持仓监控同款口径；未开启时返回空数组）。
export function GetOKXPositionTPSLEnv(simulated) {
  if (isWailsMode()) return window.go.main.App.GetOKXPositionTPSLEnv(simulated);
  return apiService.client.get('/okx/positions/tpsl', {
    params: { simulated: okxBoolParam(simulated) },
    headers: getAuthHeaders(),
  }).then(extractApiData).catch(() => []);
}

// GetOKXOpenOrders 当前挂单（当前环境）。
export function GetOKXOpenOrders() {
  if (isWailsMode()) return window.go.main.App.GetOKXOpenOrders();
  return apiService.client.get('/okx/orders/open', {
    params: { simulated: 'true' },
    headers: getAuthHeaders(),
  }).then(extractApiData).catch(() => []);
}

// GetOKXOpenOrdersEnv 按环境查挂单。
export function GetOKXOpenOrdersEnv(simulated) {
  if (isWailsMode()) return window.go.main.App.GetOKXOpenOrdersEnv(simulated);
  return apiService.client.get('/okx/orders/open', {
    params: { simulated: okxBoolParam(simulated) },
    headers: getAuthHeaders(),
  }).then(extractApiData).catch(() => []);
}

// GetOKXHistoryOrders 历史订单（当前环境）。
export function GetOKXHistoryOrders() {
  if (isWailsMode()) return window.go.main.App.GetOKXHistoryOrders();
  return apiService.client.get('/okx/orders/history', {
    params: { simulated: 'true' },
    headers: getAuthHeaders(),
  }).then(extractApiData).catch(() => []);
}

// GetOKXHistoryOrdersEnv 按环境查历史订单。
export function GetOKXHistoryOrdersEnv(simulated) {
  if (isWailsMode()) return window.go.main.App.GetOKXHistoryOrdersEnv(simulated);
  return apiService.client.get('/okx/orders/history', {
    params: { simulated: okxBoolParam(simulated) },
    headers: getAuthHeaders(),
  }).then(extractApiData).catch(() => []);
}

// GetOKXFillsHistory 成交明细（当前环境）。
export function GetOKXFillsHistory(instType, instId, limit) {
  if (isWailsMode()) return window.go.main.App.GetOKXFillsHistory(instType, instId, limit);
  return apiService.client.get('/okx/fills', {
    params: { simulated: 'true', instType, instId, limit: limit || 50 },
    headers: getAuthHeaders(),
  }).then(extractApiData).catch(() => []);
}

// GetOKXFillsHistoryEnv 按环境查成交明细。
export function GetOKXFillsHistoryEnv(simulated, instType, instId, limit) {
  if (isWailsMode()) return window.go.main.App.GetOKXFillsHistoryEnv(simulated, instType, instId, limit);
  return apiService.client.get('/okx/fills', {
    params: { simulated: okxBoolParam(simulated), instType, instId, limit: limit || 50 },
    headers: getAuthHeaders(),
  }).then(extractApiData).catch(() => []);
}

// SubmitOKXOrder 手动下单（当前环境）；受设置页交易开关与模拟盘开关控制（服务端闸门）。
export function SubmitOKXOrder(req) {
  if (isWailsMode()) return window.go.main.App.SubmitOKXOrder(req);
  return apiService.client.post('/okx/orders', { simulated: true, ...req }, { headers: getAuthHeaders() })
    .then(extractApiData);
}

// SubmitOKXOrderEnv 按环境手动下单。
export function SubmitOKXOrderEnv(simulated, req) {
  if (isWailsMode()) return window.go.main.App.SubmitOKXOrderEnv(simulated, req);
  return apiService.client.post('/okx/orders', { simulated, ...req }, { headers: getAuthHeaders() })
    .then(extractApiData);
}

// RevokeOKXOrder 撤单（当前环境）。
export function RevokeOKXOrder(instId, ordId) {
  if (isWailsMode()) return window.go.main.App.RevokeOKXOrder(instId, ordId);
  return apiService.client.delete('/okx/orders', {
    params: { simulated: 'true', instId, ordId },
    headers: getAuthHeaders(),
  }).then(extractApiData);
}

// RevokeOKXOrderEnv 按环境撤单。
export function RevokeOKXOrderEnv(simulated, instId, ordId) {
  if (isWailsMode()) return window.go.main.App.RevokeOKXOrderEnv(simulated, instId, ordId);
  return apiService.client.delete('/okx/orders', {
    params: { simulated: okxBoolParam(simulated), instId, ordId },
    headers: getAuthHeaders(),
  }).then(extractApiData);
}

// CloseOKXPosition 市价平仓（当前环境）。
export function CloseOKXPosition(instId, posSide, pos) {
  if (isWailsMode()) return window.go.main.App.CloseOKXPosition(instId, posSide, pos);
  return apiService.client.post('/okx/positions/close', { simulated: true, instId, posSide, pos }, { headers: getAuthHeaders() })
    .then(extractApiData);
}

// CloseOKXPositionEnv 按环境市价平仓。
export function CloseOKXPositionEnv(simulated, instId, posSide, pos) {
  if (isWailsMode()) return window.go.main.App.CloseOKXPositionEnv(simulated, instId, posSide, pos);
  return apiService.client.post('/okx/positions/close', { simulated, instId, posSide, pos }, { headers: getAuthHeaders() })
    .then(extractApiData);
}

// GetOKXAccountConfigVM 账户配置·持仓模式（当前环境）。
export function GetOKXAccountConfigVM() {
  if (isWailsMode()) return window.go.main.App.GetOKXAccountConfigVM();
  return apiService.client.get('/okx/account-config', {
    params: { simulated: 'true' },
    headers: getAuthHeaders(),
  }).then(extractApiData).catch(() => null);
}

// GetOKXAccountConfigVMEnv 按环境查账户配置。
export function GetOKXAccountConfigVMEnv(simulated) {
  if (isWailsMode()) return window.go.main.App.GetOKXAccountConfigVMEnv(simulated);
  return apiService.client.get('/okx/account-config', {
    params: { simulated: okxBoolParam(simulated) },
    headers: getAuthHeaders(),
  }).then(extractApiData).catch(() => null);
}

// GetExchangeAnnouncements 交易所公告资讯（币安 CMS + OKX v5 公告聚合）。
// source: all/binance/okx；catalog 为分类；page 从 1 开始。
export function GetExchangeAnnouncements(source, catalog, page) {
  if (isWailsMode()) return window.go.main.App.GetExchangeAnnouncements(source, catalog, page);
  return apiService.client.get('/exchange/announcements', {
    params: { source: source || 'all', catalog: catalog || '', page: page || 1 },
    headers: getAuthHeaders(),
  }).then(extractApiData).catch(() => []);
}


// ===========================================================================
// 018 批次 · 历史欠账端点接线（设计 .devflow/018-legacy-api-wiring-2026-11-13/00-design.md）
// 每个导出都做真实 HTTP 调用；失败统一告警并返回安全默认值（不静默吞错、不抛断 UI）。
// 刻意未接线的 17 项（跨用户全表删除 / 无 user_id 过滤 / 异步任务归属）见设计 §1.2。
// ===========================================================================

function wiringFail(name, fallback, err) {
  console.warn('[018 接线] ' + name + ' 调用失败：' + (err?.response?.data?.message || err?.message || '未知错误'))
  return fallback
}

// ---- A 类 · 公共行情数据（不按 userID 过滤） ----

export function GetAllIndustryPlates() {
  if (isWailsMode()) return window.go.main.App.GetAllIndustryPlates();
  return apiService.client.get('/market/industry-plates', { headers: getAuthHeaders() })
    .then(extractApiData)
    .catch(err => wiringFail('GetAllIndustryPlates', [], err));
}

export function IndustryDetail(arg1) {
  if (isWailsMode()) return window.go.main.App.IndustryDetail(arg1);
  return apiService.client.get('/market/industry-detail', { params: { code: arg1 || '' }, headers: getAuthHeaders() })
    .then(extractApiData)
    .catch(err => wiringFail('IndustryDetail', null, err));
}

export function IndustryKLine(arg1) {
  if (isWailsMode()) return window.go.main.App.IndustryKLine(arg1);
  return apiService.client.get('/market/industry-kline', { params: { code: arg1 || '' }, headers: getAuthHeaders() })
    .then(extractApiData)
    .catch(err => wiringFail('IndustryKLine', null, err));
}

export function IndustryRealHead(arg1) {
  if (isWailsMode()) return window.go.main.App.IndustryRealHead(arg1);
  return apiService.client.get('/market/industry-real-head', { params: { code: arg1 || '' }, headers: getAuthHeaders() })
    .then(extractApiData)
    .catch(err => wiringFail('IndustryRealHead', null, err));
}

export function GetLhbSeatDetail(arg1, arg2) {
  if (isWailsMode()) return window.go.main.App.GetLhbSeatDetail(arg1, arg2);
  return apiService.client.get('/market/lhb-seat-detail', { params: { stockCode: arg1 || '', date: arg2 || '' }, headers: getAuthHeaders() })
    .then(extractApiData)
    .catch(err => wiringFail('GetLhbSeatDetail', null, err));
}

export function GetFuturesMemberRank(arg1, arg2) {
  if (isWailsMode()) return window.go.main.App.GetFuturesMemberRank(arg1, arg2);
  return apiService.client.get('/market/futures-member-rank', { params: { variety: arg1 || '', tradeDate: arg2 || '' }, headers: getAuthHeaders() })
    .then(extractApiData)
    .catch(err => wiringFail('GetFuturesMemberRank', [], err));
}

export function GetKeyDeptPolicyNews(arg1) {
  if (isWailsMode()) return window.go.main.App.GetKeyDeptPolicyNews(arg1);
  return apiService.client.get('/news/policy/key-dept', { params: { limit: arg1 || 20 }, headers: getAuthHeaders() })
    .then(extractApiData)
    .catch(err => wiringFail('GetKeyDeptPolicyNews', [], err));
}

export function GetBinanceLongShortRatio(arg1, arg2, arg3, arg4) {
  if (isWailsMode()) return window.go.main.App.GetBinanceLongShortRatio(arg1, arg2, arg3, arg4);
  return apiService.client.get('/contracts/binance/long-short-ratio', {
    params: { symbol: arg1 || '', period: arg2 || '1d', ratioType: arg3 || 'account', limit: arg4 || 30 },
    headers: getAuthHeaders(),
  })
    .then(extractApiData)
    .catch(err => wiringFail('GetBinanceLongShortRatio', [], err));
}

export function GetBinanceOpenInterestHist(arg1, arg2, arg3) {
  if (isWailsMode()) return window.go.main.App.GetBinanceOpenInterestHist(arg1, arg2, arg3);
  return apiService.client.get('/contracts/binance/open-interest-hist', {
    params: { symbol: arg1 || '', period: arg2 || '1d', limit: arg3 || 30 },
    headers: getAuthHeaders(),
  })
    .then(extractApiData)
    .catch(err => wiringFail('GetBinanceOpenInterestHist', [], err));
}

export function GetHistoryTdxMinuteTimeData(arg1, arg2) {
  if (isWailsMode()) return window.go.main.App.GetHistoryTdxMinuteTimeData(arg1, arg2);
  return apiService.client.get('/tdx/history-minute', { params: { stockCode: arg1 || '', tradeDate: arg2 || '' }, headers: getAuthHeaders() })
    .then(extractApiData)
    .catch(err => wiringFail('GetHistoryTdxMinuteTimeData', null, err));
}

export function GetHistoryTdxTransactionData(arg1, arg2) {
  if (isWailsMode()) return window.go.main.App.GetHistoryTdxTransactionData(arg1, arg2);
  return apiService.client.get('/tdx/history-transactions', { params: { stockCode: arg1 || '', tradeDate: arg2 || '' }, headers: getAuthHeaders() })
    .then(extractApiData)
    .catch(err => wiringFail('GetHistoryTdxTransactionData', [], err));
}

export function GetTdxSymbolBelongBoard(arg1) {
  if (isWailsMode()) return window.go.main.App.GetTdxSymbolBelongBoard(arg1);
  return apiService.client.get('/tdx/symbol-boards', { params: { stockCode: arg1 || '' }, headers: getAuthHeaders() })
    .then(extractApiData)
    .catch(err => wiringFail('GetTdxSymbolBelongBoard', [], err));
}

export function GetTdxTransactionData(arg1, arg2, arg3) {
  if (isWailsMode()) return window.go.main.App.GetTdxTransactionData(arg1, arg2, arg3);
  return apiService.client.get('/tdx/transactions-page', {
    params: { stockCode: arg1 || '', start: arg2 || 0, count: arg3 || 100 },
    headers: getAuthHeaders(),
  })
    .then(extractApiData)
    .catch(err => wiringFail('GetTdxTransactionData', [], err));
}

export function RefreshAllTdxTransactionData(arg1) {
  if (isWailsMode()) return window.go.main.App.RefreshAllTdxTransactionData(arg1);
  return apiService.client.post('/tdx/refresh-all-transactions', { stockCode: arg1 || '' }, { headers: getAuthHeaders() })
    .then(extractApiData)
    .catch(err => wiringFail('RefreshAllTdxTransactionData', [], err));
}

export function RefreshHistoryTdxTransactionData(arg1, arg2) {
  if (isWailsMode()) return window.go.main.App.RefreshHistoryTdxTransactionData(arg1, arg2);
  return apiService.client.post('/tdx/refresh-history-transactions', { stockCode: arg1 || '', tradeDate: arg2 || '' }, { headers: getAuthHeaders() })
    .then(extractApiData)
    .catch(err => wiringFail('RefreshHistoryTdxTransactionData', [], err));
}

// ---- B 类 · 用户私有数据（userID 一律由后端认证上下文注入） ----

export function GetLatestDailyReview() {
  if (isWailsMode()) return window.go.main.App.GetLatestDailyReview();
  return apiService.client.get('/agent/latest-daily-review', { headers: getAuthHeaders() })
    .then(extractApiData)
    .catch(err => wiringFail('GetLatestDailyReview', null, err));
}

export function GetLatestMorningStrategy() {
  if (isWailsMode()) return window.go.main.App.GetLatestMorningStrategy();
  return apiService.client.get('/agent/latest-morning-strategy', { headers: getAuthHeaders() })
    .then(extractApiData)
    .catch(err => wiringFail('GetLatestMorningStrategy', null, err));
}

export function GetUserProfileSnapshot() {
  if (isWailsMode()) return window.go.main.App.GetUserProfileSnapshot();
  return apiService.client.get('/agent/user-profile-snapshot', { headers: getAuthHeaders() })
    .then(extractApiData)
    .catch(err => wiringFail('GetUserProfileSnapshot', null, err));
}

// ---- C 类 · 现有能力复用 / 确定性移植 ----

// 上游语义是时间序列 GetConceptFundFlowList(code, limit)，与现有 ...ByDate(code,date) 不同。
export function GetConceptFundFlowList(arg1, arg2) {
  if (isWailsMode()) return window.go.main.App.GetConceptFundFlowList(arg1, arg2);
  return apiService.client.get('/market/concept-fund-flow/series', { params: { code: arg1 || '', limit: arg2 || 30 }, headers: getAuthHeaders() })
    .then(extractApiData)
    .catch(err => wiringFail('GetConceptFundFlowList', [], err));
}

export function GetConceptFundFlowTopList(arg1) {
  if (isWailsMode()) return window.go.main.App.GetConceptFundFlowTopList(arg1);
  return apiService.client.get('/market/concept-fund-flow/top-series', { params: { topN: arg1 || 20 }, headers: getAuthHeaders() })
    .then(extractApiData)
    .catch(err => wiringFail('GetConceptFundFlowTopList', [], err));
}

// 037 上游同步：彭博 Markets RSS 市场新闻（Web 端点 /news/bloomberg；桌面走 Wails 导出方法）
export function GetBloombergMarketNews(limit) {
  if (isWailsMode()) return window.go.main.App.GetBloombergMarketNews();
  return apiService.client.get('/news/bloomberg', { params: { limit: limit || 10 }, headers: getAuthHeaders() })
    .then(extractApiData)
    .catch(err => wiringFail('GetBloombergMarketNews', [], err));
}

// 037 上游同步：股票代码→行业/概念映射（Web 端点 /stocks/board-info；桌面走 Wails 导出方法）
export function GetStockBoardInfoList() {
  if (isWailsMode()) return window.go.main.App.GetStockBoardInfoList();
  return apiService.client.get('/stocks/board-info', { headers: getAuthHeaders() })
    .then(extractApiData)
    .catch(err => wiringFail('GetStockBoardInfoList', [], err));
}

// ===== 041 上游同步：TDX 异动统计看板 / 股东数据 / 长期记忆保留策略 =====

// 异动看板汇总（桌面走 Wails 4 个绑定，Web 走 HTTP）
export function GetTdxUnusualDashboard(days = 10, hotTopN = 30) {
  if (isWailsMode()) return window.go.main.App.GetTdxUnusualDashboard(days, hotTopN);
  return apiService.client.get('/tdx/unusual/dashboard', { params: { days, hotTopN }, headers: getAuthHeaders() })
    .then(extractApiData)
    .catch(err => wiringFail('GetTdxUnusualDashboard', null, err));
}

export function GetTdxUnusualTypeLeaders(days = 10, topN = 5) {
  if (isWailsMode()) return window.go.main.App.GetTdxUnusualTypeLeaders(days, topN);
  return apiService.client.get('/tdx/unusual/type-leaders', { params: { days, topN }, headers: getAuthHeaders() })
    .then(extractApiData)
    .catch(err => wiringFail('GetTdxUnusualTypeLeaders', [], err));
}

export function GetTdxUnusualTypeOptions() {
  if (isWailsMode()) return window.go.main.App.GetTdxUnusualTypeOptions();
  return apiService.client.get('/tdx/unusual/type-options', { headers: getAuthHeaders() })
    .then(extractApiData)
    .catch(err => wiringFail('GetTdxUnusualTypeOptions', [], err));
}

export function GetTdxUnusualEventList(query = {}) {
  if (isWailsMode()) return window.go.main.App.GetTdxUnusualEventList(query);
  return apiService.client.get('/tdx/unusual/events', { params: query, headers: getAuthHeaders() })
    .then(extractApiData)
    .catch(err => wiringFail('GetTdxUnusualEventList', null, err));
}

// 044 上游同步：单股异动画像（看板点击股票名后的弹窗），公开数据（共享型）
export function GetTdxUnusualStockProfile(stockCode, days = 10) {
  if (isWailsMode()) return window.go.main.App.GetTdxUnusualStockProfile(stockCode, days);
  return apiService.client.get('/tdx/unusual/stock-profile', { params: { stockCode: stockCode || '', days }, headers: getAuthHeaders() })
    .then(extractApiData)
    .catch(err => wiringFail('GetTdxUnusualStockProfile', null, err));
}

// 044 上游同步：模板归因幂等回填（模板列表页「归因回填」按钮），全局维护操作
export function BackfillTemplateAttribution() {
  if (isWailsMode()) return window.go.main.App.BackfillTemplateAttribution();
  return apiService.client.post('/prompts/templates/backfill-attribution', {}, { headers: getAuthHeaders() })
    .then(extractApiData)
    .catch(err => wiringFail('BackfillTemplateAttribution', null, err));
}

// 股东户数/环比/筹码集中度（公开市场数据）
export function GetStockHolderNumData(stockCode) {
  if (isWailsMode()) return window.go.main.App.GetStockHolderNumData(stockCode);
  return apiService.client.get('/stocks/holder-num', { params: { stockCode: stockCode || '' }, headers: getAuthHeaders() })
    .then(extractApiData)
    .catch(err => wiringFail('GetStockHolderNumData', null, err));
}

// 长期记忆保留策略（全局配置）
export function GetLtmRetention() {
  if (isWailsMode()) return window.go.main.App.GetLongTermMemoryRetentionSetting();
  return apiService.client.get('/settings/long-term-memory-retention', { headers: getAuthHeaders() })
    .then(extractApiData)
    .catch(err => wiringFail('GetLtmRetention', null, err));
}

export function SetLtmRetention(maxCount, retentionDays) {
  if (isWailsMode()) return window.go.main.App.SetLongTermMemoryRetentionSetting(maxCount, retentionDays);
  return apiService.client.post('/settings/long-term-memory-retention',
    { maxCount, retentionDays }, { headers: getAuthHeaders() })
    .then(extractApiData)
    .catch(err => wiringFail('SetLtmRetention', null, err));
}

// 041 别名：与桌面 Wails 绑定同名，供 knowledge-base-manager.vue 直接复用上游组件代码
export function GetLongTermMemoryRetentionSetting() {
  return GetLtmRetention()
}
export function SetLongTermMemoryRetentionSetting(maxCount, retentionDays) {
  return SetLtmRetention(maxCount, retentionDays)
}

// ===== 044 上游同步：币安 USDT-M 合约交易面板（桌面走 Wails 绑定，Web 走 HTTP）=====
// 读行情/持仓/委托全员可用；写操作（下单/撤单/平仓/杠杆）走服务端全局凭据，仅管理员可执行。
// simulated=true 走 testnet 模拟盘，false 走主网实盘（真实资金），两套密钥相互独立。

export function GetBinanceTradingOverviewEnv(simulated = true) {
  if (isWailsMode()) return window.go.main.App.GetBinanceTradingOverviewEnv(simulated);
  return apiService.client.get('/binance/trading-overview', { params: { simulated }, headers: getAuthHeaders() })
    .then(extractApiData)
    .catch(err => wiringFail('GetBinanceTradingOverviewEnv', null, err));
}

export function GetBinanceCandleListEnv(simulated = true, symbol = '', bar = '15m', limit = 200) {
  if (isWailsMode()) return window.go.main.App.GetBinanceCandleListEnv(simulated, symbol, bar, limit);
  return apiService.client.get('/binance/candles', { params: { simulated, symbol, bar, limit }, headers: getAuthHeaders() })
    .then(extractApiData)
    .catch(err => wiringFail('GetBinanceCandleListEnv', [], err));
}

export function GetBinanceLeverageMapEnv(simulated = true) {
  if (isWailsMode()) return window.go.main.App.GetBinanceLeverageMapEnv(simulated);
  return apiService.client.get('/binance/leverage-map', { params: { simulated }, headers: getAuthHeaders() })
    .then(extractApiData)
    .catch(err => wiringFail('GetBinanceLeverageMapEnv', {}, err));
}

export function GetBinanceWalletEnv(simulated = true) {
  if (isWailsMode()) return window.go.main.App.GetBinanceWalletEnv(simulated);
  return apiService.client.get('/binance/wallet', { params: { simulated }, headers: getAuthHeaders() })
    .then(extractApiData)
    .catch(err => wiringFail('GetBinanceWalletEnv', null, err));
}

export function GetBinanceAccountConfigVMEnv(simulated = true) {
  if (isWailsMode()) return window.go.main.App.GetBinanceAccountConfigVMEnv(simulated);
  return apiService.client.get('/binance/account-config', { params: { simulated }, headers: getAuthHeaders() })
    .then(extractApiData)
    .catch(err => wiringFail('GetBinanceAccountConfigVMEnv', null, err));
}

export function GetBinancePositionListEnv(simulated = true, symbol = '') {
  if (isWailsMode()) return window.go.main.App.GetBinancePositionListEnv(simulated, symbol);
  return apiService.client.get('/binance/positions', { params: { simulated, symbol }, headers: getAuthHeaders() })
    .then(extractApiData)
    .catch(err => wiringFail('GetBinancePositionListEnv', [], err));
}

export function GetBinanceOpenOrdersEnv(simulated = true) {
  if (isWailsMode()) return window.go.main.App.GetBinanceOpenOrdersEnv(simulated);
  return apiService.client.get('/binance/orders/open', { params: { simulated }, headers: getAuthHeaders() })
    .then(extractApiData)
    .catch(err => wiringFail('GetBinanceOpenOrdersEnv', [], err));
}

export function GetBinanceHistoryOrdersEnv(simulated = true) {
  if (isWailsMode()) return window.go.main.App.GetBinanceHistoryOrdersEnv(simulated);
  return apiService.client.get('/binance/orders/history', { params: { simulated }, headers: getAuthHeaders() })
    .then(extractApiData)
    .catch(err => wiringFail('GetBinanceHistoryOrdersEnv', [], err));
}

export function GetBinanceFillsHistoryEnv(simulated = true, symbol = '', limit = 50) {
  if (isWailsMode()) return window.go.main.App.GetBinanceFillsHistoryEnv(simulated, symbol, limit);
  return apiService.client.get('/binance/fills', { params: { simulated, symbol, limit }, headers: getAuthHeaders() })
    .then(extractApiData)
    .catch(err => wiringFail('GetBinanceFillsHistoryEnv', [], err));
}

export function SubmitBinanceOrderEnv(simulated = true, req = {}) {
  if (isWailsMode()) return window.go.main.App.SubmitBinanceOrderEnv(simulated, req);
  return apiService.client.post('/binance/orders', { simulated, orderRequest: req }, { headers: getAuthHeaders() })
    .then(extractApiData)
    .catch(err => wiringFail('SubmitBinanceOrderEnv', null, err));
}

export function RevokeBinanceOrderEnv(simulated = true, symbol = '', orderId = '') {
  if (isWailsMode()) return window.go.main.App.RevokeBinanceOrderEnv(simulated, symbol, orderId);
  return apiService.client.delete('/binance/orders', { params: { simulated, symbol, orderId }, headers: getAuthHeaders() })
    .then(extractApiData)
    .catch(err => wiringFail('RevokeBinanceOrderEnv', null, err));
}

export function CloseBinancePositionEnv(simulated = true, symbol = '', positionSide = '', positionAmt = '') {
  if (isWailsMode()) return window.go.main.App.CloseBinancePositionEnv(simulated, symbol, positionSide, positionAmt);
  return apiService.client.post('/binance/positions/close',
    { simulated, symbol, positionSide, positionAmt }, { headers: getAuthHeaders() })
    .then(extractApiData)
    .catch(err => wiringFail('CloseBinancePositionEnv', null, err));
}

export function SetBinanceLeverageEnv(simulated = true, symbol = '', lever = '') {
  if (isWailsMode()) return window.go.main.App.SetBinanceLeverageEnv(simulated, symbol, lever);
  return apiService.client.put('/binance/leverage',
    { simulated, symbol, lever }, { headers: getAuthHeaders() })
    .then(extractApiData)
    .catch(err => wiringFail('SetBinanceLeverageEnv', null, err));
}

// ===== 045 上游同步：新增 Wails 方法的 Web 桥接 =====
// 部分能力依赖外部服务（弹幕 WS / 桌面专属），Web 端提供安全降级；
// 数据类能力（订单流/筹码/AI分析）走 REST，路由见 internal/webserver。
export function RestartApp() {
  if (isWailsMode()) return window.go.main.App.RestartApp();
  return Promise.resolve(null); // Web 端无重启语义
}
export function DownloadImageAsBase64(url) {
  if (isWailsMode()) return window.go.main.App.DownloadImageAsBase64(url);
  return fetch(url).then(r => r.blob()).then(b => new Promise(res => {
    const fr = new FileReader(); fr.onload = () => res(String(fr.result).split(',')[1] || ''); fr.readAsDataURL(b);
  })).catch(() => '');
}
export function PickImageFileAsDataUrl() {
  if (isWailsMode()) return window.go.main.App.PickImageFileAsDataUrl();
  return Promise.resolve(''); // Web 端用 <input type=file> 原生选择
}
export function FetchDogeStickers(...args) {
  if (isWailsMode()) return window.go.main.App.FetchDogeStickers(...args);
  return Promise.resolve([]);
}
export function SearchDogeStickers(...args) {
  if (isWailsMode()) return window.go.main.App.SearchDogeStickers(...args);
  return Promise.resolve([]);
}
export function AskAIAnalysisStream(stock, stockCode, question, historyJson, aiConfigId, mode) {
  if (isWailsMode()) return window.go.main.App.AskAIAnalysisStream(stock, stockCode, question, historyJson, aiConfigId, mode);
  return apiService.client.post('/kline/ai-analysis/stream', { stock, stockCode, question, historyJson, aiConfigId, mode }, { headers: getAuthHeaders() })
    .then(extractApiData).catch(err => wiringFail('AskAIAnalysisStream', 0, err));
}
export function AbortKlineAI(taskId) {
  if (isWailsMode()) return window.go.main.App.AbortKlineAI(taskId);
  return apiService.client.post('/kline/ai-analysis/abort', { taskId }, { headers: getAuthHeaders() })
    .then(extractApiData).catch(err => wiringFail('AbortKlineAI', null, err));
}
export function GetFollowStockInfos(groupId) {
  if (isWailsMode()) return window.go.main.App.GetFollowStockInfos(groupId);
  return apiService.client.get('/stocks/follow-infos', { params: { groupId }, headers: getAuthHeaders() })
    .then(extractApiData).catch(() => []);
}
export function GetStockOrderFlow(stockCode, tradeDate) {
  if (isWailsMode()) return window.go.main.App.GetStockOrderFlow(stockCode, tradeDate);
  return apiService.client.get('/stocks/order-flow', { params: { stockCode, tradeDate }, headers: getAuthHeaders() })
    .then(extractApiData).catch(() => null);
}
export function GetStockOrderFlowPriceDist(stockCode, tradeDate) {
  if (isWailsMode()) return window.go.main.App.GetStockOrderFlowPriceDist(stockCode, tradeDate);
  return apiService.client.get('/stocks/order-flow/price-dist', { params: { stockCode, tradeDate }, headers: getAuthHeaders() })
    .then(extractApiData).catch(() => null);
}
export function SaveNewsAIMarkdown(title, markdown) {
  if (isWailsMode()) return window.go.main.App.SaveNewsAIMarkdown(title, markdown);
  return Promise.resolve(''); // Web 端由浏览器下载处理
}
// ========== 046 上游同步：订单流日报 / 美股榜单 / 技能文件 / 通知测试 / OKX WS ==========

export function GenerateOrderFlowReport(date, boards) {
  if (isWailsMode()) return window.go.main.App.GenerateOrderFlowReport(date, boards);
  return apiService.client.get('/orderflow/daily/report', {
    params: { date, boards: (boards || []).join(',') },
    headers: getAuthHeaders(),
  }).then(res => (res.data?.code === 0 ? (res.data.data || null) : null)).catch(() => null);
}

export function GetOrderFlowDailyData(date) {
  if (isWailsMode()) return window.go.main.App.GetOrderFlowDailyData(date);
  return apiService.client.get('/orderflow/daily/data', {
    params: { date },
    headers: getAuthHeaders(),
  }).then(extractApiData).catch(() => []);
}

export function ListOrderFlowDailyDatesWithStatus() {
  if (isWailsMode()) return window.go.main.App.ListOrderFlowDailyDatesWithStatus();
  return apiService.client.get('/orderflow/daily/dates', { headers: getAuthHeaders() })
    .then(extractApiData).catch(() => []);
}

export function GetOrderFlowDailyJobStatus() {
  if (isWailsMode()) return window.go.main.App.GetOrderFlowDailyJobStatus();
  return apiService.client.get('/orderflow/daily/job-status', { headers: getAuthHeaders() })
    .then(res => (res.data?.code === 0 ? (res.data.data || null) : null)).catch(() => null);
}

export function RunOrderFlowDailyJobForDate(date, boards) {
  if (isWailsMode()) return window.go.main.App.RunOrderFlowDailyJobForDate(date, boards);
  return apiService.client.post('/orderflow/daily/run', { date, boards: boards || [] }, { headers: getAuthHeaders() })
    .then(res => (res.data?.code === 0 ? (res.data.data ?? '') : (res.data?.message || '')))
    .catch(err => err.response?.data?.message || err.message || '执行失败');
}

export function GetUSStockRanking(kind, limit) {
  if (isWailsMode()) return window.go.main.App.GetUSStockRanking(kind, limit);
  return apiService.client.get('/market/us-stock-ranking', {
    params: { kind, limit: limit || 50 },
    headers: getAuthHeaders(),
  }).then(extractApiData).catch(() => []);
}

export function ListSkillFiles(dirName) {
  if (isWailsMode()) return window.go.main.App.ListSkillFiles(dirName);
  return apiService.client.get(`/skills/filesystem/${encodeURIComponent(dirName)}/files`, { headers: getAuthHeaders() })
    .then(extractApiData).then(list => (Array.isArray(list) ? list : [])).catch(() => []);
}

export function ReadSkillFile(dirName, filePath) {
  if (isWailsMode()) return window.go.main.App.ReadSkillFile(dirName, filePath);
  return apiService.client.get(`/skills/filesystem/${encodeURIComponent(dirName)}/file`, {
    params: { path: filePath },
    headers: getAuthHeaders(),
  }).then(res => (res.data?.code === 0 ? (res.data.data ?? '') : '')).catch(() => '');
}

export function WriteSkillFile(dirName, filePath, content) {
  if (isWailsMode()) return window.go.main.App.WriteSkillFile(dirName, filePath, content);
  return apiService.client.put(`/skills/filesystem/${encodeURIComponent(dirName)}/file`, { path: filePath, content }, { headers: getAuthHeaders() })
    .then(res => (res.data?.code === 0 ? (res.data.data || res.data.message || '保存成功') : (res.data?.message || '保存失败')))
    .catch(err => err.response?.data?.message || err.message || '保存失败');
}

export function DeleteSkillFile(dirName, filePath) {
  if (isWailsMode()) return window.go.main.App.DeleteSkillFile(dirName, filePath);
  return apiService.client.delete(`/skills/filesystem/${encodeURIComponent(dirName)}/file`, {
    params: { path: filePath },
    headers: getAuthHeaders(),
  }).then(res => (res.data?.code === 0 ? (res.data.data || res.data.message || '删除成功') : (res.data?.message || '删除失败')))
    .catch(err => err.response?.data?.message || err.message || '删除失败');
}

export function ImportSkillPackage() {
  if (isWailsMode()) return window.go.main.App.ImportSkillPackage();
  return new Promise((resolve) => {
    const input = document.createElement('input')
    input.type = 'file'
    input.accept = '.zip'
    input.onchange = async () => {
      const file = input.files && input.files[0]
      if (!file) { resolve('未选择文件'); return }
      try {
        const buf = await file.arrayBuffer()
        const bytes = new Uint8Array(buf)
        let binary = ''
        for (let i = 0; i < bytes.length; i++) binary += String.fromCharCode(bytes[i])
        const res = await apiService.client.post('/skills/filesystem/import', { contentBase64: btoa(binary) }, { headers: getAuthHeaders() })
        resolve(res.data?.message || (res.data?.code === 0 ? '导入成功' : '导入失败'))
      } catch (e) {
        resolve('导入失败: ' + (e?.message || e))
      }
    }
    input.click()
  })
}

export function TestDingDingNotice(message, dingRobot) {
  if (isWailsMode()) return window.go.main.App.TestDingDingNotice(message, dingRobot);
  return apiService.client.post('/dingding/test', { message, dingRobot }, { headers: getAuthHeaders() })
    .then(res => (res.data?.code === 0 ? (res.data.data || res.data.message || '发送成功') : (res.data?.message || '发送失败')))
    .catch(() => '发送失败');
}

export function TestFeishuNotice(message, feishuRobot, feishuSecret) {
  if (isWailsMode()) return window.go.main.App.TestFeishuNotice(message, feishuRobot, feishuSecret);
  return apiService.client.post('/feishu/test', { message, feishuRobot, feishuSecret }, { headers: getAuthHeaders() })
    .then(res => (res.data?.code === 0 ? (res.data.data || res.data.message || '发送成功') : (res.data?.message || '发送失败')))
    .catch(() => '发送失败');
}

export function StartFeishuBot() {
  if (isWailsMode()) return window.go.main.App.StartFeishuBot();
  return Promise.resolve('Web 端不支持飞书应用机器人，请在桌面端使用');
}

export function StopFeishuBot() {
  if (isWailsMode()) return window.go.main.App.StopFeishuBot();
  return Promise.resolve('Web 端不支持飞书应用机器人，请在桌面端使用');
}

export function GetFeishuBotStatus() {
  if (isWailsMode()) return window.go.main.App.GetFeishuBotStatus();
  return Promise.resolve('stopped');
}

export function GetLocalAPIStatus() {
  if (isWailsMode()) return window.go.main.App.GetLocalAPIStatus();
  return Promise.resolve({ running: false, enabled: false, writeEnabled: false, baseUrl: '', mcpUrl: '', tools: [] });
}

export function SetLocalAPIEnabled(...args) {
  if (isWailsMode()) return window.go.main.App.SetLocalAPIEnabled(...args);
  return Promise.resolve('Web 端不支持本地接口');
}

export function SetLocalAPIWriteEnabled(...args) {
  if (isWailsMode()) return window.go.main.App.SetLocalAPIWriteEnabled(...args);
  return Promise.resolve('Web 端不支持本地接口');
}

export function SetLocalAPIDomains(...args) {
  if (isWailsMode()) return window.go.main.App.SetLocalAPIDomains(...args);
  return Promise.resolve('Web 端不支持本地接口');
}

export function RegenerateLocalAPIToken() {
  if (isWailsMode()) return window.go.main.App.RegenerateLocalAPIToken();
  return Promise.resolve('Web 端不支持本地接口');
}

export function SubscribeOKXMarket(channel, instId) {
  if (isWailsMode()) return window.go.main.App.SubscribeOKXMarket(channel, instId);
  return apiService.client.post('/okx/ws/subscribe', { channel, instId }, { headers: getAuthHeaders() })
    .then(() => true).catch(() => false);
}

export function UnsubscribeOKXMarket(channel, instId) {
  if (isWailsMode()) return window.go.main.App.UnsubscribeOKXMarket(channel, instId);
  return apiService.client.post('/okx/ws/unsubscribe', { channel, instId }, { headers: getAuthHeaders() })
    .then(() => true).catch(() => false);
}

export function SubscribeOKXPrivate(simulated) {
  if (isWailsMode()) return window.go.main.App.SubscribeOKXPrivate(simulated);
  return Promise.resolve(false);
}

export function UnsubscribeOKXPrivate(simulated) {
  if (isWailsMode()) return window.go.main.App.UnsubscribeOKXPrivate(simulated);
  return Promise.resolve(false);
}

class SettingConfig {
  constructor(obj = {}) { Object.assign(this, obj) }
}
class AIConfig {
  constructor(obj = {}) { Object.assign(this, obj) }
}
// Wails 生成的 models 命名空间：Web 端以空对象降级（仅类型用途）
export const models = {};
export const data = { SettingConfig, AIConfig };
