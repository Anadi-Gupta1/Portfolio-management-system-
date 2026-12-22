package listener

import (
	"context"
	"fmt"
	"log/slog"
	"sync"

	"github.com/trading-platform/backend/internal/exchanges"
)

// ListenerManager manages independent SharkMasterListener instances scoped by
// (organizationID, masterConnectionID) so multiple organizations and master
// connections run concurrently without stopping or interfering with one another.
type ListenerManager struct {
	mu         sync.RWMutex
	adapter    *exchanges.SharkAdapter
	wsBaseURL  string
	logger     *slog.Logger
	handler    EventHandler
	posHandler PositionHandler
	store      DurableEventStore
	listeners  map[string]*SharkMasterListener // key: orgID + ":" + masterConnID
	orgIndex   map[string]map[string]struct{}  // orgID -> set of keys
}

func NewListenerManager(
	adapter *exchanges.SharkAdapter,
	wsBaseURL string,
	logger *slog.Logger,
	handler EventHandler,
) *ListenerManager {
	return &ListenerManager{
		adapter:   adapter,
		wsBaseURL: wsBaseURL,
		logger:    logger,
		handler:   handler,
		listeners: make(map[string]*SharkMasterListener),
		orgIndex:  make(map[string]map[string]struct{}),
	}
}

func listenerKey(orgID, masterConnID string) string {
	return orgID + ":" + masterConnID
}

func (m *ListenerManager) SetDurableStore(store DurableEventStore) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.store = store
	for _, l := range m.listeners {
		l.SetDurableStore(store)
	}
}

func (m *ListenerManager) SetPositionHandler(h PositionHandler) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.posHandler = h
	for _, l := range m.listeners {
		l.SetPositionHandler(h)
	}
}

// StartListener creates or replaces only the listener for (orgID, masterConnID).
// Other organizations and other master connections remain completely unaffected.
func (m *ListenerManager) StartListener(
	ctx context.Context,
	orgID, masterConnID string,
	creds exchanges.Credentials,
	policy ReplicationPolicy,
) *SharkMasterListener {
	key := listenerKey(orgID, masterConnID)

	m.mu.Lock()
	if existing, ok := m.listeners[key]; ok {
		existing.Stop()
	}
	l := NewSharkMasterListener(m.adapter, m.wsBaseURL, m.logger, m.handler)
	if m.store != nil {
		l.SetDurableStore(m.store)
	}
	if m.posHandler != nil {
		l.SetPositionHandler(m.posHandler)
	}
	m.listeners[key] = l
	if m.orgIndex[orgID] == nil {
		m.orgIndex[orgID] = make(map[string]struct{})
	}
	m.orgIndex[orgID][key] = struct{}{}
	m.mu.Unlock()

	l.Start(ctx, orgID, masterConnID, creds, policy)
	return l
}

// StopOrgListeners stops and removes all listeners belonging to orgID only.
func (m *ListenerManager) StopOrgListeners(orgID string) {
	m.mu.Lock()
	keys := m.orgIndex[orgID]
	toStop := make([]*SharkMasterListener, 0, len(keys))
	for k := range keys {
		if l, ok := m.listeners[k]; ok {
			toStop = append(toStop, l)
			delete(m.listeners, k)
		}
	}
	delete(m.orgIndex, orgID)
	m.mu.Unlock()

	for _, l := range toStop {
		l.Stop()
	}
}

// StopListener stops and removes a single (orgID, masterConnID) listener.
func (m *ListenerManager) StopListener(orgID, masterConnID string) {
	key := listenerKey(orgID, masterConnID)
	m.mu.Lock()
	l, ok := m.listeners[key]
	if ok {
		delete(m.listeners, key)
		if keys, exists := m.orgIndex[orgID]; exists {
			delete(keys, key)
			if len(keys) == 0 {
				delete(m.orgIndex, orgID)
			}
		}
	}
	m.mu.Unlock()

	if ok && l != nil {
		l.Stop()
	}
}

// StopAll gracefully shuts down all active listeners across all organizations.
func (m *ListenerManager) StopAll() {
	m.mu.Lock()
	toStop := make([]*SharkMasterListener, 0, len(m.listeners))
	for _, l := range m.listeners {
		toStop = append(toStop, l)
	}
	m.listeners = make(map[string]*SharkMasterListener)
	m.orgIndex = make(map[string]map[string]struct{})
	m.mu.Unlock()

	for _, l := range toStop {
		l.Stop()
	}
}

// SetOrgPolicy updates the replication policy for all active listeners of orgID.
func (m *ListenerManager) SetOrgPolicy(orgID string, policy ReplicationPolicy) {
	m.mu.RLock()
	keys := m.orgIndex[orgID]
	targets := make([]*SharkMasterListener, 0, len(keys))
	for k := range keys {
		if l, ok := m.listeners[k]; ok {
			targets = append(targets, l)
		}
	}
	m.mu.RUnlock()

	for _, l := range targets {
		l.SetPolicy(policy)
	}
}

// GetOrgStatus returns the ListenerStatus for the organization's primary active listener.
func (m *ListenerManager) GetOrgStatus(orgID string) (ListenerStatus, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for k := range m.orgIndex[orgID] {
		if l, ok := m.listeners[k]; ok {
			return l.Status(), true
		}
	}
	return ListenerStatus{WSStatus: StateDisconnected, ConnectionState: StateDisconnected, Protocol: "socket.io-v4"}, false
}

// ActiveCount returns the total number of active listeners across all organizations.
func (m *ListenerManager) ActiveCount() int {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return len(m.listeners)
}

// ReconcileOrg triggers immediate REST reconciliation on all listeners for orgID.
func (m *ListenerManager) ReconcileOrg(ctx context.Context, orgID string) (int, error) {
	m.mu.RLock()
	keys := m.orgIndex[orgID]
	targets := make([]*SharkMasterListener, 0, len(keys))
	for k := range keys {
		if l, ok := m.listeners[k]; ok {
			targets = append(targets, l)
		}
	}
	m.mu.RUnlock()
	if len(targets) == 0 {
		return 0, fmt.Errorf("no active master listener for organization %s", orgID)
	}
	total := 0
	for _, l := range targets {
		n, err := l.ReconcileNow(ctx)
		if err != nil {
			return total, err
		}
		total += n
	}
	return total, nil
}
