package notify

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"
	"northstar/internal/trade"
)

type stubTransport func(*http.Request) (*http.Response, error)

func (f stubTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestDailyProviderReceipts(t *testing.T) {
	org := uuid.NewString()
	service, err := New(Config{Organization: org, EmailKey: "fixture-email", EmailFrom: "Northstar <reports@example.com>", EmailTo: "test@example.com",
		WhatsAppToken: "fixture-wa", WhatsAppPhoneID: "12345678", WhatsAppTo: "15550102345", WhatsAppTemplate: "daily_ready", WhatsAppLanguage: "en_US", GraphVersion: "v27.0"})
	if err != nil {
		t.Fatal(err)
	}
	d := trade.Delivery{Org: org, Day: "2026-12-20", Fills: 12, Realized: "32.07", Fees: "1.40"}
	for _, c := range []struct{ channel, url, id, key, payload string }{
		{"email", "https://api.resend.com/emails", "email-accepted", "fixture-email", `{"id":"email-accepted"}`},
		{"whatsapp", "https://graph.facebook.com/v27.0/12345678/messages", "wamid.test", "fixture-wa", `{"messages":[{"id":"wamid.test"}]}`},
	} {
		t.Run(c.channel, func(t *testing.T) {
			d.Channel = c.channel
			service.client.Transport = stubTransport(func(r *http.Request) (*http.Response, error) {
				if r.Method != "POST" || r.URL.String() != c.url || r.Header.Get("Authorization") != "Bearer "+c.key {
					t.Fatal("incorrect provider request")
				}
				if c.channel == "email" && !strings.HasSuffix(r.Header.Get("Idempotency-Key"), d.Day) {
					t.Fatal("missing idempotency key")
				}
				var data map[string]any
				if json.NewDecoder(r.Body).Decode(&data) != nil {
					t.Fatal("invalid payload")
				}
				if c.channel == "whatsapp" && data["type"] != "template" {
					t.Fatal("WhatsApp delivery requires a template")
				}
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(c.payload))}, nil
			})
			state, id := service.send(t.Context(), d)
			if state != "ACCEPTED" || id != c.id {
				t.Fatalf("provider acceptance not recorded: %s", state)
			}
		})
	}
	service.client.Transport = stubTransport(func(*http.Request) (*http.Response, error) { return nil, errors.New("simulated connection timeout") })
	if state, _ := service.send(t.Context(), d); state != "UNKNOWN" {
		t.Fatal("ambiguous delivery marked as successful")
	}
}
