package service

import (
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
)

// TAPPO stream idle abort.
//
// Claude Code 2.1.354 has a fixed ~180s stream idle timeout that cannot be
// tuned (CLAUDE_STREAM_IDLE_TIMEOUT_MS is ignored). When the upstream stops
// sending real stream data, the client sits three minutes before giving up.
// Closing the downstream connection makes Claude Code re-issue the streaming
// request within about a second.
//
// vm2api (and sub2api itself) keep sending SSE keepalive frames while the
// upstream is quiet: "event: ping" bodies, SSE comments and empty noop
// content_block_delta frames. Those are heartbeats, not data, so they must
// not reset the watchdog.
const (
	tappoStreamIdleAbortEnv          = "TAPPO_STREAM_IDLE_ABORT_SECONDS"
	tappoStreamIdleAbortDefault      = 60
	tappoStreamIdleAbortTickInterval = 2 * time.Second
)

// tappoStreamIdleAbortInterval returns the upstream quiet window after which a
// streaming response is hard-aborted. 0 disables the watchdog.
func tappoStreamIdleAbortInterval() time.Duration {
	raw := strings.TrimSpace(os.Getenv(tappoStreamIdleAbortEnv))
	secs := tappoStreamIdleAbortDefault
	if raw != "" {
		if v, err := strconv.Atoi(raw); err == nil && v >= 0 {
			secs = v
		}
	}
	if secs <= 0 {
		return 0
	}
	return time.Duration(secs) * time.Second
}

// tappoStreamDataIsKeepalive reports whether a non-empty SSE data payload is
// only a heartbeat (ping / empty noop delta) and therefore should not count as
// upstream data.
func tappoStreamDataIsKeepalive(data string) bool {
	ty := gjson.Get(data, "type").String()
	if ty == "ping" {
		return true
	}
	if ty == "content_block_delta" {
		delta := gjson.Get(data, "delta")
		switch delta.Get("type").String() {
		case "text_delta":
			return delta.Get("text").String() == ""
		case "thinking_delta":
			return delta.Get("thinking").String() == ""
		case "input_json_delta":
			return delta.Get("partial_json").String() == ""
		}
	}
	return false
}

// tappoAbortDownstreamConnection forcibly closes the client connection without
// writing any terminal SSE event, so the client sees a dropped stream (Claude
// Code retries a dropped stream by itself).
func tappoAbortDownstreamConnection(c *gin.Context, w http.ResponseWriter) bool {
	var hj http.Hijacker
	if h, ok := w.(http.Hijacker); ok {
		hj = h
	} else if c != nil {
		if h, ok := c.Writer.(http.Hijacker); ok {
			hj = h
		}
	}
	if hj == nil {
		return false
	}
	conn, _, err := hj.Hijack()
	if err != nil {
		return false
	}
	_ = conn.Close()
	return true
}
