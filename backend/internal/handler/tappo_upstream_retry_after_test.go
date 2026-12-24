package handler

import (
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

func TestTappoUpstreamRetryAfterSeconds(t *testing.T) {
	if got := tappoUpstreamRetryAfterSeconds(nil); got != 0 {
		t.Fatalf("nil => %d want 0", got)
	}
	// 头部换算值优先
	e := &service.UpstreamFailoverError{StatusCode: 429, UpstreamRetryAfter: 90 * time.Second,
		ResponseBody: []byte(`{"error":{"details":{"retry_after_sec":135}}}`)}
	if got := tappoUpstreamRetryAfterSeconds(e); got != 90 {
		t.Fatalf("header => %d want 90", got)
	}
	// body details.retry_after_sec
	e2 := &service.UpstreamFailoverError{StatusCode: 429,
		ResponseBody: []byte(`{"error":{"details":{"retry_after_sec":135}}}`)}
	if got := tappoUpstreamRetryAfterSeconds(e2); got != 135 {
		t.Fatalf("body => %d want 135", got)
	}
	// 顶层 retry_after_sec
	e3 := &service.UpstreamFailoverError{StatusCode: 429, ResponseBody: []byte(`{"retry_after_sec":12}`)}
	if got := tappoUpstreamRetryAfterSeconds(e3); got != 12 {
		t.Fatalf("top => %d want 12", got)
	}
	// 无边信息
	e4 := &service.UpstreamFailoverError{StatusCode: 429, ResponseBody: []byte(`{}`)}
	if got := tappoUpstreamRetryAfterSeconds(e4); got != 0 {
		t.Fatalf("none => %d want 0", got)
	}
}
