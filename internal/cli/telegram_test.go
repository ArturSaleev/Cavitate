package cli

import (
	"context"
	"testing"
)

func TestTelegramGrantScope(t *testing.T) {
	ctx := WithTelegramGrant(t.Context(), 6, "publish", "42")
	if TelegramUpdate(context.WithoutCancel(ctx), 6, "publish") != "42" || TelegramUpdate(ctx, 7, "publish") != "" || TelegramUpdate(ctx, 6, "other") != "" || TelegramUpdate(t.Context(), 6, "publish") != "" {
		t.Fatal("wrong grant scope")
	}
}
