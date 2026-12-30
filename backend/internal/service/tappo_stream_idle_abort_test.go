package service

import (
	"testing"
	"time"
)

func TestTappoStreamDataIsKeepalive(t *testing.T) {
	cases := []struct {
		data string
		want bool
	}{
		{`{"type":"ping"}`, true},
		{`{"type":"content_block_delta","index":1,"delta":{"type":"text_delta","text":""}}`, true},
		{`{"type":"content_block_delta","index":1,"delta":{"type":"thinking_delta","thinking":""}}`, true},
		{`{"type":"content_block_delta","index":1,"delta":{"type":"input_json_delta","partial_json":""}}`, true},
		{`{"type":"content_block_delta","index":1,"delta":{"type":"text_delta","text":"hi"}}`, false},
		{`{"type":"message_start","message":{"id":"msg_1"}}`, false},
		{`{"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`, false},
		{`[DONE]`, false},
	}
	for _, c := range cases {
		if got := tappoStreamDataIsKeepalive(c.data); got != c.want {
			t.Fatalf("tappoStreamDataIsKeepalive(%q) = %v, want %v", c.data, got, c.want)
		}
	}
}

func TestTappoStreamIdleAbortInterval(t *testing.T) {
	t.Setenv(tappoStreamIdleAbortEnv, "")
	if got := tappoStreamIdleAbortInterval(); got != 60*time.Second {
		t.Fatalf("default = %s, want 60s", got)
	}
	t.Setenv(tappoStreamIdleAbortEnv, "45")
	if got := tappoStreamIdleAbortInterval(); got != 45*time.Second {
		t.Fatalf("env 45 = %s, want 45s", got)
	}
	t.Setenv(tappoStreamIdleAbortEnv, "0")
	if got := tappoStreamIdleAbortInterval(); got != 0 {
		t.Fatalf("env 0 = %s, want 0", got)
	}
	t.Setenv(tappoStreamIdleAbortEnv, "junk")
	if got := tappoStreamIdleAbortInterval(); got != 60*time.Second {
		t.Fatalf("junk = %s, want 60s", got)
	}
}
