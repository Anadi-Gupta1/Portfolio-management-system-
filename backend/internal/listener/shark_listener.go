package listener

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"math/rand"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
	"github.com/shopspring/decimal"
	"github.com/trading-platform/backend/internal/exchanges"
)

// ReplicationPolicy controls whether client copy orders trigger on Master fill deltas
// or immediately on Master order acceptance.
type ReplicationPolicy string

const (
	PolicyOnFill   ReplicationPolicy = "ON_FILL"
	PolicyOnAccept ReplicationPolicy = "ON_ACCEPT"
)

// Documented event source channels (must match database CHECK constraint).
const (
	SourceChannelSocketIO           = "SOCKET_IO"
	SourceChannelRESTReconciliation = "REST_RECONCILIATION"
)

// Explicit listener connection lifecycle states.
const (
	StateDisconnected         = "DISCONNECTED"
	StateConnecting           = "CONNECTING"
	StateTransportConnected   = "TRANSPORT_CONNECTED"
	StateNamespaceConnected   = "NAMESPACE_CONNECTED"
	StatePrivateEventReceived = "PRIVATE_EVENT_RECEIVED"
	StateEventPersisted       = "EVENT_PERSISTED"
	StateReconnecting         = "RECONNECTING"
	StateListenerError        = "LISTENER_ERROR"
)
const (
	EventNewOrder             = "newOrder"
	EventOrderFilled          = "orderFilled"
	EventOrderPartiallyFilled = "orderPartiallyFilled"
	EventOrderCancelled       = "orderCancelled"
	EventOrderFailed          = "orderFailed"
	EventUpdateOrder          = "updateOrder"
	EventNewTrade             = "newTrade"
	EventNewPosition          = "newPosition"
	EventUpdatePosition       = "updatePosition"
	EventClosePosition        = "closePosition"
	EventSessionExpired       = "sessionExpired"
)

// DetectedMasterEvent represents a normalized, deduplicated Master order/fill/cancel/exit event
// carrying explicit organization and master connection context (never hardcoded).
type DetectedMasterEvent struct {
	OrganizationID     string            `json:"organization_id"`
	MasterConnectionID string            `json:"master_connection_id"`
	EventID            string            `json:"event_id"`
	DedupKey           string            `json:"dedup_key"`
	EventType          string            `json:"event_type"`
	ExchangeCode       string            `json:"exchange_code"`
	ExchangeOrderID    string            `json:"exchange_order_id"`
	ExchangeTradeID    string            `json:"exchange_trade_id,omitempty"`
	Symbol             string            `json:"symbol"`
	MarketType         string            `json:"market_type"` // SPOT | FUTURES
	Side               string            `json:"side"`        // BUY | SELL
	OrderType          string            `json:"order_type"`  // MARKET | LIMIT
	LimitPrice         *decimal.Decimal  `json:"limit_price,omitempty"`
	ReduceOnly         bool              `json:"reduce_only"`
	PositionSide       string            `json:"position_side,omitempty"` // LONG | SHORT
	OrderStatus        string            `json:"order_status"`            // ACCEPTED | PARTIALLY_FILLED | FILLED | CANCELLED | REJECTED
	TotalQty           decimal.Decimal   `json:"total_qty"`
	FilledQty          decimal.Decimal   `json:"filled_qty"`
	PreviousCopiedQty  decimal.Decimal   `json:"previous_copied_qty"`
	DeltaCopyQty       decimal.Decimal   `json:"delta_copy_qty"`
	AvgFillPrice       decimal.Decimal   `json:"avg_fill_price"`
	CopyPolicy         ReplicationPolicy `json:"copy_policy"`
	CancelRemaining    bool              `json:"cancel_remaining"`
	SourceChannel      string            `json:"source_channel"` // SOCKET_IO | REST_RECONCILIATION
	DetectedAt         time.Time         `json:"detected_at"`
}

type ListenerStatus struct {
	WSStatus             string     `json:"ws_status"`
	ConnectionState      string     `json:"connection_state"`
	Protocol             string     `json:"protocol"`
	Namespace            string     `json:"namespace,omitempty"`
	StreamPath           string     `json:"stream_path,omitempty"`
	ReconnectCount       int        `json:"reconnect_count"`
	LastCursor           string     `json:"last_cursor"`
	LastHeartbeat        *time.Time `json:"last_heartbeat,omitempty"`
	LastListenKeyRenewAt *time.Time `json:"last_listen_key_renew_at,omitempty"`
	LastEventType        string     `json:"last_event_type,omitempty"`
	LastError            string     `json:"last_error,omitempty"`
	TransportConnected   bool       `json:"transport_connected"`
	NamespaceConnected   bool       `json:"namespace_connected"`
	PrivateEventReceived bool       `json:"private_event_received"`
	EventPersisted       bool       `json:"event_persisted"`
	EventsConfirmed      bool       `json:"events_confirmed"`
}

// MasterPositionSnapshot represents normalized master position state from newPosition/updatePosition/closePosition.
type MasterPositionSnapshot struct {
	OrganizationID     string          `json:"organization_id"`
	MasterConnectionID string          `json:"master_connection_id"`
	PositionID         string          `json:"position_id"`
	Symbol             string          `json:"symbol"`
	MarketType         string          `json:"market_type"`
	PositionSide       string          `json:"position_side"` // LONG | SHORT
	Quantity           decimal.Decimal `json:"quantity"`
	EntryPrice         decimal.Decimal `json:"entry_price"`
	MarkPrice          decimal.Decimal `json:"mark_price"`
	Status             string          `json:"status"` // OPEN | CLOSED
	UpdatedAt          time.Time       `json:"updated_at"`
}

// DurableEventStore abstracts PostgreSQL persistence for durable cursor & idempotent delta tracking.
type DurableEventStore interface {
	ComputeDeltaAndPersistMasterEvent(ctx context.Context, evt *DetectedMasterEvent) (shouldDispatch bool, err error)
	UpdateMasterCursor(ctx context.Context, orgID, connID, wsStatus, cursor string, reconnectInc int) error
}

// EventHandler receives persisted, deduplicated master events ready for copy dispatch.
type EventHandler func(ctx context.Context, evt DetectedMasterEvent)

// PositionHandler receives normalized master position updates (newPosition / updatePosition / closePosition).
type PositionHandler func(ctx context.Context, pos MasterPositionSnapshot)

// SharkMasterListener connects to the Master Trader's SharkExchange account via
// Engine.IO / Socket.IO over WebSocket at `/auth-stream/{listenKey}` (obtained from
// `POST /v1/retail/listen-key`) and runs periodic REST reconciliation.
type SharkMasterListener struct {
	adapter         *exchanges.SharkAdapter
	wsBaseURL       string
	logger          *slog.Logger
	handler         EventHandler
	posHandler      PositionHandler
	store           DurableEventStore
	pollPeriod      time.Duration
	renewInterval   time.Duration

	mu              sync.Mutex
	running         bool
	cancelFunc      context.CancelFunc
	orgID           string
	masterConnID    string
	creds           exchanges.Credentials
	policy          ReplicationPolicy
	status          ListenerStatus
	seenDedupKeys   map[string]struct{}
	orderStateCache map[string]*inMemOrderCopyState
	orderMetaCache  map[string]orderMetadata
	masterPositions map[string]MasterPositionSnapshot
}

type orderMetadata struct {
	Symbol       string
	MarketType   string
	Side         string
	OrderType    string
	LimitPrice   *decimal.Decimal
	ReduceOnly   bool
	PositionSide string
	TotalQty     decimal.Decimal
}

type inMemOrderCopyState struct {
	copiedQty          decimal.Decimal
	acceptedDispatched bool
	lastStatus         string
}

func NewSharkMasterListener(
	adapter *exchanges.SharkAdapter,
	wsBaseURL string,
	logger *slog.Logger,
	handler EventHandler,
) *SharkMasterListener {
	if wsBaseURL == "" {
		wsBaseURL = "wss://fawss-uds.sharkexchange.in/auth-stream"
	}
	return &SharkMasterListener{
		adapter:         adapter,
		wsBaseURL:       strings.TrimRight(wsBaseURL, "/"),
		logger:          logger,
		handler:         handler,
		pollPeriod:      5 * time.Second,
		renewInterval:   45 * time.Minute,
		policy:          PolicyOnFill,
		status:          ListenerStatus{WSStatus: StateDisconnected, ConnectionState: StateDisconnected, Protocol: "socket.io-v4"},
		seenDedupKeys:   make(map[string]struct{}),
		orderStateCache: make(map[string]*inMemOrderCopyState),
		orderMetaCache:  make(map[string]orderMetadata),
		masterPositions: make(map[string]MasterPositionSnapshot),
	}
}

func (l *SharkMasterListener) SetPositionHandler(h PositionHandler) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.posHandler = h
}

func (l *SharkMasterListener) SetRenewIntervalForTesting(d time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if d > 0 {
		l.renewInterval = d
	}
}

func (l *SharkMasterListener) ListMasterPositions() []MasterPositionSnapshot {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := make([]MasterPositionSnapshot, 0, len(l.masterPositions))
	for _, p := range l.masterPositions {
		out = append(out, p)
	}
	return out
}

func (l *SharkMasterListener) SetDurableStore(store DurableEventStore) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.store = store
}

func (l *SharkMasterListener) SetPolicy(policy ReplicationPolicy) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if policy == PolicyOnAccept || policy == PolicyOnFill {
		l.policy = policy
	}
}

func (l *SharkMasterListener) Status() ListenerStatus {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.status
}

func (l *SharkMasterListener) Start(
	parentCtx context.Context,
	orgID, masterConnID string,
	creds exchanges.Credentials,
	policy ReplicationPolicy,
) {
	l.Stop()
	l.mu.Lock()
	ctx, cancel := context.WithCancel(parentCtx)
	l.cancelFunc = cancel
	l.orgID = orgID
	l.masterConnID = masterConnID
	l.creds = creds
	if policy != "" {
		l.policy = policy
	}
	l.running = true
	l.status.WSStatus = StateConnecting
	l.status.ConnectionState = StateConnecting
	l.status.LastError = ""
	l.status.TransportConnected = false
	l.status.NamespaceConnected = false
	l.status.PrivateEventReceived = false
	l.status.EventPersisted = false
	l.status.EventsConfirmed = false
	l.mu.Unlock()

	go l.runSocketIOLoop(ctx)
	go l.runRESTReconcileLoop(ctx)
}

func (l *SharkMasterListener) Stop() {
	l.mu.Lock()
	cancel := l.cancelFunc
	l.cancelFunc = nil
	l.running = false
	l.status.WSStatus = StateDisconnected
	l.status.ConnectionState = StateDisconnected
	l.status.TransportConnected = false
	l.status.NamespaceConnected = false
	l.status.EventsConfirmed = false
	l.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (l *SharkMasterListener) ReconcileNow(ctx context.Context) (int, error) {
	l.mu.Lock()
	creds := l.creds
	running := l.running
	l.mu.Unlock()
	if !running || creds.APIKey == "" {
		return 0, fmt.Errorf("master listener is not active")
	}
	return l.pollREST(ctx, creds)
}

// BuildSocketIOURL constructs the Engine.IO v4 WebSocket transport URL (`/socket.io/?EIO=4&transport=websocket`)
// and returns the authenticated Socket.IO namespace (`/auth-stream/{listenKey}`) separately.
func (l *SharkMasterListener) BuildSocketIOURL(listenKey string) (transportURL string, namespace string, err error) {
	base := strings.TrimRight(l.wsBaseURL, "/")
	if strings.HasPrefix(base, "https://") {
		base = "wss://" + strings.TrimPrefix(base, "https://")
	} else if strings.HasPrefix(base, "http://") {
		base = "ws://" + strings.TrimPrefix(base, "http://")
	}
	u, err := url.Parse(base)
	if err != nil {
		return "", "", err
	}
	nsBase := strings.TrimRight(u.Path, "/")
	if nsBase == "" || !strings.HasSuffix(nsBase, "/auth-stream") {
		nsBase = "/auth-stream"
	}
	namespace = nsBase + "/" + url.PathEscape(listenKey)
	u.Path = "/socket.io/"
	q := u.Query()
	q.Set("EIO", "4")
	q.Set("transport", "websocket")
	u.RawQuery = q.Encode()
	return u.String(), namespace, nil
}

func (l *SharkMasterListener) runSocketIOLoop(ctx context.Context) {
	backoff := time.Second
	for {
		select {
		case <-ctx.Done():
			return
		default:
		}

		err := l.connectAndStreamSocketIO(ctx)
		if ctx.Err() != nil {
			return
		}

		l.mu.Lock()
		l.status.WSStatus = StateReconnecting
		l.status.ConnectionState = StateReconnecting
		l.status.TransportConnected = false
		l.status.NamespaceConnected = false
		l.status.EventsConfirmed = false
		l.status.ReconnectCount++
		if err != nil {
			l.status.ConnectionState = StateListenerError
			l.status.LastError = err.Error()
		}
		orgID, connID, store := l.orgID, l.masterConnID, l.store
		l.mu.Unlock()

		if store != nil {
			_ = store.UpdateMasterCursor(ctx, orgID, connID, "RECONNECTING", "", 1)
		}

		// Exponential backoff with +/-25% jitter
		jitter := time.Duration(rand.Int63n(int64(backoff/2)+1)) - backoff/4
		sleepFor := backoff + jitter
		if sleepFor < 200*time.Millisecond {
			sleepFor = 200 * time.Millisecond
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(sleepFor):
		}
		if backoff < 30*time.Second {
			backoff *= 2
		}
	}
}

func (l *SharkMasterListener) connectAndStreamSocketIO(ctx context.Context) error {
	l.mu.Lock()
	creds := l.creds
	orgID := l.orgID
	connID := l.masterConnID
	store := l.store
	renewInterval := l.renewInterval
	l.mu.Unlock()

	listenKey, err := l.adapter.CreateListenKey(ctx, creds)
	if err != nil {
		return fmt.Errorf("create listen key: %w", err)
	}

	wsURL, namespace, err := l.BuildSocketIOURL(listenKey)
	if err != nil {
		return err
	}

	conn, _, err := websocket.DefaultDialer.DialContext(ctx, wsURL, nil)
	if err != nil {
		return fmt.Errorf("engine.io dial: %w", err)
	}
	defer conn.Close()

	// Step 1: Engine.IO v4 OPEN packet `0{...}`
	_ = conn.SetReadDeadline(time.Now().Add(15 * time.Second))
	_, openRaw, err := conn.ReadMessage()
	if err != nil {
		return fmt.Errorf("engine.io open read: %w", err)
	}
	openStr := string(openRaw)
	if !strings.HasPrefix(openStr, "0") {
		return fmt.Errorf("expected Engine.IO OPEN packet (0...), got %q", openStr)
	}
	var eioHandshake struct {
		PingIntervalMs int64 `json:"pingInterval"`
		PingTimeoutMs  int64 `json:"pingTimeout"`
	}
	_ = json.Unmarshal([]byte(strings.TrimPrefix(openStr, "0")), &eioHandshake)
	readTimeout := 45 * time.Second
	if eioHandshake.PingIntervalMs > 0 || eioHandshake.PingTimeoutMs > 0 {
		readTimeout = time.Duration(eioHandshake.PingIntervalMs+eioHandshake.PingTimeoutMs+5000) * time.Millisecond
	}

	now := time.Now().UTC()
	l.mu.Lock()
	l.status.WSStatus = StateConnecting
	l.status.ConnectionState = StateTransportConnected
	l.status.TransportConnected = true
	l.status.Namespace = "/auth-stream/" + maskListenKey(listenKey)
	l.status.StreamPath = l.status.Namespace
	l.status.LastHeartbeat = &now
	l.status.LastError = ""
	l.mu.Unlock()

	// Step 2: Send Socket.IO v4 namespace CONNECT packet `40/auth-stream/{listenKey},`
	connectPacket := "40" + namespace + ","
	if err := conn.WriteMessage(websocket.TextMessage, []byte(connectPacket)); err != nil {
		return fmt.Errorf("socket.io namespace connect send: %w", err)
	}

	// Step 3: Periodic listen-key renewal (PUT /v1/retail/listen-key) while connected
	connCtx, connCancel := context.WithCancel(ctx)
	defer connCancel()
	renewErrCh := make(chan error, 1)
	if renewInterval > 0 {
		go func() {
			ticker := time.NewTicker(renewInterval)
			defer ticker.Stop()
			for {
				select {
				case <-connCtx.Done():
					return
				case <-ticker.C:
					if rErr := l.adapter.RenewListenKey(connCtx, creds, listenKey); rErr != nil {
						select {
						case renewErrCh <- fmt.Errorf("listen key renewal failed: %w", rErr):
						default:
						}
						return
					}
					renewedAt := time.Now().UTC()
					l.mu.Lock()
					l.status.LastListenKeyRenewAt = &renewedAt
					l.mu.Unlock()
				}
			}
		}()
	}

	// Recover missed events on connect/reconnect
	_, _ = l.pollREST(ctx, creds)

	for {
		select {
		case <-ctx.Done():
			return nil
		case rErr := <-renewErrCh:
			return rErr
		default:
		}
		_ = conn.SetReadDeadline(time.Now().Add(readTimeout))
		_, raw, err := conn.ReadMessage()
		if err != nil {
			return err
		}
		pkt := string(raw)

		// Engine.IO PING (`2`) -> reply PONG (`3`)
		if pkt == "2" {
			hb := time.Now().UTC()
			l.mu.Lock()
			l.status.LastHeartbeat = &hb
			l.mu.Unlock()
			if err := conn.WriteMessage(websocket.TextMessage, []byte("3")); err != nil {
				return err
			}
			continue
		}
		// Socket.IO namespace CONNECT_ERROR (`44/auth-stream/{listenKey},...` or `44...`)
		if strings.HasPrefix(pkt, "44") {
			return fmt.Errorf("socket.io namespace connect error: %s", pkt)
		}
		// Socket.IO namespace DISCONNECT (`41/auth-stream/{listenKey}` or `41`)
		if strings.HasPrefix(pkt, "41") {
			return fmt.Errorf("socket.io namespace disconnected by server: %s", pkt)
		}
		// Socket.IO namespace CONNECT ACK: must match exact authenticated namespace (reject root `40` or other namespaces)
		if strings.HasPrefix(pkt, "40") {
			if pkt == "40"+namespace || strings.HasPrefix(pkt, "40"+namespace+",") || strings.HasPrefix(pkt, "40"+namespace+"{") {
				l.mu.Lock()
				l.status.WSStatus = "CONNECTED"
				l.status.ConnectionState = StateNamespaceConnected
				l.status.NamespaceConnected = true
				l.mu.Unlock()
				if store != nil {
					_ = store.UpdateMasterCursor(ctx, orgID, connID, "CONNECTED", "", 0)
				}
				continue
			}
			return fmt.Errorf("unexpected socket.io namespace acknowledgement %q (expected %s)", pkt, namespace)
		}
		// Socket.IO EVENT (`42/auth-stream/{listenKey},["eventName",{...}]` or `42["eventName",{...}]`)
		if strings.HasPrefix(pkt, "42") {
			payloadPart := strings.TrimPrefix(pkt, "42")
			if strings.HasPrefix(payloadPart, namespace+",") {
				payloadPart = strings.TrimPrefix(payloadPart, namespace+",")
			} else if strings.HasPrefix(payloadPart, "/") {
				// Event for another namespace: ignore unless it has a comma after namespace
				if idx := strings.Index(payloadPart, ",["); idx != -1 {
					ns := payloadPart[:idx]
					if ns != namespace {
						continue
					}
					payloadPart = payloadPart[idx+1:]
				}
			}
			expired := l.processSocketIOEventPacket(ctx, payloadPart)
			if expired {
				return fmt.Errorf("shark sessionExpired received; refreshing listenKey")
			}
			continue
		}
		if strings.HasPrefix(pkt, "{") {
			_ = l.ProcessTypedEventJSON(ctx, "message", raw, SourceChannelSocketIO)
		}
	}
}

// processSocketIOEventPacket decodes `["eventName", payload]` and dispatches to typed parsers.
func (l *SharkMasterListener) processSocketIOEventPacket(ctx context.Context, jsonArr string) (sessionExpired bool) {
	var tuple []json.RawMessage
	if err := json.Unmarshal([]byte(jsonArr), &tuple); err != nil || len(tuple) == 0 {
		return false
	}
	var eventName string
	if err := json.Unmarshal(tuple[0], &eventName); err != nil {
		return false
	}
	if eventName == EventSessionExpired {
		l.mu.Lock()
		l.status.LastEventType = EventSessionExpired
		l.status.LastError = "sessionExpired"
		l.mu.Unlock()
		return true
	}
	var payload json.RawMessage
	if len(tuple) > 1 {
		payload = tuple[1]
	}
	_ = l.ProcessTypedEventJSON(ctx, eventName, payload, SourceChannelSocketIO)
	return false
}

// ProcessTypedEventJSON parses each documented SharkExchange event name with its own typed
// payload expectations and enforces strict deduplication + incremental copy deltas.
func (l *SharkMasterListener) ProcessTypedEventJSON(ctx context.Context, eventName string, payload []byte, source string) bool {
	if eventName == EventSessionExpired {
		return false
	}

	l.mu.Lock()
	l.status.LastEventType = eventName
	l.status.PrivateEventReceived = true
	l.status.ConnectionState = StatePrivateEventReceived
	l.mu.Unlock()

	switch eventName {
	case EventNewOrder, EventOrderFilled, EventOrderPartiallyFilled, EventOrderCancelled, EventOrderFailed, EventUpdateOrder:
		return l.parseAndIngestOrderEvent(ctx, eventName, payload, source)
	case EventNewTrade:
		return l.parseAndIngestTradeEvent(ctx, payload, source)
	case EventNewPosition, EventUpdatePosition, EventClosePosition:
		return l.parseAndIngestPositionEvent(ctx, eventName, payload, source)
	default:
		// Support generic order-shaped payloads when wrapped under `message`
		return l.parseAndIngestOrderEvent(ctx, eventName, payload, source)
	}
}

type sharkOrderEventPayload struct {
	OrderID       string `json:"orderId"`
	AltOrderID    string `json:"i"`
	TradeID       string `json:"tradeId"`
	AltTradeID    string `json:"t"`
	Symbol        string `json:"symbol"`
	AltSymbol     string `json:"s"`
	MarketType    string `json:"marketType"`
	ProductType   string `json:"productType"`
	PlaceType     string `json:"placeType"`
	Side          string `json:"side"`
	AltSide       string `json:"S"`
	OrderType     string `json:"type"`
	AltOrderType  string `json:"o"`
	Price         string `json:"price"`
	AltPrice      string `json:"p"`
	Quantity      string `json:"quantity"`
	AltQuantity   string `json:"q"`
	ExecutedQty   string `json:"executedQty"`
	AltExecQty    string `json:"z"`
	AvgPrice      string `json:"avgPrice"`
	AltAvgPrice   string `json:"ap"`
	Status        string `json:"status"`
	AltStatus     string `json:"X"`
	ReduceOnly    bool   `json:"reduceOnly"`
	PositionSide  string `json:"positionSide"`
}

func (l *SharkMasterListener) parseAndIngestOrderEvent(ctx context.Context, eventName string, payload []byte, source string) bool {
	var p sharkOrderEventPayload
	if err := json.Unmarshal(payload, &p); err != nil {
		return false
	}
	orderID := firstNonEmpty(p.OrderID, p.AltOrderID)
	symbol := exchanges.NormalizeSharkSymbol(firstNonEmpty(p.Symbol, p.AltSymbol))
	if orderID == "" || symbol == "" {
		return false
	}

	qty, _ := decimal.NewFromString(firstNonEmpty(p.Quantity, p.AltQuantity, "0"))
	filled, _ := decimal.NewFromString(firstNonEmpty(p.ExecutedQty, p.AltExecQty, "0"))
	avgPx, _ := decimal.NewFromString(firstNonEmpty(p.AvgPrice, p.AltAvgPrice, "0"))
	var limitPx *decimal.Decimal
	if rawPx := firstNonEmpty(p.Price, p.AltPrice); rawPx != "" {
		if d, err := decimal.NewFromString(rawPx); err == nil && d.GreaterThan(decimal.Zero) {
			limitPx = &d
		}
	}

	status := normalizeStatusFromEvent(eventName, firstNonEmpty(p.Status, p.AltStatus))
	if eventName == EventOrderFilled && filled.IsZero() && qty.GreaterThan(decimal.Zero) {
		filled = qty
	}

	mktType := exchanges.NormalizeSharkMarketType(p.MarketType, p.ProductType, p.PlaceType)
	if mktType == "UNKNOWN" {
		l.recordNormalizationError(fmt.Sprintf("unknown market type for order %s (%s)", orderID, symbol))
		return false
	}

	side := strings.ToUpper(firstNonEmpty(p.Side, p.AltSide))
	orderType := strings.ToUpper(firstNonEmpty(p.OrderType, p.AltOrderType, "MARKET"))
	reduceOnly := p.ReduceOnly || strings.EqualFold(p.PlaceType, "POSITION")
	posSide := strings.ToUpper(p.PositionSide)

	l.mu.Lock()
	l.orderMetaCache[orderID] = orderMetadata{
		Symbol:       symbol,
		MarketType:   mktType,
		Side:         side,
		OrderType:    orderType,
		LimitPrice:   limitPx,
		ReduceOnly:   reduceOnly,
		PositionSide: posSide,
		TotalQty:     qty,
	}
	l.mu.Unlock()

	snap := normalizedMasterEvent{
		EventType:       eventName,
		ExchangeOrderID: orderID,
		ExchangeTradeID: firstNonEmpty(p.TradeID, p.AltTradeID),
		Symbol:          symbol,
		MarketType:      mktType,
		Side:            side,
		OrderType:       orderType,
		LimitPrice:      limitPx,
		ReduceOnly:      reduceOnly,
		PositionSide:    posSide,
		OrderStatus:     status,
		TotalQty:        qty,
		FilledQty:       filled,
		AvgFillPrice:    avgPx,
		SourceChannel:   source,
	}
	return l.ingestNormalizedEvent(ctx, snap)
}

type sharkTradeEventPayload struct {
	TradeID      string `json:"tradeId"`
	OrderID      string `json:"orderId"`
	Symbol       string `json:"symbol"`
	MarketType   string `json:"marketType"`
	ProductType  string `json:"productType"`
	PlaceType    string `json:"placeType"`
	Side         string `json:"side"`
	OrderType    string `json:"type"`
	LimitPrice   string `json:"limitPrice"`
	Price        string `json:"price"`
	Quantity     string `json:"quantity"`
	FilledQty    string `json:"executedQty"`
	ReduceOnly   bool   `json:"reduceOnly"`
	PositionSide string `json:"positionSide"`
}

func (l *SharkMasterListener) parseAndIngestTradeEvent(ctx context.Context, payload []byte, source string) bool {
	var p sharkTradeEventPayload
	if err := json.Unmarshal(payload, &p); err != nil {
		return false
	}
	if p.OrderID == "" || p.Symbol == "" {
		return false
	}
	symbol := exchanges.NormalizeSharkSymbol(p.Symbol)
	tradeQty, _ := decimal.NewFromString(firstNonEmpty(p.Quantity, "0"))
	cumFilled, _ := decimal.NewFromString(firstNonEmpty(p.FilledQty, p.Quantity, "0"))
	px, _ := decimal.NewFromString(firstNonEmpty(p.Price, "0"))

	// Correlate with original master order metadata to preserve OrderType, LimitPrice, MarketType, PositionSide, ReduceOnly
	l.mu.Lock()
	meta, hasMeta := l.orderMetaCache[p.OrderID]
	creds := l.creds
	l.mu.Unlock()

	recoveredStatus := "PARTIALLY_FILLED"
	if !hasMeta && l.adapter != nil && creds.APIKey != "" {
		if recovered, ok := l.recoverOrderMetadataFromREST(ctx, creds, symbol, p.OrderID); ok {
			meta = recovered
			hasMeta = true
			l.mu.Lock()
			l.orderMetaCache[p.OrderID] = meta
			l.mu.Unlock()
		}
	}

	mktType := exchanges.NormalizeSharkMarketType(p.MarketType, p.ProductType, p.PlaceType)
	if mktType == "UNKNOWN" && hasMeta && meta.MarketType != "" {
		mktType = meta.MarketType
	}
	if mktType == "UNKNOWN" {
		l.recordNormalizationError(fmt.Sprintf("unknown market type for newTrade order %s (%s); reconciliation required", p.OrderID, symbol))
		return false
	}

	orderType := strings.ToUpper(p.OrderType)
	if orderType == "" && hasMeta && meta.OrderType != "" {
		orderType = meta.OrderType
	}
	if orderType == "" {
		// Never silently default missing order type to MARKET when original order cannot be reconstructed
		l.recordNormalizationError(fmt.Sprintf("missing orderType for newTrade order %s (%s); reconciliation required", p.OrderID, symbol))
		return false
	}

	var limitPx *decimal.Decimal
	if p.LimitPrice != "" {
		if d, err := decimal.NewFromString(p.LimitPrice); err == nil && d.GreaterThan(decimal.Zero) {
			limitPx = &d
		}
	} else if hasMeta && meta.LimitPrice != nil {
		limitPx = meta.LimitPrice
	}

	reduceOnly := p.ReduceOnly || (hasMeta && meta.ReduceOnly)
	posSide := strings.ToUpper(firstNonEmpty(p.PositionSide, meta.PositionSide))
	side := strings.ToUpper(firstNonEmpty(p.Side, meta.Side))
	totalQty := tradeQty
	if hasMeta && meta.TotalQty.GreaterThan(totalQty) {
		totalQty = meta.TotalQty
	}

	snap := normalizedMasterEvent{
		EventType:       EventNewTrade,
		ExchangeOrderID: p.OrderID,
		ExchangeTradeID: p.TradeID,
		Symbol:          symbol,
		MarketType:      mktType,
		Side:            side,
		OrderType:       orderType,
		LimitPrice:      limitPx,
		ReduceOnly:      reduceOnly,
		PositionSide:    posSide,
		OrderStatus:     recoveredStatus,
		TotalQty:        totalQty,
		FilledQty:       cumFilled,
		AvgFillPrice:    px,
		SourceChannel:   source,
	}
	return l.ingestNormalizedEvent(ctx, snap)
}

func (l *SharkMasterListener) recoverOrderMetadataFromREST(ctx context.Context, creds exchanges.Credentials, symbol, orderID string) (orderMetadata, bool) {
	if openSnaps, err := l.adapter.GetOpenOrderSnapshots(ctx, creds); err == nil {
		for _, s := range openSnaps {
			if s.OrderID == orderID {
				return orderMetadata{
					Symbol:     s.Symbol,
					MarketType: s.MarketType,
					Side:       s.Side,
					OrderType:  s.OrderType,
					LimitPrice: s.LimitPrice,
					ReduceOnly: s.ReduceOnly,
					TotalQty:   s.Quantity,
				}, true
			}
		}
	}
	if histSnaps, err := l.adapter.GetOrderHistorySnapshots(ctx, creds, 50); err == nil {
		for _, s := range histSnaps {
			if s.OrderID == orderID {
				return orderMetadata{
					Symbol:     s.Symbol,
					MarketType: s.MarketType,
					Side:       s.Side,
					OrderType:  s.OrderType,
					LimitPrice: s.LimitPrice,
					ReduceOnly: s.ReduceOnly,
					TotalQty:   s.Quantity,
				}, true
			}
		}
	}
	return orderMetadata{}, false
}

type sharkPositionEventPayload struct {
	PositionID   string `json:"positionId"`
	OrderID      string `json:"orderId"`
	Symbol       string `json:"symbol"`
	MarketType   string `json:"marketType"`
	ProductType  string `json:"productType"`
	OrderType    string `json:"type"`
	PositionSide string `json:"positionSide"` // LONG | SHORT
	Side         string `json:"side"`
	Quantity     string `json:"quantity"`
	ClosedQty    string `json:"closedQty"`
	MarkPrice    string `json:"markPrice"`
	EntryPrice   string `json:"entryPrice"`
}

func (l *SharkMasterListener) parseAndIngestPositionEvent(ctx context.Context, eventName string, payload []byte, source string) bool {
	var p sharkPositionEventPayload
	if err := json.Unmarshal(payload, &p); err != nil {
		return false
	}
	if p.Symbol == "" {
		return false
	}
	symbol := exchanges.NormalizeSharkSymbol(p.Symbol)
	posSide := strings.ToUpper(firstNonEmpty(p.PositionSide, p.Side))
	if posSide != "LONG" && posSide != "SHORT" {
		// Reconcile against authoritative exchange positions rather than inventing LONG
		l.mu.Lock()
		creds := l.creds
		l.mu.Unlock()
		if l.adapter != nil && creds.APIKey != "" {
			if positions, err := l.adapter.GetPositions(ctx, creds, symbol); err == nil {
				for _, pos := range positions {
					if (p.PositionID != "" && pos.PositionID == p.PositionID) || (pos.Symbol == symbol && (pos.Side == "LONG" || pos.Side == "SHORT")) {
						posSide = strings.ToUpper(pos.Side)
						break
					}
				}
			}
		}
	}
	if posSide != "LONG" && posSide != "SHORT" {
		l.recordNormalizationError(fmt.Sprintf("missing or invalid positionSide for %s (%s); refusing to invent LONG/SHORT", eventName, symbol))
		return false
	}
	qty, _ := decimal.NewFromString(firstNonEmpty(p.ClosedQty, p.Quantity, "0"))
	entryPx, _ := decimal.NewFromString(firstNonEmpty(p.EntryPrice, "0"))
	markPx, _ := decimal.NewFromString(firstNonEmpty(p.MarkPrice, p.EntryPrice, "0"))
	mktType := exchanges.NormalizeSharkMarketType(p.MarketType, p.ProductType, "POSITION")
	if p.MarketType != "" || p.ProductType != "" {
		mktType = exchanges.NormalizeSharkMarketType(p.MarketType, p.ProductType, "")
	}
	if mktType == "UNKNOWN" {
		l.recordNormalizationError(fmt.Sprintf("unknown market type for position event %s (%s)", eventName, symbol))
		return false
	}

	posKey := firstNonEmpty(p.PositionID, symbol+":"+posSide)
	posStatus := "OPEN"
	if eventName == EventClosePosition {
		posStatus = "CLOSED"
	}

	l.mu.Lock()
	orgID := l.orgID
	connID := l.masterConnID
	posSnap := MasterPositionSnapshot{
		OrganizationID:     orgID,
		MasterConnectionID: connID,
		PositionID:         posKey,
		Symbol:             symbol,
		MarketType:         mktType,
		PositionSide:       posSide,
		Quantity:           qty,
		EntryPrice:         entryPx,
		MarkPrice:          markPx,
		Status:             posStatus,
		UpdatedAt:          time.Now().UTC(),
	}
	l.masterPositions[posKey] = posSnap
	posH := l.posHandler
	l.mu.Unlock()

	if posH != nil {
		posH(ctx, posSnap)
	}

	if eventName != EventClosePosition {
		// newPosition and updatePosition update managed master position state without creating duplicate client orders
		return true
	}
	// Closing a LONG position requires SELL reduceOnly; closing a SHORT position requires BUY reduceOnly.
	closeSide := "SELL"
	if posSide == "SHORT" {
		closeSide = "BUY"
	}
	ordType := strings.ToUpper(firstNonEmpty(p.OrderType, "MARKET"))
	ordRef := firstNonEmpty(p.OrderID, "pos-close-"+p.PositionID)

	snap := normalizedMasterEvent{
		EventType:       EventClosePosition,
		ExchangeOrderID: ordRef,
		Symbol:          symbol,
		MarketType:      mktType,
		Side:            closeSide,
		OrderType:       ordType,
		ReduceOnly:      true,
		PositionSide:    posSide,
		OrderStatus:     "FILLED",
		TotalQty:        qty,
		FilledQty:       qty,
		AvgFillPrice:    markPx,
		SourceChannel:   source,
	}
	return l.ingestNormalizedEvent(ctx, snap)
}

type normalizedMasterEvent struct {
	EventType       string
	ExchangeOrderID string
	ExchangeTradeID string
	Symbol          string
	MarketType      string
	Side            string
	OrderType       string
	LimitPrice      *decimal.Decimal
	ReduceOnly      bool
	PositionSide    string
	OrderStatus     string
	TotalQty        decimal.Decimal
	FilledQty       decimal.Decimal
	AvgFillPrice    decimal.Decimal
	SourceChannel   string
}

func (l *SharkMasterListener) runRESTReconcileLoop(ctx context.Context) {
	ticker := time.NewTicker(l.pollPeriod)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			l.mu.Lock()
			creds := l.creds
			l.mu.Unlock()
			if _, err := l.pollREST(ctx, creds); err != nil {
				l.logger.Warn("master_rest_reconcile_error", "error", err)
			}
		}
	}
}

func (l *SharkMasterListener) pollREST(ctx context.Context, creds exchanges.Credentials) (int, error) {
	openOrders, err := l.adapter.GetOpenOrderSnapshots(ctx, creds)
	if err != nil {
		return 0, err
	}
	history, err := l.adapter.GetOrderHistorySnapshots(ctx, creds, 50)
	if err != nil {
		return 0, err
	}

	combined := append(openOrders, history...)
	emitted := 0
	for _, snap := range combined {
		if snap.MarketType == "UNKNOWN" {
			l.recordNormalizationError(fmt.Sprintf("unknown market type in REST snapshot for order %s (%s)", snap.OrderID, snap.Symbol))
			continue
		}
		norm := normalizedMasterEvent{
			EventType:       "restSnapshot",
			ExchangeOrderID: snap.OrderID,
			Symbol:          snap.Symbol,
			MarketType:      snap.MarketType,
			Side:            snap.Side,
			OrderType:       snap.OrderType,
			LimitPrice:      snap.LimitPrice,
			ReduceOnly:      snap.ReduceOnly,
			OrderStatus:     snap.Status,
			TotalQty:        snap.Quantity,
			FilledQty:       snap.FilledQty,
			AvgFillPrice:    snap.AvgPrice,
			SourceChannel:   SourceChannelRESTReconciliation,
		}
		if l.ingestNormalizedEvent(ctx, norm) {
			emitted++
		}
	}
	return emitted, nil
}

func (l *SharkMasterListener) recordNormalizationError(msg string) {
	l.mu.Lock()
	l.status.ConnectionState = StateListenerError
	l.status.LastError = msg
	l.mu.Unlock()
	if l.logger != nil {
		l.logger.Warn("master_event_normalization_rejected", "error", msg)
	}
}

func (l *SharkMasterListener) ingestNormalizedEvent(ctx context.Context, norm normalizedMasterEvent) bool {
	if norm.ExchangeOrderID == "" || norm.Symbol == "" {
		return false
	}

	tradePart := norm.ExchangeTradeID
	if tradePart == "" {
		tradePart = norm.FilledQty.String()
	}
	dedupKey := fmt.Sprintf("shark:%s:%s:%s", norm.ExchangeOrderID, norm.OrderStatus, tradePart)

	l.mu.Lock()
	if _, seen := l.seenDedupKeys[dedupKey]; seen {
		l.mu.Unlock()
		return false
	}
	orgID := l.orgID
	connID := l.masterConnID
	policy := l.policy
	store := l.store
	l.mu.Unlock()

	evt := DetectedMasterEvent{
		OrganizationID:     orgID,
		MasterConnectionID: connID,
		EventID:            dedupKey,
		DedupKey:           dedupKey,
		EventType:          norm.EventType,
		ExchangeCode:       "shark",
		ExchangeOrderID:    norm.ExchangeOrderID,
		ExchangeTradeID:    norm.ExchangeTradeID,
		Symbol:             norm.Symbol,
		MarketType:         norm.MarketType,
		Side:               norm.Side,
		OrderType:          norm.OrderType,
		LimitPrice:         norm.LimitPrice,
		ReduceOnly:         norm.ReduceOnly,
		PositionSide:       norm.PositionSide,
		OrderStatus:        norm.OrderStatus,
		TotalQty:           norm.TotalQty,
		FilledQty:          norm.FilledQty,
		CopyPolicy:         policy,
		SourceChannel:      norm.SourceChannel,
		DetectedAt:         time.Now().UTC(),
		AvgFillPrice:       norm.AvgFillPrice,
	}

	// If a durable PostgreSQL store is configured, persist event & compute delta inside a DB transaction
	// BEFORE advancing the cursor or dispatching client orders.
	if store != nil && orgID != "" && connID != "" {
		shouldDispatch, err := store.ComputeDeltaAndPersistMasterEvent(ctx, &evt)
		if err != nil {
			l.recordNormalizationError(fmt.Sprintf("persist master event %s: %v", dedupKey, err))
			return false
		}
		if !shouldDispatch && evt.OrderStatus != "CANCELLED" && evt.OrderStatus != "REJECTED" {
			return false
		}
		// Advance cursor only AFTER event has been durably persisted
		_ = store.UpdateMasterCursor(ctx, orgID, connID, "", dedupKey, 0)
	} else {
		l.mu.Lock()
		st, ok := l.orderStateCache[norm.ExchangeOrderID]
		if !ok {
			st = &inMemOrderCopyState{}
			l.orderStateCache[norm.ExchangeOrderID] = st
		}
		evt.PreviousCopiedQty = st.copiedQty
		switch norm.OrderStatus {
		case "ACCEPTED":
			if policy == PolicyOnAccept && !st.acceptedDispatched && norm.TotalQty.GreaterThan(st.copiedQty) {
				evt.DeltaCopyQty = norm.TotalQty.Sub(st.copiedQty)
				st.copiedQty = norm.TotalQty
				st.acceptedDispatched = true
			}
		case "PARTIALLY_FILLED", "FILLED":
			if norm.FilledQty.GreaterThan(st.copiedQty) {
				evt.DeltaCopyQty = norm.FilledQty.Sub(st.copiedQty)
				st.copiedQty = norm.FilledQty
			}
		case "CANCELLED":
			if policy == PolicyOnAccept && st.copiedQty.GreaterThan(norm.FilledQty) {
				// Safe cancellation policy under ON_ACCEPT: if master cancelled before full fill,
				// mark remaining un-filled delta so open client limit orders can be cancelled.
				evt.CancelRemaining = true
			}
		}
		st.lastStatus = norm.OrderStatus
		l.mu.Unlock()
	}

	l.mu.Lock()
	l.seenDedupKeys[dedupKey] = struct{}{}
	l.status.LastCursor = dedupKey
	l.status.EventPersisted = true
	l.status.EventsConfirmed = true
	l.status.ConnectionState = StateEventPersisted
	l.mu.Unlock()

	if l.handler != nil {
		l.handler(ctx, evt)
	}
	return true
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

func maskListenKey(k string) string {
	if len(k) <= 8 {
		return "****"
	}
	return k[:4] + "..." + k[len(k)-4:]
}

func normalizeStatusFromEvent(eventName, rawStatus string) string {
	switch eventName {
	case EventOrderFilled:
		return "FILLED"
	case EventOrderPartiallyFilled:
		return "PARTIALLY_FILLED"
	case EventOrderCancelled:
		return "CANCELLED"
	case EventOrderFailed:
		return "REJECTED"
	case EventNewOrder:
		if rawStatus == "" {
			return "ACCEPTED"
		}
	}
	switch strings.ToUpper(rawStatus) {
	case "FILLED":
		return "FILLED"
	case "PARTIALLY_FILLED", "PARTIAL":
		return "PARTIALLY_FILLED"
	case "CANCELLED", "CANCELED":
		return "CANCELLED"
	case "REJECTED", "FAILED":
		return "REJECTED"
	default:
		return "ACCEPTED"
	}
}
