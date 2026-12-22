package shark

import (
	"io"
	"net/http"
	"strings"
	"testing"
)

type transport func(*http.Request) (*http.Response, error)

func (f transport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestTickerRequest(t *testing.T) {
	client := NewPublic()
	client.client.Transport = transport(func(r *http.Request) (*http.Response, error) {
		if r.Method != "GET" || r.URL.String() != "https://api.sharkexchange.in/v1/market/ticker24Hr/BTCINR" || r.Header.Get("api-key") != "" {
			t.Fatalf("unexpected public ticker request %s %s", r.Method, r.URL)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"symbol":"BTCINR"}`))}, nil
	})
	if _, err := client.Ticker(t.Context(), "BTCINR"); err != nil {
		t.Fatal(err)
	}
	if _, err := client.Ticker(t.Context(), "BTC/INR"); err == nil {
		t.Fatal("accepted malformed symbol")
	}
}
