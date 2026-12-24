package handler

import (
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

func TestBillingErrorDetailsFableFiveHourMaps429(t *testing.T) {
	status, code, msg, retryAfter := billingErrorDetails(service.ErrFableFiveHourLimitExceeded)
	if status != 429 || code != "rate_limit_exceeded" || msg == "" || retryAfter <= 0 {
		t.Fatalf("got status=%d code=%s msg=%q retry=%d", status, code, msg, retryAfter)
	}
}
