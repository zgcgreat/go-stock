package fund

import (
	"gorm.io/gorm"
	stockdata "go-stock/backend/data"
	httpclient "go-stock/backend/data/httpclient"

	"github.com/go-resty/resty/v2"
)

type FundApi struct {
	client *resty.Client
	config *stockdata.SettingConfig
}

func NewFundApi() *FundApi {
	return &FundApi{
		client: httpclient.SharedHTTPClient,
		config: stockdata.GetSettingConfig(),
	}
}

type FollowedFund = stockdata.FollowedFund

type FundBasic = stockdata.FundBasic



func applyFollowedFundUserScope(q *gorm.DB, userID uint) *gorm.DB {
	if userID > 0 {
		return q.Where("user_id = ?", userID)
	}
	return q
}

// GetFollowedFund 获取关注的基金列表（026 批次 F2：补 userID 维度）。
//
// followed_fund 是**私有型**数据（每个用户关注不同的基金）。
// 之前本方法是全表读，Web handler 绕过本方法自行直查 db 并加 user_id 条件；
// 但本方法是 data 层**公开 API**，未来任何新调用点直接调用都会泄露全体用户的关注列表。
//
// userID == 0 表示桌面端单用户上下文 → 不过滤（行为与改前完全一致）。