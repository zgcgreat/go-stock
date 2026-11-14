package data

// 027 批次 F4：定时任务 params 里**悬空的 aiConfigId** 归一。
//
// ## 背景
//
// cron_tasks.params 是自由 JSON，其中的 aiConfigId 指向 ai_config.id。
// ai_config 行被删除后（用户改配置 / 收敛合并 / 手工清理），params 里的引用
// 会变成悬空指针：
//
//	实测 cron_tasks.id=1（回踩5日线选股 / market_analysis）引用 aiConfigId=173，
//	而 ai_config 中已无 id=173 的行 → 该任务每次触发都必然失败：
//	Agent 侧 newStockAiAgent 按 ID 找不到配置 → 报错「未找到 ID 为 173 的 AI 配置」。
//
// ## 口径
//
// 「运行时可解析范围」用 ResolveAIConfigForUser 判定 —— 它是 AI 配置按 ID 解析的
// **唯一官方口径**（私有优先 → 共享回落），与执行期
// （newStockAiAgent / FirstAiConfigId / NewDeepSeekOpenAi）同源。
//
// ## 处置
//
// 悬空引用归一为**该用户运行时可解析范围内的第一个可用配置 ID**（而不是 0）：
// 0 在 newStockAiAgent 里匹配不到任何行（AI 配置 ID 从 1 起），归 0 仍会让任务失败；
// 归到真实可解析的 ID 才能让任务真正恢复。
//
// 该用户一个可用配置都没有时 → 保持原值不动（fail-closed，
// 「没有可用配置」是配置问题，不是引用问题）。
//
// ## 幂等
//
// 归一后的 ID 一定能被 ResolveAIConfigForUser 解析成功 → 二次执行不再改写。

import (
	"encoding/json"
	"strconv"

	"go-stock/backend/db"
	"go-stock/backend/models"
)

// cronTaskAIConfigRefKeys 任务参数中引用 AI 配置的键名。
//
// 与 backend/agent/cron_task_guard.go 的 cronTaskAIConfigRefKeys 保持同一份清单：
// 两处必须一致 —— 守卫负责「入库前拦截越权引用」，迁移负责「存量悬空引用归一」，
// 键名清单分叉会留下一批永远修不掉的存量行。
var cronTaskAIConfigRefKeys = []string{"aiConfigId", "ai_config_id"}

// MigrateCronTaskDanglingAIConfigRefs 把定时任务里悬空的 aiConfigId 归一为
// 该用户可用的第一个 AI 配置 ID。返回被改写的任务条数。
//
// 桌面端 main.go 与 Web 端 internal/migrations/web_migrations.go 两侧都调用
// （共用同一 stock.db，保证两侧数据状态一致）。
func MigrateCronTaskDanglingAIConfigRefs() (int, error) {
	if db.Dao == nil {
		return 0, nil
	}
	var tasks []*models.CronTask
	if err := db.Dao.Find(&tasks).Error; err != nil {
		return 0, err
	}
	fixed := 0
	for _, task := range tasks {
		if task == nil || task.Params == "" {
			continue
		}
		// 用 json.RawMessage 解析：未改动的字段保留**原始字节**，
		// 避免 map[string]any 把大整数转成 float64 造成精度漂移。
		var raw map[string]json.RawMessage
		if err := json.Unmarshal([]byte(task.Params), &raw); err != nil {
			continue
		}
		danglingKey := ""
		for _, key := range cronTaskAIConfigRefKeys {
			rawVal, ok := raw[key]
			if !ok {
				continue
			}
			var num float64
			if err := json.Unmarshal(rawVal, &num); err != nil {
				continue
			}
			id := int(num)
			if id <= 0 {
				continue
			}
			if _, resolved := ResolveAIConfigForUser(task.UserID, id); resolved {
				continue // 引用有效 → 不动
			}
			danglingKey = key
			break
		}
		if danglingKey == "" {
			continue
		}
		target := firstResolvableAIConfigID(task.UserID)
		if target <= 0 {
			// 该用户没有任何可解析的 AI 配置 → 保持原值（fail-closed）
			continue
		}
		raw[danglingKey] = json.RawMessage(strconv.Itoa(target))
		newParams, err := json.Marshal(raw)
		if err != nil {
			continue
		}
		if err := db.Dao.Model(&models.CronTask{}).
			Where("id = ?", task.ID).
			Update("params", string(newParams)).Error; err != nil {
			return fixed, err
		}
		fixed++
	}
	return fixed, nil
}

// firstResolvableAIConfigID 返回该用户运行时可解析的第一个 AI 配置 ID；没有则返回 0。
func firstResolvableAIConfigID(userID uint) int {
	for _, c := range ListAIConfigsForUser(userID) {
		if c == nil || c.ID == 0 {
			continue
		}
		if _, ok := ResolveAIConfigForUser(userID, int(c.ID)); ok {
			return int(c.ID)
		}
	}
	return 0
}
