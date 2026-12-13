package assistant

// 044 批次：assistant 子包承接上游提示词/技能 CRUD，但 dev-web 的用户隔离
// 基础设施（ApplyUserFilter / FirstUserID）保留在 flat data 包（全仓唯一入口）。
// 本文件提供同包薄封装，使搬迁到 assistant 的隔离代码复用同一语义，
// 不复制过滤逻辑（遵守「ApplyUserFilter 唯一入口」纪律）。
import (
	"go-stock/backend/data"

	"gorm.io/gorm"
)

// applyUserFilter 与 data.ApplyUserFilter 同语义：userID>0 按归属过滤，0 不过滤（桌面端）。
func applyUserFilter(dbQuery *gorm.DB, userID uint) *gorm.DB {
	return data.ApplyUserFilter(dbQuery, userID)
}

// firstUserID 取变参 userID 首个值，无则 0。
func firstUserID(userID []uint) uint {
	return data.FirstUserID(userID)
}
