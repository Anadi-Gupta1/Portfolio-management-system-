package config

import "testing"

func TestModeGuards(t *testing.T) {
	for _, tc := range []struct {
		mode, flag string
		want       TradingMode
	}{
		{"", "", ModeDemo}, {" demo ", "false", ModeDemo}, {"paper", "false", ModePaper}, {"LiVe", "", ""}, {"live", "false", ""}, {"LIVE", "unexpected", ""}, {"unknown", "false", ""},
	} {
		t.Run(tc.mode+"_"+tc.flag, func(t *testing.T) {
			t.Setenv("TRADING_MODE", tc.mode)
			t.Setenv("LIVE_TRADING_ENABLED", tc.flag)
			cfg, err := Load()
			if tc.want == "" {
				if err == nil || cfg != nil {
					t.Fatal("unsafe configuration accepted")
				}
				return
			}
			if err != nil || cfg.TradingMode != tc.want || cfg.LiveTradingEnabled {
				t.Fatal("unexpected trading mode")
			}
		})
	}
}

func TestDeltaOptIn(t *testing.T) {
	t.Setenv("TRADING_MODE", "LIVE")
	t.Setenv("LIVE_TRADING_ENABLED", "true")
	t.Setenv("DELTA_INDIA_LIVE_ENABLED", "false")
	if c, err := Load(); err != nil || c.DeltaIndiaLiveEnabled {
		t.Fatal("unexpected opt-in")
	}
	t.Setenv("DELTA_INDIA_LIVE_ENABLED", "true")
	t.Setenv("DELTA_INDIA_APPROVAL_FILE", "")
	if _, err := Load(); err == nil {
		t.Fatal("missing approvals")
	}
	t.Setenv("DELTA_INDIA_APPROVAL_FILE", "/fixture")
	if c, err := Load(); err != nil || !c.DeltaIndiaLiveEnabled {
		t.Fatal(err)
	}
	t.Setenv("TRADING_MODE", "PAPER")
	if c, err := Load(); err != nil || c.DeltaIndiaLiveEnabled {
		t.Fatal("paper must stay isolated")
	}
}
