package middleware

import (
	"github.com/trading-platform/backend/internal/config"
	"testing"
)

func TestDemoIdentityBoundary(t *testing.T) {
	for _, mode := range []config.TradingMode{config.ModeLive, config.ModePaper, config.ModeDemo} {
		cfg := &config.Config{TradingMode: mode}
		if LocalDemo(cfg) != (mode == config.ModeDemo) {
			t.Fatal(mode)
		}
		cfg.AppEnv = "production"
		if LocalDemo(cfg) {
			t.Fatal("production local authentication")
		}
	}
}
