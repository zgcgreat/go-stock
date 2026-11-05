package security

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

// SSRF 防护：判断目标主机是否指向内网 / 保留 / 环回等不可公网访问的地址段。
//
// 为什么独立成包（014 批次 T02）：这套判定原先只存在于 internal/handlers，
// 导致 backend/agent 里的定时任务（cron_task_api.go 的 Params.apiBase）
// 无法复用——同一个「用户可填 URL」的场景，一处做了 SSRF 校验、另一处没做，
// 是典型的「同语义两套实现」割裂。搬到 backend/security 后，
// internal/handlers 与 backend/agent 共用同一份判定。
//
// 依赖方向约束：backend/security 不得 import internal/handlers 或 backend/agent，
// 否则会形成循环依赖。

// IsSSRFBlockedHost 判断域名 / IP 是否指向内网或保留地址（解析真实 IP 后校验，防 DNS 重绑定）。
//
// 返回 true 表示「应当拒绝」。
//
// 014 批次 F26（EDGE-13）：本函数保留「布尔判定」的简洁语义（二值：放行 / 拒绝），
// 需要区分「解析到内网」与「解析失败」时请改用 CheckSSRFHost（三态）。
func IsSSRFBlockedHost(host string) bool {
	return CheckSSRFHost(host).Blocked()
}

// SSRFVerdict 表示 SSRF 判定的三态结果。
//
// 014 批次 F26（EDGE-13）：原实现把「解析到内网地址（安全事件）」与
// 「DNS 解析失败（运维事件）」混为一谈，都返回 true，
// 导致调用方无法区分二者 —— 用户看到的提示永远是「不允许访问内网地址」，
// 即使真实原因是域名解析不了或 DNS 抖动。
type SSRFVerdict struct {
	// Allowed 是否放行。
	Allowed bool
	// Reason 人类可读的原因（拒绝时用于给用户的提示）。
	Reason string
	// Resolved 解析出的 IP 列表（Allowed 时有值，便于日志排查）。
	Resolved []net.IP
}

// Blocked 是否应当拒绝（Allowed 的反面）。
func (v SSRFVerdict) Blocked() bool { return !v.Allowed }

// IsUnresolvable 是否因为「域名无法解析」而被拒（区别于「解析到内网」）。
func (v SSRFVerdict) IsUnresolvable() bool {
	return !v.Allowed && v.Reason == ssrfReasonUnresolvable
}

const (
	ssrfReasonUnresolvable = "域名无法解析"
	ssrfReasonPrivate      = "域名解析到内网/保留地址"
	ssrfReasonEmptyHost    = "目标主机为空"
)

// ssrfResolveCacheTTL 解析结果缓存时长。
//
// 广场代理的每个请求都要做 2 次 DNS 解析，DNS 抖动会直接让广场功能整体不可用。
// 短 TTL 缓存把「同一目标在数秒内重复解析」合并成一次，显著降低抖动影响。
//
// 安全说明：缓存**只用于预校验**（IsSSRFBlockedHost / CheckSSRFHost），
// 实际建连走 NewPinnedSSRFTransport —— 它在 DialContext 里**每次拨号都重新解析**，
// 校验与建连同源。因此缓存不会重新打开 DNS rebinding 窗口。
const ssrfResolveCacheTTL = 30 * time.Second

// ssrfResolveCache 解析结果缓存（host → {ips, err, expireAt}）。
var ssrfResolveCache sync.Map // map[string]ssrfCacheEntry

type ssrfCacheEntry struct {
	ips      []net.IP
	err      error
	expireAt time.Time
}

// CheckSSRFHost 对目标主机做三态 SSRF 判定。
//
// 判定顺序：
//  1. 空主机 → 拒绝（域名无法解析类）；
//  2. 解析失败 → 拒绝，原因「域名无法解析」（**fail-closed**，不放行未知目标）；
//  3. 解析到任一内网/保留地址 → 拒绝，原因「域名解析到内网/保留地址」；
//  4. 全部为公网地址 → 放行。
//
// 014 批次 F26（EDGE-13）：fail-closed 保持不变（这是正确的安全默认值），
// 但把「解析失败」与「解析到内网」分成两个不同的 Reason，
// 让调用方能给出「域名解析不了」而不是「不允许访问内网地址」的准确提示。
func CheckSSRFHost(host string) SSRFVerdict {
	host = strings.TrimSpace(host)
	if host == "" {
		return SSRFVerdict{Allowed: false, Reason: ssrfReasonEmptyHost}
	}

	ips, err := resolveHostWithCache(host)
	if err != nil {
		return SSRFVerdict{Allowed: false, Reason: ssrfReasonUnresolvable}
	}
	for _, ip := range ips {
		if IsPrivateIP(ip) {
			return SSRFVerdict{Allowed: false, Reason: ssrfReasonPrivate, Resolved: ips}
		}
	}
	return SSRFVerdict{Allowed: true, Resolved: ips}
}

// resolveHostWithCache 解析主机 IP，带短 TTL 缓存。
func resolveHostWithCache(host string) ([]net.IP, error) {
	if v, ok := ssrfResolveCache.Load(host); ok {
		entry, valid := v.(ssrfCacheEntry)
		if valid && time.Now().Before(entry.expireAt) {
			return entry.ips, entry.err
		}
	}
	ips, err := net.LookupIP(host)
	ssrfResolveCache.Store(host, ssrfCacheEntry{
		ips:      ips,
		err:      err,
		expireAt: time.Now().Add(ssrfResolveCacheTTL),
	})
	return ips, err
}

// IsPrivateIP 判断 IP 是否属于内网 / 保留 / 环回等不可公网访问的地址段。
func IsPrivateIP(ip net.IP) bool {
	if ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsUnspecified() {
		return true
	}
	if ip4 := ip.To4(); ip4 != nil {
		private := []net.IPNet{
			{IP: net.IPv4(10, 0, 0, 0), Mask: net.CIDRMask(8, 32)},
			{IP: net.IPv4(172, 16, 0, 0), Mask: net.CIDRMask(12, 32)},
			{IP: net.IPv4(192, 168, 0, 0), Mask: net.CIDRMask(16, 32)},
			{IP: net.IPv4(100, 64, 0, 0), Mask: net.CIDRMask(10, 32)},  // CGNAT
			{IP: net.IPv4(198, 18, 0, 0), Mask: net.CIDRMask(15, 32)},  // 基准网络
			{IP: net.IPv4(169, 254, 0, 0), Mask: net.CIDRMask(16, 32)}, // 链路本地
		}
		for _, n := range private {
			if n.Contains(ip4) {
				return true
			}
		}
		return false
	}
	// IPv6 唯一本地 / 站点本地
	return ip.IsPrivate()
}

// NewPinnedSSRFTransport 构造一个「校验与建连同源」的 HTTP Transport。
//
// 014 批次 F15（EDGE-04，DNS rebinding）：
//
// IsSSRFBlockedHost 用 net.LookupIP 校验一次，http.Transport 建连时又自行解析一次，
// 两次解析之间存在可利用窗口 —— 攻击者控制的域名第 1 次解析返回公网 IP（骗过校验），
// 第 2 次解析返回 127.0.0.1（实际建连命中内网）。
//
// 本 Transport 把校验下沉到 DialContext：**每次拨号都重新解析 + 校验 + 固定到该 IP**，
// 于是校验与建连使用同一份解析结果，rebinding 窗口被结构性消除。
// TLS 的 ServerName 仍由 http.Transport 按原始 URL 设置，证书校验不受影响。
func NewPinnedSSRFTransport() *http.Transport {
	base, ok := http.DefaultTransport.(*http.Transport)
	if !ok {
		base = &http.Transport{}
	}
	tr := base.Clone()
	dialer := &net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}
	tr.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(addr)
		if err != nil {
			return nil, err
		}
		ips, err := net.DefaultResolver.LookupIP(ctx, "ip", host)
		if err != nil {
			return nil, fmt.Errorf("目标主机解析失败: %w", err)
		}
		var lastErr error
		for _, ip := range ips {
			if IsPrivateIP(ip) {
				return nil, fmt.Errorf("目标主机解析到内网/保留地址 %s，已拒绝连接", ip.String())
			}
			conn, e := dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
			if e == nil {
				return conn, nil
			}
			lastErr = e
		}
		if lastErr == nil {
			lastErr = fmt.Errorf("目标主机无可用地址")
		}
		return nil, lastErr
	}
	return tr
}
