package websocket

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
	"github.com/trading-platform/backend/internal/config"
	"github.com/trading-platform/backend/internal/middleware"
	"github.com/trading-platform/backend/internal/response"
)

type Event struct {
	Seq       uint64    `json:"seq"`
	OrgID     string    `json:"org_id"`
	ClientID  string    `json:"client_id,omitempty"`
	Type      string    `json:"type"`
	Payload   any       `json:"payload"`
	Timestamp time.Time `json:"timestamp"`
}

type clientConn struct {
	conn     *websocket.Conn
	orgID    string
	role     string
	clientID string
	send     chan []byte
}

type Hub struct {
	cfg      *config.Config
	logger   *slog.Logger
	upgrader websocket.Upgrader
	mu       sync.RWMutex
	clients  map[*clientConn]struct{}
	seq      atomic.Uint64
	history  []Event
}

func NewHub(cfg *config.Config, logger *slog.Logger) *Hub {
	allowed := make(map[string]bool)
	for _, o := range cfg.CORSAllowedOrigins {
		allowed[o] = true
	}
	return &Hub{
		cfg:     cfg,
		logger:  logger,
		clients: make(map[*clientConn]struct{}),
		history: make([]Event, 0, 200),
		upgrader: websocket.Upgrader{
			ReadBufferSize:  1024,
			WriteBufferSize: 4096,
			CheckOrigin: func(r *http.Request) bool {
				origin := r.Header.Get("Origin")
				return origin == "" || allowed[origin]
			},
		},
	}
}

// Broadcast sends an event only to authorized connections in the same organization
// (and if role == "client", only when event.ClientID matches their own clientID).
func (h *Hub) Broadcast(orgID, clientID, eventType string, payload any) {
	evt := Event{
		Seq:       h.seq.Add(1),
		OrgID:     orgID,
		ClientID:  clientID,
		Type:      eventType,
		Payload:   payload,
		Timestamp: time.Now().UTC(),
	}

	raw, err := json.Marshal(evt)
	if err != nil {
		return
	}

	h.mu.Lock()
	if len(h.history) >= 200 {
		h.history = h.history[1:]
	}
	h.history = append(h.history, evt)
	h.mu.Unlock()

	h.mu.RLock()
	defer h.mu.RUnlock()
	for c := range h.clients {
		if c.orgID != orgID {
			continue
		}
		if c.role == "client" && clientID != "" && c.clientID != clientID {
			continue
		}
		// Non-blocking send for backpressure safety
		select {
		case c.send <- raw:
		default:
			h.logger.Warn("ws_backpressure_drop", "org_id", orgID)
		}
	}
}

func (h *Hub) HandleWS(c *gin.Context) {
	token := c.Query("token")
	if token == "" {
		response.Error(c, http.StatusUnauthorized, "UNAUTHORIZED", "WebSocket token required")
		return
	}
	claims, err := middleware.VerifyToken(h.cfg, token)
	if err != nil {
		response.Error(c, http.StatusUnauthorized, "INVALID_TOKEN", "Invalid WebSocket token")
		return
	}

	conn, err := h.upgrader.Upgrade(c.Writer, c.Request, nil)
	if err != nil {
		return
	}

	cc := &clientConn{
		conn:     conn,
		orgID:    claims.OrgID,
		role:     claims.Role,
		clientID: claims.ClientID,
		send:     make(chan []byte, 64),
	}

	h.mu.Lock()
	h.clients[cc] = struct{}{}
	h.mu.Unlock()

	go h.writePump(cc)
	go h.readPump(cc)
}

func (h *Hub) writePump(cc *clientConn) {
	ticker := time.NewTicker(25 * time.Second)
	defer func() {
		ticker.Stop()
		_ = cc.conn.Close()
	}()

	for {
		select {
		case msg, ok := <-cc.send:
			_ = cc.conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
			if !ok {
				_ = cc.conn.WriteMessage(websocket.CloseMessage, []byte{})
				return
			}
			if err := cc.conn.WriteMessage(websocket.TextMessage, msg); err != nil {
				return
			}
		case <-ticker.C:
			_ = cc.conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
			if err := cc.conn.WriteMessage(websocket.PingMessage, nil); err != nil {
				return
			}
		}
	}
}

func (h *Hub) readPump(cc *clientConn) {
	defer func() {
		h.mu.Lock()
		delete(h.clients, cc)
		h.mu.Unlock()
		close(cc.send)
		_ = cc.conn.Close()
	}()

	cc.conn.SetReadLimit(4096)
	_ = cc.conn.SetReadDeadline(time.Now().Add(60 * time.Second))
	cc.conn.SetPongHandler(func(string) error {
		return cc.conn.SetReadDeadline(time.Now().Add(60 * time.Second))
	})

	for {
		if _, _, err := cc.conn.ReadMessage(); err != nil {
			return
		}
	}
}
