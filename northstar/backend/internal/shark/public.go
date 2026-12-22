// Package shark implements documented public market data and a separate
// authenticated client for operator verification.
package shark

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"time"

	"golang.org/x/time/rate"
)

const baseURL = "https://api.sharkexchange.in"

var contract = regexp.MustCompile(`^[A-Z0-9]{3,24}$`)

type Public struct {
	client  *http.Client
	limiter *rate.Limiter
}

func NewPublic() *Public {
	return &Public{client: &http.Client{Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}, limiter: rate.NewLimiter(1, 2)}
}

func (p *Public) Ticker(ctx context.Context, symbol string) (json.RawMessage, error) {
	if !contract.MatchString(symbol) {
		return nil, errors.New("invalid contract symbol")
	}
	if err := p.limiter.Wait(ctx); err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, baseURL+"/v1/market/ticker24Hr/"+symbol, nil)
	if err != nil {
		return nil, err
	}
	rsp, err := p.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer rsp.Body.Close()
	if rsp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("Shark ticker HTTP %d", rsp.StatusCode)
	}
	payload, err := io.ReadAll(io.LimitReader(rsp.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	if !json.Valid(payload) {
		return nil, errors.New("invalid ticker response")
	}
	return payload, nil
}
