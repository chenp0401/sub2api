package handler

import (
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
