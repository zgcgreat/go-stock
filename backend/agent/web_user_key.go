package agent

// web_user_key.go — Web 多用户场景的统一 userKey 生成器（043 批次 T01）。
//
// 背景：LTM 向量库（028 批次）已支持按 metadata "user" 分片（AddMemory/SearchRelevant
// 均接受 userKey 参数），但所有调用方历史上传的是 machineID 级 CurrentUserKey("")，
// 导致多用户 Web 部署下跨用户串味（machineID 不含 userID）。
//
// 本文件提供 WebUserKey(userID)：
//   - userID > 0（Web 用户）：产出 "u:<userID>:"，与 utils/auth.js / SubmitFeedbackByUser
//     的 u:<uid> 口径一致，供 LTM/KB/画像/自进化统一分片。
//   - userID == 0（桌面单用户）：回落到现有 CurrentUserKey("")（machineID 级），
//     保证桌面端 key 字节稳定、零影响（铁律：桌面端不改动）。
//
// 隔离语义：本生成器是 Web 侧用户维度 key 的唯一来源；新增 Web 用户隔离能力必须走此处。

// WebUserKey 构建 Web 用户维度的分片 key。
// userID>0 → "u:<userID>:"；userID==0 → 桌面 machineID 口径（CurrentUserKey("")）。
func WebUserKey(userID uint) string {
	if userID == 0 {
		return CurrentUserKey("")
	}
	return "u:" + uintToString(userID) + ":"
}

// uintToString 无依赖的 uint 转字符串（避免引入额外 import 依赖）。
func uintToString(n uint) string {
	if n == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}
