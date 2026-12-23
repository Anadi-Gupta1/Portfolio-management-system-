package trading

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/shopspring/decimal"
	"github.com/trading-platform/backend/internal/exchanges"
	"github.com/trading-platform/backend/internal/security"
)

// Explicit account synchronization & readiness states.
const (
	SyncStateConnected            = "CONNECTED"
	SyncStateDisconnected         = "DISCONNECTED"
	SyncStateSyncing              = "SYNCING"
	SyncStateReady                = "READY"
	SyncStateStale                = "STALE"
	SyncStateInvalidCredentials   = "INVALID_CREDENTIALS"
	SyncStateInsufficientBalance  = "INSUFFICIENT_BALANCE"
	SyncStatePermissionRequired   = "PERMISSION_REQUIRED"
	SyncStateTradingDisabled      = "TRADING_DISABLED"
	SyncStateAuthorizationRevoked = "AUTHORIZATION_REVOKED"
	SyncStateExchangeUnavailable  = "EXCHANGE_UNAVAILABLE"
)

// Explicit permission evidence states.
const (
	PermEvidenceVerified    = "VERIFIED"
	PermEvidenceUnverified  = "UNVERIFIED"
	PermEvidenceRejected    = "REJECTED"
	PermEvidenceExpired     = "EXPIRED"
	PermEvidenceUnsupported = "UNSUPPORTED"
)

// GrantClientAuthorization allows an authenticated client (or operator on their behalf in DEMO)
// to grant copy-trading participation authorization for their own account.
func (s *Service) GrantClientAuthorization(ctx context.Context, orgID, actorUserID, actorRole, clientID, accountID string) (*ClientAccount, error) {
	s.mu.Lock()
	acct, ok := s.accounts[accountID]
	if !ok || acct.OrganizationID != orgID {
		s.mu.Unlock()
		return nil, fmt.Errorf("account not found")
	}
	if actorRole == "client" && acct.ClientID != clientID {
		s.mu.Unlock()
		return nil, fmt.Errorf("forbidden: clients may only authorize their own accounts")
	}
	acct.CopyAuthorized = true
	acct.AuthorizationRevokedAt = nil
	nextSync := s.deriveSyncStatusLocked(acct)
	acct.SyncStatus = nextSync
	s.mu.Unlock()

	if s.repo != nil && s.repo.IsAvailable() {
		if err := s.repo.PersistClientAuthorization(ctx, orgID, actorUserID, actorRole, accountID, true, nextSync); err != nil {
			return nil, fmt.Errorf("persist client authorization: %w", err)
		}
	}

	s.recordAudit(orgID, actorUserID, actorRole, "CLIENT_AUTHORIZATION_GRANTED", "client_account", accountID,
		"Client granted copy-trading authorization")
	return acct, nil
}

// RevokeClientAuthorization immediately revokes copy-trading authorization for an account,
// blocking all new submissions including previously queued jobs.
func (s *Service) RevokeClientAuthorization(ctx context.Context, orgID, actorUserID, actorRole, clientID, accountID string) (*ClientAccount, error) {
	now := time.Now().UTC()
	s.mu.Lock()
	acct, ok := s.accounts[accountID]
	if !ok || acct.OrganizationID != orgID {
		s.mu.Unlock()
		return nil, fmt.Errorf("account not found")
	}
	if actorRole == "client" && acct.ClientID != clientID {
		s.mu.Unlock()
		return nil, fmt.Errorf("forbidden: clients may only revoke their own accounts")
	}
	acct.CopyAuthorized = false
	acct.AutomatedTrading = false
	acct.AuthorizationRevokedAt = &now
	acct.SyncStatus = SyncStateAuthorizationRevoked
	s.mu.Unlock()

	if s.repo != nil && s.repo.IsAvailable() {
		if err := s.repo.PersistClientAuthorization(ctx, orgID, actorUserID, actorRole, accountID, false, SyncStateAuthorizationRevoked); err != nil {
			return nil, fmt.Errorf("persist client authorization revocation: %w", err)
		}
	}

	s.recordAudit(orgID, actorUserID, actorRole, "CLIENT_AUTHORIZATION_REVOKED", "client_account", accountID,
		"Client revoked copy-trading authorization; queued and new submissions blocked")
	return acct, nil
}

// RotateClientCredentials validates new credentials, increments credential_revision,
// encrypts with AAD context binding, and updates the account without exposing plaintext secrets.
func (s *Service) RotateClientCredentials(ctx context.Context, orgID, actorUserID, actorRole, clientID, accountID string, req ConnectAPIRequest) (*ClientAccount, error) {
	s.mu.RLock()
	acct, ok := s.accounts[accountID]
	if !ok || acct.OrganizationID != orgID {
		s.mu.RUnlock()
		return nil, fmt.Errorf("account not found")
	}
	if actorRole == "client" && acct.ClientID != clientID {
		s.mu.RUnlock()
		return nil, fmt.Errorf("forbidden: clients may only rotate credentials for their own accounts")
	}
	s.mu.RUnlock()

	updated, err := s.ConnectClientAPI(ctx, orgID, actorUserID, actorRole, accountID, req)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	updated.CredentialRevision++
	s.mu.Unlock()
	s.recordAudit(orgID, actorUserID, actorRole, "CLIENT_CREDENTIALS_ROTATED", "client_account", accountID,
		fmt.Sprintf("revision=%d masked=%s", updated.CredentialRevision, updated.APIKeyMasked))
	return updated, nil
}

// SyncAccountNow synchronizes balances, open positions, and connectivity health for a single account.
func (s *Service) SyncAccountNow(ctx context.Context, orgID, actorUserID, actorRole, clientID, accountID string) (*ClientAccount, error) {
	s.mu.Lock()
	acct, ok := s.accounts[accountID]
	if !ok || acct.OrganizationID != orgID {
		s.mu.Unlock()
		return nil, fmt.Errorf("account not found")
	}
	if actorRole == "client" && acct.ClientID != clientID {
		s.mu.Unlock()
		return nil, fmt.Errorf("forbidden")
	}
	acct.SyncStatus = SyncStateSyncing
	exchCode := acct.ExchangeCode
	masked := acct.APIKeyMasked
	s.mu.Unlock()

	adapter, err := s.registry.Get(exchCode)
	if err != nil {
		s.setAccountSyncError(accountID, SyncStateExchangeUnavailable, err.Error())
		return nil, err
	}

	var creds exchanges.Credentials
	if s.repo != nil && s.repo.IsAvailable() {
		dec, _, cErr := s.repo.LoadDecryptedCredentials(ctx, orgID, actorUserID, actorRole, accountID)
		if cErr != nil {
			s.setAccountSyncError(accountID, SyncStateInvalidCredentials, cErr.Error())
			return nil, cErr
		}
		creds = exchanges.Credentials{APIKey: dec.APIKey, APISecret: dec.APISecret, Passphrase: dec.Passphrase}
	} else {
		creds = exchanges.Credentials{APIKey: masked, APISecret: "demo-secret"}
	}

	balances, bErr := adapter.GetBalances(ctx, creds)
	if bErr != nil {
		state := SyncStateExchangeUnavailable
		if bErr == exchanges.ErrAuthFailed {
			state = SyncStateInvalidCredentials
		}
		s.setAccountSyncError(accountID, state, security.RedactSecrets(bErr.Error(), creds.APIKey, creds.APISecret))
		return nil, bErr
	}

	var avail, locked decimal.Decimal
	for _, b := range balances {
		if b.Asset == "USDT" {
			avail = b.Available
			locked = b.Locked
			break
		}
	}

	now := time.Now().UTC()
	s.mu.Lock()
	acct.AvailableBalance = avail
	acct.LockedBalance = locked
	acct.LastSyncAt = now
	acct.LastSyncError = ""
	acct.SyncStatus = s.deriveSyncStatusLocked(acct)
	s.mu.Unlock()
	return acct, nil
}

func (s *Service) setAccountSyncError(accountID, syncState, errMsg string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if acct, ok := s.accounts[accountID]; ok {
		acct.SyncStatus = syncState
		acct.LastSyncError = errMsg
	}
}

func (s *Service) deriveSyncStatusLocked(a *ClientAccount) string {
	if !a.CopyAuthorized {
		return SyncStateAuthorizationRevoked
	}
	if a.ConnectionStatus != "CONNECTED" {
		return SyncStateDisconnected
	}
	if a.PermissionStatus != "READ_TRADE" || !a.WithdrawalDisabled || (a.PermissionEvidenceStatus != "" && a.PermissionEvidenceStatus != PermEvidenceVerified) {
		return SyncStatePermissionRequired
	}
	if !a.AutomatedTrading {
		return SyncStateTradingDisabled
	}
	if a.RiskLimits.MinAvailableBalanceUSDT.GreaterThan(decimal.Zero) && a.AvailableBalance.LessThan(a.RiskLimits.MinAvailableBalanceUSDT) {
		return SyncStateInsufficientBalance
	}
	maxAge := s.cfg.AccountMaxSyncAge
	if maxAge <= 0 {
		maxAge = 5 * time.Minute
	}
	if !a.LastSyncAt.IsZero() && time.Since(a.LastSyncAt) > maxAge {
		return SyncStateStale
	}
	return SyncStateReady
}

// runBackgroundAccountSyncLoop periodically refreshes connected accounts using bounded concurrency.
func (s *Service) runBackgroundAccountSyncLoop(ctx context.Context) {
	interval := s.cfg.AccountSyncInterval
	if interval <= 0 {
		interval = 30 * time.Second
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.syncAllConnectedAccounts(ctx)
		}
	}
}

func (s *Service) syncAllConnectedAccounts(ctx context.Context) {
	s.mu.RLock()
	type syncTarget struct {
		orgID  string
		acctID string
		owner  string
	}
	var targets []syncTarget
	for _, a := range s.accounts {
		if a.ConnectionStatus == "CONNECTED" && a.CopyAuthorized {
			targets = append(targets, syncTarget{
				orgID:  a.OrganizationID,
				acctID: a.ID,
				owner:  s.masterOwners[a.OrganizationID],
			})
		}
	}
	s.mu.RUnlock()

	sem := make(chan struct{}, 4)
	var wg sync.WaitGroup
	for _, t := range targets {
		wg.Add(1)
		go func(tgt syncTarget) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-ctx.Done():
				return
			}
			_, _ = s.SyncAccountNow(ctx, tgt.orgID, tgt.owner, "master_trader", "", tgt.acctID)
		}(t)
	}
	wg.Wait()
}
