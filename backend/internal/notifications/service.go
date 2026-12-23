package notifications

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/google/uuid"
)

type Channel string

const (
	ChannelInApp    Channel = "IN_APP"
	ChannelEmail    Channel = "EMAIL"
	ChannelWhatsApp Channel = "WHATSAPP"
)

type DeliveryStatus string

const (
	StatusQueued           DeliveryStatus = "QUEUED"
	StatusProviderAccepted DeliveryStatus = "PROVIDER_ACCEPTED"
	StatusSent             DeliveryStatus = "SENT"
	StatusDelivered        DeliveryStatus = "DELIVERED"
	StatusFailed           DeliveryStatus = "FAILED"
	StatusRetryPending     DeliveryStatus = "RETRY_PENDING"
	StatusDeliveryUnknown  DeliveryStatus = "DELIVERY_UNKNOWN"
)

type Notification struct {
	ID                string         `json:"id"`
	OrganizationID    string         `json:"organization_id"`
	UserID            string         `json:"user_id,omitempty"`
	DedupKey          string         `json:"dedup_key,omitempty"`
	Channel           Channel        `json:"channel"`
	EventType         string         `json:"event_type"`
	Recipient         string         `json:"recipient,omitempty"`
	Title             string         `json:"title"`
	Body              string         `json:"body"`
	DeliveryStatus    DeliveryStatus `json:"delivery_status"`
	ProviderMessageID string         `json:"provider_message_id,omitempty"`
	RetryCount        int            `json:"retry_count"`
	ErrorMessage      string         `json:"error_message,omitempty"`
	ReadAt            *time.Time     `json:"read_at,omitempty"`
	CreatedAt         time.Time      `json:"created_at"`
}

type ProviderConfig struct {
	EmailAPIKey           string
	EmailFrom             string
	WhatsAppAPIToken      string
	WhatsAppPhoneNumberID string
	WhatsAppAPIURL        string
}

type Service struct {
	mu       sync.RWMutex
	logger   *slog.Logger
	cfg      ProviderConfig
	client   *http.Client
	logs     []Notification
	dedupSet map[string]struct{}
	optIn    map[string]map[Channel]string // orgID:userID -> channel -> recipient
}

func NewService(logger *slog.Logger) *Service {
	return &Service{
		logger: logger,
		client: &http.Client{
			Timeout: 8 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
		logs:     make([]Notification, 0, 128),
		dedupSet: make(map[string]struct{}),
		optIn:    make(map[string]map[Channel]string),
	}
}

func (s *Service) ConfigureProviders(cfg ProviderConfig) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cfg = cfg
}

// SetRecipientOptIn registers an explicit opt-in recipient for EMAIL or WHATSAPP delivery.
func (s *Service) SetRecipientOptIn(orgID, userID string, channel Channel, recipient string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	k := orgID + ":" + userID
	if s.optIn[k] == nil {
		s.optIn[k] = make(map[Channel]string)
	}
	if recipient == "" {
		delete(s.optIn[k], channel)
	} else {
		s.optIn[k][channel] = recipient
	}
}

// Dispatch records an in-app notification and dispatches external channels asynchronously
// so notification failures never block trade execution.
func (s *Service) Dispatch(orgID, userID string, channel Channel, eventType, title, body string) Notification {
	return s.DispatchWithDedup(orgID, userID, "", channel, eventType, title, body)
}

// DispatchWithDedup prevents duplicate notification delivery for the same (orgID, dedupKey, channel).
func (s *Service) DispatchWithDedup(orgID, userID, dedupKey string, channel Channel, eventType, title, body string) Notification {
	s.mu.Lock()
	if dedupKey != "" {
		dk := orgID + ":" + dedupKey + ":" + string(channel)
		if _, exists := s.dedupSet[dk]; exists {
			s.mu.Unlock()
			return Notification{OrganizationID: orgID, DedupKey: dedupKey, Channel: channel, DeliveryStatus: StatusDelivered}
		}
		s.dedupSet[dk] = struct{}{}
	}
	recipient := ""
	if recs, ok := s.optIn[orgID+":"+userID]; ok {
		recipient = recs[channel]
	}
	cfg := s.cfg
	s.mu.Unlock()

	n := Notification{
		ID:             uuid.NewString(),
		OrganizationID: orgID,
		UserID:         userID,
		DedupKey:       dedupKey,
		Channel:        channel,
		EventType:      eventType,
		Recipient:      recipient,
		Title:          title,
		Body:           body,
		DeliveryStatus: StatusQueued,
		CreatedAt:      time.Now().UTC(),
	}
	if channel == ChannelInApp {
		n.DeliveryStatus = StatusDelivered
	}

	s.mu.Lock()
	s.logs = append([]Notification{n}, s.logs...)
	if len(s.logs) > 500 {
		s.logs = s.logs[:500]
	}
	s.mu.Unlock()

	if channel != ChannelInApp {
		go s.deliverAsync(n.ID, channel, recipient, title, body, cfg)
	}
	return n
}

func (s *Service) deliverAsync(id string, channel Channel, recipient, title, body string, cfg ProviderConfig) {
	if recipient == "" {
		s.updateDeliveryStatus(id, StatusFailed, "", "no opted-in recipient configured")
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()

	switch channel {
	case ChannelEmail:
		if cfg.EmailAPIKey == "" || cfg.EmailFrom == "" {
			s.updateDeliveryStatus(id, StatusRetryPending, "", "email provider not configured")
			return
		}
		payload, _ := json.Marshal(map[string]any{
			"from":    cfg.EmailFrom,
			"to":      []string{recipient},
			"subject": title,
			"text":    body,
		})
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://api.resend.com/emails", bytes.NewReader(payload))
		if err != nil {
			s.updateDeliveryStatus(id, StatusFailed, "", err.Error())
			return
		}
		req.Header.Set("Authorization", "Bearer "+cfg.EmailAPIKey)
		req.Header.Set("Content-Type", "application/json")
		resp, err := s.client.Do(req)
		if err != nil {
			s.updateDeliveryStatus(id, StatusDeliveryUnknown, "", err.Error())
			return
		}
		defer resp.Body.Close()
		var out struct {
			ID string `json:"id"`
		}
		_ = json.NewDecoder(resp.Body).Decode(&out)
		if resp.StatusCode >= 200 && resp.StatusCode < 300 {
			s.updateDeliveryStatus(id, StatusProviderAccepted, out.ID, "")
		} else if resp.StatusCode >= 500 || resp.StatusCode == http.StatusTooManyRequests {
			s.updateDeliveryStatus(id, StatusRetryPending, out.ID, fmt.Sprintf("HTTP %d", resp.StatusCode))
		} else {
			s.updateDeliveryStatus(id, StatusFailed, out.ID, fmt.Sprintf("HTTP %d", resp.StatusCode))
		}

	case ChannelWhatsApp:
		if cfg.WhatsAppAPIToken == "" || cfg.WhatsAppPhoneNumberID == "" {
			s.updateDeliveryStatus(id, StatusRetryPending, "", "whatsapp provider not configured")
			return
		}
		apiURL := fmt.Sprintf("%s/%s/messages", cfg.WhatsAppAPIURL, cfg.WhatsAppPhoneNumberID)
		payload, _ := json.Marshal(map[string]any{
			"messaging_product": "whatsapp",
			"to":                recipient,
			"type":              "text",
			"text":              map[string]string{"body": title + ": " + body},
		})
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, apiURL, bytes.NewReader(payload))
		if err != nil {
			s.updateDeliveryStatus(id, StatusFailed, "", err.Error())
			return
		}
		req.Header.Set("Authorization", "Bearer "+cfg.WhatsAppAPIToken)
		req.Header.Set("Content-Type", "application/json")
		resp, err := s.client.Do(req)
		if err != nil {
			s.updateDeliveryStatus(id, StatusDeliveryUnknown, "", err.Error())
			return
		}
		defer resp.Body.Close()
		if resp.StatusCode >= 200 && resp.StatusCode < 300 {
			s.updateDeliveryStatus(id, StatusProviderAccepted, "", "")
		} else {
			s.updateDeliveryStatus(id, StatusRetryPending, "", fmt.Sprintf("HTTP %d", resp.StatusCode))
		}
	}
}

func (s *Service) updateDeliveryStatus(id string, status DeliveryStatus, msgID, errMsg string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.logs {
		if s.logs[i].ID == id {
			s.logs[i].DeliveryStatus = status
			if msgID != "" {
				s.logs[i].ProviderMessageID = msgID
			}
			s.logs[i].ErrorMessage = errMsg
			if status == StatusRetryPending || status == StatusFailed {
				s.logs[i].RetryCount++
			}
			break
		}
	}
}

func (s *Service) List(orgID string) []Notification {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]Notification, 0)
	for _, n := range s.logs {
		if n.OrganizationID == orgID {
			out = append(out, n)
		}
	}
	return out
}
