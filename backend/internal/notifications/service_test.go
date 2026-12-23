package notifications_test

import (
	"io"
	"log/slog"
	"testing"

	"github.com/trading-platform/backend/internal/notifications"
)

func TestNotificationService_DedupAndOptIn(t *testing.T) {
	svc := notifications.NewService(slog.New(slog.NewTextHandler(io.Discard, nil)))

	n1 := svc.DispatchWithDedup("org-1", "u-1", "dedup-1", notifications.ChannelInApp, "ORDER_FILLED", "Filled", "Order filled")
	if n1.DeliveryStatus != notifications.StatusDelivered {
		t.Fatalf("expected IN_APP DELIVERED, got %s", n1.DeliveryStatus)
	}
	// Duplicate dedup key must not append a second record
	_ = svc.DispatchWithDedup("org-1", "u-1", "dedup-1", notifications.ChannelInApp, "ORDER_FILLED", "Filled", "Order filled")
	if got := len(svc.List("org-1")); got != 1 {
		t.Fatalf("expected 1 deduplicated notification, got %d", got)
	}

	svc.SetRecipientOptIn("org-1", "u-1", notifications.ChannelEmail, "trader@example.com")
	n2 := svc.DispatchWithDedup("org-1", "u-1", "dedup-email-1", notifications.ChannelEmail, "DAILY_REPORT", "Daily", "Summary")
	if n2.Recipient != "trader@example.com" {
		t.Fatalf("expected opted-in recipient trader@example.com, got %q", n2.Recipient)
	}
}
