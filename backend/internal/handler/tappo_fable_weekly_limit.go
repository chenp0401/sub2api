package handler

import (
	"context"
	"strconv"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

// checkTappoFableWeeklyLimit 在 Anthropic 请求进入并发槽/转发前校验订阅的 Fable 专属周限额。
// 非 Fable 模型、无订阅或未配置限额时直接放行。
func (h *GatewayHandler) checkTappoFableWeeklyLimit(c *gin.Context, subscription *service.UserSubscription, model string) bool {
	if h == nil || h.billingCacheService == nil || subscription == nil {
		return true
	}
	if err := h.billingCacheService.CheckTappoFableWeeklyLimit(c.Request.Context(), subscription, model); err != nil {
		status, code, message, retryAfter := billingErrorDetails(err)
		if retryAfter > 0 {
			c.Header("Retry-After", strconv.Itoa(retryAfter))
		}
		h.errorResponse(c, status, code, message)
		return false
	}
	return true
}

// checkTappoFableFiveHourLimit 校验订阅的 Fable 专属 5 小时限额（仅 Fable 模型；非 Fable/无订阅/未配置直接放行）。
func (h *GatewayHandler) checkTappoFableFiveHourLimit(c *gin.Context, subscription *service.UserSubscription, model string) bool {
	if h == nil || h.billingCacheService == nil || subscription == nil {
		return true
	}
	if err := h.billingCacheService.CheckTappoFableFiveHourLimit(c.Request.Context(), subscription, model); err != nil {
		status, code, message, retryAfter := billingErrorDetails(err)
		if retryAfter > 0 {
			c.Header("Retry-After", strconv.Itoa(retryAfter))
		}
		h.errorResponse(c, status, code, message)
		return false
	}
	return true
}

// checkTappoNonFableWeeklyLimit 校验非 Fable 模型的周限额（= 总量周限额 − Fable 周限额）。
// Fable 模型、无订阅或未配置限额时直接放行。
func (h *GatewayHandler) checkTappoNonFableWeeklyLimit(c *gin.Context, subscription *service.UserSubscription, model string) bool {
	if h == nil || h.billingCacheService == nil || subscription == nil {
		return true
	}
	if err := h.billingCacheService.CheckTappoNonFableWeeklyLimit(c.Request.Context(), subscription, model); err != nil {
		status, code, message, retryAfter := billingErrorDetails(err)
		if retryAfter > 0 {
			c.Header("Retry-After", strconv.Itoa(retryAfter))
		}
		h.errorResponse(c, status, code, message)
		return false
	}
	return true
}

// checkTappoNonFableFiveHourLimit 校验非 Fable 模型的 5 小时限额（= 总量 5 小时限额 − Fable 5 小时限额）。
// Fable 模型、无订阅或未配置限额时直接放行。
func (h *GatewayHandler) checkTappoNonFableFiveHourLimit(c *gin.Context, subscription *service.UserSubscription, model string) bool {
	if h == nil || h.billingCacheService == nil || subscription == nil {
		return true
	}
	if err := h.billingCacheService.CheckTappoNonFableFiveHourLimit(c.Request.Context(), subscription, model); err != nil {
		status, code, message, retryAfter := billingErrorDetails(err)
		if retryAfter > 0 {
			c.Header("Retry-After", strconv.Itoa(retryAfter))
		}
		h.errorResponse(c, status, code, message)
		return false
	}
	return true
}

// checkTappoSeriesQuota 按模型所属系列（Fable / 非 Fable）校验订阅的周 / 5 小时分池限额。
// 供 /v1/chat/completions、/v1/responses 等非 /v1/messages 入口复用（tappo.6 补齐绕过面）。
// respond 传各入口自己的错误输出函数；返回 false 表示已写出错误响应，调用方应直接 return。
func (h *GatewayHandler) checkTappoSeriesQuota(
	c *gin.Context,
	subscription *service.UserSubscription,
	model string,
	respond func(c *gin.Context, status int, code, message string),
) bool {
	if h == nil || h.billingCacheService == nil || subscription == nil {
		return true
	}
	ctx := c.Request.Context()
	checks := []func(ctx context.Context, sub *service.UserSubscription, model string) error{
		h.billingCacheService.CheckTappoFableWeeklyLimit,
		h.billingCacheService.CheckTappoFableFiveHourLimit,
		h.billingCacheService.CheckTappoNonFableWeeklyLimit,
		h.billingCacheService.CheckTappoNonFableFiveHourLimit,
	}
	for _, check := range checks {
		if err := check(ctx, subscription, model); err != nil {
			status, code, message, retryAfter := billingErrorDetails(err)
			if retryAfter > 0 {
				c.Header("Retry-After", strconv.Itoa(retryAfter))
			}
			respond(c, status, code, message)
			return false
		}
	}
	return true
}
