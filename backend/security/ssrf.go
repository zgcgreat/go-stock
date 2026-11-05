package security

import (
	"net"
	"strings"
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
func IsSSRFBlockedHost(host string) bool {
	host = strings.TrimSpace(host)
	if host == "" {
		return true
	}
	ips, err := net.LookupIP(host)
	if err != nil {
		// 解析失败按可疑处理，拒绝请求
		return true
	}
	for _, ip := range ips {
		if IsPrivateIP(ip) {
			return true
		}
	}
	return false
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
