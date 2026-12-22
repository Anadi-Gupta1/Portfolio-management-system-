package exchanges_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/trading-platform/backend/internal/exchanges"
)

func TestBinanceAdapter_RejectsWithdrawalEnabledKey(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/sapi/v1/account/apiRestrictions" {
			http.NotFound(w, r)
			return
		}
		if r.Header.Get("X-MBX-APIKEY") == "" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"enableReading":true,"enableSpotAndMarginTrading":true,"enableWithdrawals":true}`))
	}))
	defer srv.Close()

	adapter := exchanges.NewBinanceAdapter(srv.URL, 2*time.Second)
	perm, wdDisabled, err := adapter.ValidateCredentials(context.Background(), exchanges.Credentials{
		APIKey:    "test-binance-key",
		APISecret: "test-binance-secret",
	})
	if err == nil || wdDisabled || perm != "WITHDRAWAL_ENABLED_REJECTED" {
		t.Fatalf("expected WITHDRAWAL_ENABLED_REJECTED, got perm=%s wdDisabled=%v err=%v", perm, wdDisabled, err)
	}
}

func TestBybitAdapter_ValidatesReadTradeNoWithdraw(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v5/user/query-api" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"retCode":0,"retMsg":"OK","result":{"readOnly":0,"permissions":{"Wallet":["AccountTransfer"],"ContractTrade":["Order"],"Spot":[]}}}`))
	}))
	defer srv.Close()

	adapter := exchanges.NewBybitAdapter(srv.URL, 2*time.Second)
	perm, wdDisabled, err := adapter.ValidateCredentials(context.Background(), exchanges.Credentials{
		APIKey:    "test-bybit-key",
		APISecret: "test-bybit-secret",
	})
	if err != nil || !wdDisabled || perm != "READ_TRADE" {
		t.Fatalf("expected READ_TRADE with wdDisabled=true, got perm=%s wdDisabled=%v err=%v", perm, wdDisabled, err)
	}
}

func TestOKXAdapter_RequiresPassphrase(t *testing.T) {
	adapter := exchanges.NewOKXAdapter("http://127.0.0.1:1", 2*time.Second)
	_, _, err := adapter.ValidateCredentials(context.Background(), exchanges.Credentials{
		APIKey:    "test-okx-key",
		APISecret: "test-okx-secret",
	})
	if err == nil {
		t.Fatal("expected OKX ValidateCredentials to fail when passphrase is missing")
	}
}
