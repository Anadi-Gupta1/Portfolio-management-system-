package exchanges

import (
	"fmt"
	"sync"
)

type Registry struct {
	mu       sync.RWMutex
	adapters map[string]ExchangeAdapter
	paused   map[string]bool
}

func NewRegistry() *Registry {
	return &Registry{
		adapters: make(map[string]ExchangeAdapter),
		paused:   make(map[string]bool),
	}
}

func (r *Registry) Register(adapter ExchangeAdapter) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.adapters[adapter.Code()] = adapter
}

func (r *Registry) Get(code string) (ExchangeAdapter, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if r.paused[code] {
		return nil, ErrAdapterPaused
	}
	a, ok := r.adapters[code]
	if !ok {
		return nil, fmt.Errorf("exchange adapter %q not registered", code)
	}
	return a, nil
}

func (r *Registry) SetPaused(code string, paused bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.paused[code] = paused
}

func (r *Registry) IsPaused(code string) bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.paused[code]
}
