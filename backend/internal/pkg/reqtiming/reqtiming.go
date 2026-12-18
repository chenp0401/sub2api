// Package reqtiming 记录网关请求的阶段耗时，供 http.access 日志输出排障字段。
package reqtiming

import (
	"time"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
)

const (
	keyBodyRead      = "tappo_req_body_read_ms"
	keyParse         = "tappo_req_parse_ms"
	keyForwardWait   = "tappo_req_forward_wait_ms"
	keyUpstream      = "tappo_req_upstream_ms"
	keyScheduleStart = "tappo_req_schedule_start"
	keyUpstreamStart = "tappo_req_upstream_start"
)

// SetBodyRead records the time spent reading the full request body.
func SetBodyRead(c *gin.Context, d time.Duration) {
	if c == nil {
		return
	}
	c.Set(keyBodyRead, d.Milliseconds())
}

// SetParse records the time from body read completion until scheduling starts.
func SetParse(c *gin.Context, d time.Duration) {
	if c == nil {
		return
	}
	c.Set(keyParse, d.Milliseconds())
}

// MarkScheduleStart marks the beginning of account selection and forwarding.
func MarkScheduleStart(c *gin.Context) {
	if c == nil {
		return
	}
	if _, ok := c.Get(keyScheduleStart); ok {
		return
	}
	c.Set(keyScheduleStart, time.Now())
}

// BeginUpstream marks the start of an upstream HTTP attempt. On the first call
// it records forward_wait_ms = time since MarkScheduleStart (account scheduling
// wait + local body rewrite/preparation + request construction).
func BeginUpstream(c *gin.Context) {
	if c == nil {
		return
	}
	now := time.Now()
	if _, ok := c.Get(keyForwardWait); !ok {
		if v, ok := c.Get(keyScheduleStart); ok {
			if t, ok := v.(time.Time); ok {
				c.Set(keyForwardWait, now.Sub(t).Milliseconds())
			}
		}
	}
	c.Set(keyUpstreamStart, now)
}

// EndUpstream accumulates upstream HTTP call duration (request body send plus
// waiting for response headers) across retry attempts.
func EndUpstream(c *gin.Context) {
	if c == nil {
		return
	}
	v, ok := c.Get(keyUpstreamStart)
	if !ok {
		return
	}
	start, ok := v.(time.Time)
	if !ok {
		return
	}
	d := time.Since(start).Milliseconds()
	if old, ok := c.Get(keyUpstream); ok {
		if prev, ok := old.(int64); ok {
			d += prev
		}
	}
	c.Set(keyUpstream, d)
}

// AppendLogFields appends recorded phase timings to access log fields.
func AppendLogFields(c *gin.Context, fields []zap.Field) []zap.Field {
	if c == nil {
		return fields
	}
	for _, item := range []struct {
		key  string
		name string
	}{
		{keyBodyRead, "body_read_ms"},
		{keyParse, "parse_ms"},
		{keyForwardWait, "forward_wait_ms"},
		{keyUpstream, "upstream_ms"},
	} {
		if v, ok := c.Get(item.key); ok {
			if ms, ok := v.(int64); ok {
				fields = append(fields, zap.Int64(item.name, ms))
			}
		}
	}
	return fields
}
