package notify

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/mail"
	"regexp"
	"slices"
	"time"

	"github.com/google/uuid"
	"northstar/internal/trade"
)

var (
	digits       = regexp.MustCompile(`^[0-9]{5,25}$`)
	phone        = regexp.MustCompile(`^[1-9][0-9]{7,14}$`)
	graphVersion = regexp.MustCompile(`^v[0-9]{1,3}\.[0-9]{1,2}$`)
	template     = regexp.MustCompile(`^[a-z][a-z0-9_]{0,99}$`)
	language     = regexp.MustCompile(`^[a-z]{2,3}(_[A-Z]{2})?$`)
)

type Config struct {
	Organization                                                                                 string
	EmailKey, EmailFrom, EmailTo                                                                 string
	WhatsAppToken, WhatsAppPhoneID, WhatsAppTo, WhatsAppTemplate, WhatsAppLanguage, GraphVersion string
}

type Service struct {
	config   Config
	client   *http.Client
	channels []string
}

func New(c Config) (*Service, error) {
	service := &Service{config: c, client: &http.Client{Timeout: 8 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
	if c.Organization == "" {
		return service, nil
	}
	if _, err := uuid.Parse(c.Organization); err != nil {
		return nil, errors.New("notification workspace must be a UUID")
	}
	if c.EmailKey != "" || c.EmailTo != "" || c.EmailFrom != "" {
		_, fromErr := mail.ParseAddress(c.EmailFrom)
		to, toErr := mail.ParseAddress(c.EmailTo)
		if c.EmailKey == "" || fromErr != nil || toErr != nil || to.Address != c.EmailTo {
			return nil, errors.New("email delivery requires a provider key, verified sender and a single opted-in recipient")
		}
		service.channels = append(service.channels, "email")
	}
	if c.WhatsAppToken != "" || c.WhatsAppTo != "" || c.WhatsAppPhoneID != "" || c.WhatsAppTemplate != "" {
		if c.WhatsAppToken == "" || !digits.MatchString(c.WhatsAppPhoneID) || !phone.MatchString(c.WhatsAppTo) ||
			!template.MatchString(c.WhatsAppTemplate) || !language.MatchString(c.WhatsAppLanguage) || !graphVersion.MatchString(c.GraphVersion) {
			return nil, errors.New("WhatsApp delivery requires approved template, configured provider identifiers and an opted-in recipient")
		}
		service.channels = append(service.channels, "whatsapp")
	}
	if len(service.channels) == 0 {
		return nil, errors.New("notification workspace selected without a configured channel")
	}
	return service, nil
}

func (s *Service) Start(ctx context.Context, store *trade.Store, logger *slog.Logger) func() {
	ctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		timer := time.NewTicker(time.Minute)
		defer timer.Stop()
		for {
			if err := s.tick(ctx, store); err != nil && ctx.Err() == nil {
				logger.Warn("report delivery cycle failed")
			}
			select {
			case <-ctx.Done():
				return
			case <-timer.C:
			}
		}
	}()
	return func() { cancel(); <-done }
}

func (s *Service) tick(ctx context.Context, store *trade.Store) error {
	if err := store.ScheduleDaily(ctx, s.config.Organization, s.channels); err != nil {
		return err
	}
	if len(s.channels) == 0 {
		return nil
	}
	for range len(s.channels) {
		delivery, err := store.ReserveDelivery(ctx, s.config.Organization, s.channels)
		if err != nil || delivery.Day == "" {
			return err
		}
		state, id := s.send(ctx, delivery)
		// External acceptance does not prove delivery. An ambiguous timeout is
		// parked until an operator can verify it in the provider.
		if err = store.FinishDelivery(ctx, delivery, state, id); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) send(ctx context.Context, d trade.Delivery) (status, id string) {
	if d.Org != s.config.Organization || !slices.Contains(s.channels, d.Channel) {
		return "REJECTED", ""
	}
	var url, key string
	var data map[string]any
	if d.Channel == "email" {
		url, key = "https://api.resend.com/emails", s.config.EmailKey
		data = map[string]any{"from": s.config.EmailFrom, "to": []string{s.config.EmailTo},
			"subject": "Northstar paper report · " + d.Day,
			"text":    fmt.Sprintf("Paper trading summary for %s (Asia/Kolkata)\nFills: %d\nRealized P&L: %s USDT\nFees: %s USDT", d.Day, d.Fills, d.Realized, d.Fees)}
	} else {
		url = fmt.Sprintf("https://graph.facebook.com/%s/%s/messages", s.config.GraphVersion, s.config.WhatsAppPhoneID)
		key = s.config.WhatsAppToken
		data = map[string]any{"messaging_product": "whatsapp", "to": s.config.WhatsAppTo, "type": "template", "template": map[string]any{
			"name": s.config.WhatsAppTemplate, "language": map[string]string{"code": s.config.WhatsAppLanguage}}}
	}
	payload, err := json.Marshal(data)
	if err != nil {
		return "REJECTED", ""
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(payload))
	if err != nil {
		return "REJECTED", ""
	}
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("Content-Type", "application/json")
	if d.Channel == "email" {
		req.Header.Set("Idempotency-Key", "northstar-daily/"+d.Org+"/"+d.Day)
	}
	response, err := s.client.Do(req)
	if err != nil {
		return "UNKNOWN", ""
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusRequestTimeout || response.StatusCode == http.StatusConflict || response.StatusCode >= 500 {
		return "UNKNOWN", ""
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return "REJECTED", ""
	}
	var receipt struct {
		ID       string `json:"id"`
		Messages []struct {
			ID string `json:"id"`
		} `json:"messages"`
	}
	if json.NewDecoder(io.LimitReader(response.Body, 64<<10)).Decode(&receipt) != nil {
		return "UNKNOWN", ""
	}
	switch {
	case d.Channel == "email":
		id = receipt.ID
	case len(receipt.Messages) == 1:
		id = receipt.Messages[0].ID
	}
	if id == "" || len(id) > 256 {
		return "UNKNOWN", ""
	}
	return "ACCEPTED", id
}
