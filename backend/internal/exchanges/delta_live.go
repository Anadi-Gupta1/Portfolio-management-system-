package exchanges

import (
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/shopspring/decimal"
)

const deltaTestnet = "https://cdn-ind.testnet.deltaex.org"

// Testnet credentials are supplied only by the opt-in integration tests.
// The API server never selects a host based on user input.
func NewDeltaTestnetAdapter(timeout time.Duration) *DeltaIndiaAdapter {
	a := NewDeltaIndiaAdapter(timeout)
	a.base = deltaTestnet
	return a
}

func NewDeltaLiveAdapter(timeout time.Duration, approvalFile string) *DeltaIndiaAdapter {
	a := NewDeltaIndiaAdapter(timeout)
	a.approvalFile = approvalFile
	return a
}

func DeltaFingerprint(key string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(key))) }

// Operator evidence is checked again at submit time so revocation takes effect
// without waiting for a refresh. The file contains no exchange credentials.
func (a *DeltaIndiaAdapter) approved(key string) bool {
	if key == "" || a.approvalFile == "" {
		return false
	}
	info, err := os.Stat(a.approvalFile)
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0022 != 0 || info.Size() > 1<<20 {
		return false
	}
	data, err := os.ReadFile(a.approvalFile)
	if err != nil {
		return false
	}
	fingerprint := DeltaFingerprint(key)
	for _, line := range strings.Split(string(data), "\n") {
		f := strings.Fields(line)
		if len(f) != 2 || f[0] != fingerprint {
			continue
		}
		expiry, err := strconv.ParseInt(f[1], 10, 64)
		return err == nil && expiry > time.Now().Unix()
	}
	return false
}

// DeltaProtection is prepared inside the existing worker before the durable
// submission intent. A market copy becomes an IOC limit with a hard price bound.
type DeltaProtection struct {
	Price     decimal.Decimal
	Expires   time.Time
	ProductID int64
}

func deltaCap(r OrderRequest, q Ticker, reference, tolerance, tick decimal.Decimal, now time.Time) (decimal.Decimal, error) {
	age := now.Sub(q.Timestamp)
	if q.Symbol != r.Symbol || !reference.IsPositive() || !tick.IsPositive() || !tolerance.IsPositive() || tolerance.GreaterThan(decimal.NewFromInt(5)) || age > 5*time.Second || age < -time.Second || !q.BidPrice.IsPositive() || q.AskPrice.LessThan(q.BidPrice) || (r.Side != "BUY" && r.Side != "SELL") {
		return decimal.Zero, ErrOrderRejected
	}
	band := reference.Mul(tolerance).Shift(-2)
	low, high := reference.Sub(band), reference.Add(band)
	if q.BidPrice.LessThan(low) || q.AskPrice.GreaterThan(high) {
		return decimal.Zero, ErrOrderRejected
	}
	if r.OrderType == "LIMIT" {
		if r.Price == nil || r.Price.LessThan(low) || r.Price.GreaterThan(high) || !r.Price.Mod(tick).IsZero() {
			return decimal.Zero, ErrOrderRejected
		}
		return *r.Price, nil
	}
	if r.OrderType != "MARKET" {
		return decimal.Zero, ErrOrderRejected
	}
	if r.Side == "BUY" {
		cap := high.Sub(high.Mod(tick))
		if cap.LessThan(q.AskPrice) {
			return decimal.Zero, ErrOrderRejected
		}
		return cap, nil
	}
	cap := low
	if rem := low.Mod(tick); !rem.IsZero() {
		cap = low.Add(tick.Sub(rem))
	}
	if cap.GreaterThan(q.BidPrice) {
		return decimal.Zero, ErrOrderRejected
	}
	return cap, nil
}

func (a *DeltaIndiaAdapter) PrepareDelta(ctx context.Context, c Credentials, r OrderRequest, reference, tolerance decimal.Decimal) (DeltaProtection, error) {
	var out DeltaProtection
	if a.base != deltaTestnet && !a.approved(c.APIKey) {
		return out, ErrInvalidPermissions
	}
	if r.MarketType != "FUTURES" {
		return out, ErrOrderRejected
	}
	if _, err := DeltaContracts(r.Symbol, "MARKET", r.Quantity, nil); err != nil {
		return out, err
	}
	pid, err := a.product(ctx, r.Symbol, r.ReduceOnly)
	if err != nil {
		return out, err
	}
	q, err := a.GetTicker(ctx, r.Symbol)
	if err != nil {
		return out, err
	}
	now := time.Now()
	price, err := deltaCap(r, *q, reference, tolerance, a.spec(r.Symbol).tick, now)
	if err != nil {
		return out, err
	}
	return DeltaProtection{Price: price, ProductID: pid, Expires: minTime(q.Timestamp.Add(5*time.Second), now.Add(2*time.Second))}, nil
}

func minTime(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}
func (a *DeltaIndiaAdapter) spec(symbol string) deltaSpec {
	spec := deltaSpecs[symbol]
	if a.base == deltaTestnet && symbol == "BTC/USD" {
		spec.tick = decimal.New(1, -1)
	}
	return spec
}
