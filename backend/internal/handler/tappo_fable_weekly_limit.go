package handler

import (
	"context"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

// tappoCheckFableWeekly 在 Fable 请求准入阶段校验订阅的个人 Fable 周子上限。
// 非 Fable 模型、无订阅或未配置上限时直接返回 nil；具体错误由调用方按现有
// billingErrorDetails 统一输出（429 + Retry-After）。
func (h *GatewayHandler) tappoCheckFableWeekly(ctx context.Context, subscription *service.UserSubscription, model string) error {
	if h == nil || h.billingCacheService == nil || subscription == nil {
		return nil
	}
	return h.billingCacheService.CheckFableWeeklyLimit(ctx, subscription, model)
}
