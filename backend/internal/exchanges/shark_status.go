package exchanges

import "encoding/json"

// Accept multiple wire shapes, but never reconcile against the first result
// of an unfiltered list. Ambiguous matches stay pending.
func matchSharkOrder(raw []byte, symbol, exchangeID, clientID string) (*OrderResponse, error) {
	var envelope struct {
		Data     json.RawMessage
		OrderID  string
		ClientID string `json:"clientOrderId"`
	}
	if json.Unmarshal(raw, &envelope) == nil && envelope.Data != nil {
		if envelope.OrderID != "" || envelope.ClientID != "" {
			return nil, ErrTimeoutUnknown
		}
		raw = envelope.Data
	}
	var rows []json.RawMessage
	if json.Unmarshal(raw, &rows) != nil {
		rows = []json.RawMessage{raw}
	}
	var result *OrderResponse
	for _, row := range rows {
		var id struct{ OrderID, ClientOrderID, Symbol string }
		if json.Unmarshal(row, &id) != nil {
			return nil, ErrTimeoutUnknown
		}
		actual := id.OrderID
		if actual == "" {
			actual = id.ClientOrderID
		}
		if actual != exchangeID {
			continue
		}
		if result != nil || exchangeID == "" || (symbol != "" && id.Symbol != "" && NormalizeSharkSymbol(symbol) != NormalizeSharkSymbol(id.Symbol)) {
			return nil, ErrTimeoutUnknown
		}
		parsed, err := parseOrder(row, clientID)
		if err != nil {
			return nil, ErrTimeoutUnknown
		}
		result = parsed
	}
	if result == nil {
		return nil, ErrTimeoutUnknown
	}
	return result, nil
}
