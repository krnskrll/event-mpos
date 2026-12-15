package iface

import (
	"net/http"
	"strings"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"github.com/krnskrll/event-mpos/internal/platform/common"
	"github.com/krnskrll/event-mpos/internal/platform/database"
)

type Method string

const (
	Cash        Method = "CASH"
	CardEDC     Method = "CARD_EDC"
	QrisEDC     Method = "QRIS_EDC"
	QrisDynamic Method = "QRIS_DYNAMIC"
)

// Methods a location can switch on today; QRIS_DYNAMIC comes with DOKU (P4).
var Available = []Method{Cash, CardEDC, QrisEDC}

func IsAvailable(m Method) bool {
	for _, a := range Available {
		if a == m {
			return true
		}
	}
	return false
}

const (
	StatusPaid      = "PAID"
	StatusCancelled = "CANCELLED"
)

// Request is the payment the cashier took for an order (flow B).
type Request struct {
	Method       Method  `json:"method"`
	CashReceived *int64  `json:"cashReceived"`
	Reference    *string `json:"reference"`
}

// View is a paid order's payment as the app and receipts show it.
type View struct {
	Method       Method `json:"method"`
	Amount       int64  `json:"amount"`
	CashReceived *int64 `json:"cashReceived,omitempty"`
	Change       *int64 `json:"change,omitempty"`
	Reference    string `json:"reference,omitempty"`
}

// Check validates a payment for an order total and returns it as it will be stored.
func Check(r Request, total decimal.Decimal) (*View, error) {
	v := &View{Method: r.Method, Amount: total.IntPart()}
	switch r.Method {
	case Cash:
		if r.CashReceived == nil || *r.CashReceived < v.Amount {
			return nil, common.NewAppError(http.StatusBadRequest, "payment.cashReceived: must be at least the total")
		}
		change := *r.CashReceived - v.Amount
		v.CashReceived, v.Change = r.CashReceived, &change
	case CardEDC, QrisEDC:
		if r.Reference != nil {
			v.Reference = strings.TrimSpace(*r.Reference)
		}
		if v.Reference == "" || len(v.Reference) > 32 {
			return nil, common.NewAppError(http.StatusBadRequest, "payment.reference: the approval code is required (max 32)")
		}
	default:
		return nil, common.NewAppError(http.StatusBadRequest, "payment.method: must be one of CASH, CARD_EDC, QRIS_EDC")
	}
	return v, nil
}

// Payments keeps one row per payment (pos_payments).
type Payments interface {
	Record(tx database.Tx, locationID, orderID, staffID uuid.UUID, v View) error
	Cancel(tx database.Tx, orderID uuid.UUID) error
	// Of returns the paid or cancelled payment of each order that has one.
	Of(orderIDs []uuid.UUID) (map[uuid.UUID]View, error)
}
