package exchanges

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"
)

func TestSharkReadAndWalletEvidence(t *testing.T) {
	for _, tc := range []struct {
		name, body       string
		invalid, unknown bool
	}{
		{"available", `{"marginAsset":"USDT","availableBalance":"25.75"}`, false, false},
		{"known zero", `{"marginAsset":"USDT","availableBalance":0}`, false, false},
		{"wallet only", `{"marginAsset":"USDT","walletBalance":"99"}`, false, true},
		{"negative", `{"marginAsset":"USDT","availableBalance":"-1"}`, true, false},
		{"missing", `{"marginAsset":"USDT"}`, true, false},
		{"wrong currency", `{"marginAsset":"USD","availableBalance":"1"}`, true, false},
		{"malformed", `{`, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != "GET" {
					t.Error("unexpected write")
					w.WriteHeader(405)
					return
				}
				switch r.URL.Path {
				case "/v1/order/open-orders":
					w.Write([]byte("[]"))
				case "/v1/wallet/futures-wallet/details":
					w.Write([]byte(tc.body))
				default:
					t.Error("unexpected path")
					w.WriteHeader(404)
				}
			}))
			defer srv.Close()
			a := NewSharkAdapter(srv.URL, time.Second)
			c := Credentials{APIKey: "fixture", APISecret: "fixture"}
			ctx := context.Background()
			if perm, safe, err := a.ValidateCredentials(ctx, c); err != nil || perm != "UNKNOWN" || safe {
				t.Fatal("read access promoted")
			}
			if perm, safe, err := a.ValidateMasterReadCredentials(ctx, c); err != nil || perm != "READ_ONLY" || safe {
				t.Fatal("wrong master evidence")
			}
			rows, err := a.GetBalances(ctx, c)
			if (err != nil) != tc.invalid {
				t.Fatal(err)
			}
			if !tc.invalid && (len(rows) != 1 || rows[0].Unavailable != tc.unknown || rows[0].Asset != "USDT") {
				t.Fatal(rows)
			}
			if tc.name == "available" && rows[0].Available.String() != "25.75" {
				t.Fatal("balance precision")
			}
		})
	}
}

func TestSharkStatusUnavailable(t *testing.T) {
	for _, code := range []int{401, 403, 404, 408, 429, 500, 503} {
		t.Run(strconv.Itoa(code), func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != "GET" || r.URL.Path != "/v1/order/existing" {
					t.Error("unexpected request")
				}
				w.WriteHeader(code)
			}))
			defer srv.Close()
			a := NewSharkAdapter(srv.URL, time.Second)
			r, e := a.GetOrderStatus(context.Background(), Credentials{}, "BTC/USDT", "existing", "local")
			if e != ErrTimeoutUnknown || r != nil {
				t.Fatal("unverified outcome treated as final")
			}
		})
	}
}
