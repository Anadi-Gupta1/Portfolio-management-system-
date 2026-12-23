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
