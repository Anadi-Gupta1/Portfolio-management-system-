package trading

import (
	"context"
	"github.com/shopspring/decimal"
	"github.com/trading-platform/backend/internal/exchanges"
	"sync"
	"time"
)

// Refresh in bounded batches outside the event and worker paths. An old
// response must never verify the credentials installed during this request.
func (s *Service) refreshAccounts(ctx context.Context) {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	for {
		if s.repo != nil && s.repo.IsAvailable() {
			s.mu.RLock()
			targets := []ClientAccount{}
			for _, a := range s.accounts {
				if a.APIKeyMasked != "" && a.ConnectionStatus != "REVOKED" {
					targets = append(targets, *a)
				}
			}
			s.mu.RUnlock()
			sem := make(chan struct{}, 8)
			var wg sync.WaitGroup
			for _, a := range targets {
				select {
				case <-ctx.Done():
					return
				case sem <- struct{}{}:
				}
				wg.Add(1)
				go func(a ClientAccount) { defer wg.Done(); defer func() { <-sem }(); s.refreshAccount(ctx, a) }(a)
			}
			wg.Wait()
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (s *Service) refreshAccount(parent context.Context, a ClientAccount) {
	s.mu.RLock()
	owner := s.masterOwners[a.OrganizationID]
	s.mu.RUnlock()
	if owner == "" {
		return
	}
	ctx, cancel := context.WithTimeout(parent, 12*time.Second)
	defer cancel()
	key, code, err := s.repo.LoadDecryptedCredentials(ctx, a.OrganizationID, owner, "master_trader", a.ID)
	if err != nil || code != a.ExchangeCode {
		return
	}
	adapter, err := s.registry.Get(code)
	if err != nil {
		return
	}
	creds := exchanges.Credentials{APIKey: key.APIKey, APISecret: key.APISecret, Passphrase: key.Passphrase}
	perm, safe, err := adapter.ValidateCredentials(ctx, creds)
	balance, locked := decimal.Zero, decimal.Zero
	known := false
	found := false
	if err == nil {
		var rows []exchanges.Balance
		rows, err = adapter.GetBalances(ctx, creds)
		for _, row := range rows {
			if row.Asset == "USDT" && !row.Available.IsNegative() {
				balance = row.Available
				locked = row.Locked
				known = !row.Unavailable
				if row.Unavailable {
					safe = false
					perm = "UNVERIFIED"
				}
				found = true
				break
			}
		}
	}
	status := "CONNECTED"
	if perm == "UNKNOWN" {
		perm = "UNVERIFIED"
	}
	if err != nil || !found {
		perm = "UNVERIFIED"
		safe = false
		status = "ERROR"
	}
	writeCtx, stop := context.WithTimeout(parent, 3*time.Second)
	defer stop()
	if err := s.repo.SaveRefresh(writeCtx, a.OrganizationID, owner, a.ID, key.Revision, status, perm, safe, balance, locked, known); err != nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	current := s.accounts[a.ID]
	if current == nil || current.APIKeyMasked != a.APIKeyMasked || current.ConnectionStatus == "REVOKED" || current.LastSyncAt.After(a.LastSyncAt) {
		return
	}
	current.BalanceAvailable = known && status == "CONNECTED"
	current.ConnectionStatus = status
	current.PermissionStatus = perm
	current.WithdrawalDisabled = safe
	if status == "CONNECTED" {
		current.AvailableBalance = balance
		current.LastSyncAt = time.Now().UTC()
	}
}
