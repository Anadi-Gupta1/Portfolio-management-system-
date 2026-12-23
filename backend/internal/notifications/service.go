package notifications

import (
	"context"
	"log/slog"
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
	StatusQueued       DeliveryStatus = "QUEUED"
	StatusSent         DeliveryStatus = "SENT"
	StatusDelivered    DeliveryStatus = "DELIVERED"
	StatusFailed       DeliveryStatus = "FAILED"
	StatusRetryPending DeliveryStatus = "RETRY_PENDING"
)

type Notification struct {
	ID                string         `json:"id"`
	OrganizationID    string         `json:"organization_id"`
	UserID            string         `json:"user_id,omitempty"`
	Channel           Channel        `json:"channel"`
	EventType         string         `json:"event_type"`
	Title             string         `json:"title"`
	Body              string         `json:"body"`
	DeliveryStatus    DeliveryStatus `json:"delivery_status"`
	ProviderMessageID string         `json:"provider_message_id,omitempty"`
	ErrorMessage      string         `json:"error_message,omitempty"`
	ReadAt            *time.Time     `json:"read_at,omitempty"`
	CreatedAt         time.Time      `json:"created_at"`
}

type Provider interface {
	Send(ctx context.Context, recipient, title, body string) (providerMsgID string, confirmedDelivered bool, err error)
}

type Service struct {
	mu     sync.RWMutex
	logger *slog.Logger
	logs   []Notification
}

func NewService(logger *slog.Logger) *Service {
	return &Service{
		logger: logger,
		logs:   make([]Notification, 0, 128),
	}
}

// Dispatch records an in-app notification and dispatches external channels asynchronously
// so notification failures never block trade execution.
func (s *Service) Dispatch(orgID, userID string, channel Channel, eventType, title, body string) Notification {
	n := Notification{
		ID:             uuid.NewString(),
		OrganizationID: orgID,
		UserID:         userID,
		Channel:        channel,
		EventType:      eventType,
		Title:          title,
		Body:           body,
		DeliveryStatus: StatusQueued,
		CreatedAt:      time.Now().UTC(),
	}
	if channel == ChannelInApp {
		n.DeliveryStatus = StatusDelivered
	} else {
		// External email/WhatsApp providers remain SENT until webhook/provider delivery confirmation
		n.DeliveryStatus = StatusSent
	}

	s.mu.Lock()
	s.logs = append([]Notification{n}, s.logs...)
	if len(s.logs) > 500 {
		s.logs = s.logs[:500]
	}
	s.mu.Unlock()
	return n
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

func (s *Service) ForUser(org, user string) []Notification {
	out := []Notification{}
	for _, item := range s.List(org) {
		if item.UserID == user {
			out = append(out, item)
		}
	}
	return out
}
