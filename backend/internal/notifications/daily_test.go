package notifications

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
)

type receiptTransport struct {
	status int
	data   string
}

func (r receiptTransport) RoundTrip(*http.Request) (*http.Response, error) {
	return &http.Response{StatusCode: r.status, Body: io.NopCloser(strings.NewReader(r.data))}, nil
}
func TestReceipts(t *testing.T) {
	t.Setenv("REPORT_EMAIL_FROM", "test@example.invalid")
	t.Setenv("RESEND_API_KEY", "fixture")
	t.Setenv("WHATSAPP_TOKEN", "fixture")
	t.Setenv("WHATSAPP_GRAPH_VERSION", "v1.0")
	t.Setenv("WHATSAPP_PHONE_ID", "1")
	t.Setenv("WHATSAPP_TEMPLATE", "fixture")
	for _, test := range []struct {
		channel Channel
		code    int
		body    string
		want    DeliveryStatus
	}{
		{ChannelEmail, 200, `{"id":"abc"}`, StatusAccepted}, {ChannelWhatsApp, 200, `{"messages":[{"id":"abc"}]}`, StatusAccepted}, {ChannelEmail, 200, "{}", StatusUnknown}, {ChannelEmail, 503, "", StatusUnknown}, {ChannelEmail, 429, "", StatusRetryPending}, {ChannelEmail, 400, "", StatusFailed},
	} {
		got, _ := send(context.Background(), &http.Client{Transport: receiptTransport{test.code, test.body}}, Notification{Channel: test.channel}, "fixture")
		if got != test.want {
			t.Fatal(got)
		}
	}
}
