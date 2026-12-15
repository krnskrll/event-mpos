package iface

import (
	"context"
	"net/http"
	"strings"
	"time"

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

// All methods; QRIS_DYNAMIC only once the store is an active DOKU merchant.
var All = []Method{Cash, CardEDC, QrisEDC, QrisDynamic}

func IsMethod(m Method) bool {
	for _, a := range All {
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
	// QRIS_DYNAMIC: the paid QR (from POST .../payments/qris).
	PaymentID *uuid.UUID `json:"paymentId"`
}

// View is a paid order's payment as the app and receipts show it.
type View struct {
	Method       Method     `json:"method"`
	Amount       int64      `json:"amount"`
	CashReceived *int64     `json:"cashReceived,omitempty"`
	Change       *int64     `json:"change,omitempty"`
	Reference    string     `json:"reference,omitempty"`
	Issuer       string     `json:"issuer,omitempty"`
	PaymentID    *uuid.UUID `json:"paymentId,omitempty"`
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
	case QrisDynamic:
		if r.PaymentID == nil {
			return nil, common.NewAppError(http.StatusBadRequest, "payment.paymentId: required for QRIS_DYNAMIC")
		}
		v.PaymentID = r.PaymentID
	default:
		return nil, common.NewAppError(http.StatusBadRequest, "payment.method: must be one of CASH, CARD_EDC, QRIS_EDC, QRIS_DYNAMIC")
	}
	return v, nil
}

// Payments keeps one row per payment (pos_payments).
type Payments interface {
	// Record stores the payment of a new order; a QRIS_DYNAMIC one must be PAID with the same amount.
	Record(tx database.Tx, locationID, orderID, staffID uuid.UUID, v View) error
	Cancel(tx database.Tx, orderID uuid.UUID) error
	// Of returns the paid or cancelled payment of each order that has one.
	Of(orderIDs []uuid.UUID) (map[uuid.UUID]View, error)
	// QrisReady says whether a store may switch QRIS_DYNAMIC on.
	QrisReady(storeID uuid.UUID) bool
	LateQris(locationID uuid.UUID, from, to time.Time) ([]LateQris, error)
}

// ---- QRIS Dinamis (DOKU) ----

const (
	StatusPending = "PENDING"
	StatusExpired = "EXPIRED"
	// QrisTTL is how long a QR can be paid.
	QrisTTL = 10 * time.Minute
)

type QrisRequest struct {
	PaymentID              uuid.UUID
	Amount                 int64
	MerchantID, TerminalID string
	PostalCode             string
	ExpiresAt              time.Time
}

type QrisCreated struct{ QrContent, ProviderRef string }

type QrisRef struct {
	PaymentID               uuid.UUID
	ProviderRef, MerchantID string
}

// QrisStatus: Code "00" paid, "03" pending, "05" cancelled, "06" failed.
type QrisStatus struct {
	Code         string
	Amount       int64
	ApprovalCode string
	Issuer       string
}

func (s QrisStatus) Paid() bool { return s.Code == "00" }

// QrisProvider is DOKU's SNAP QRIS API.
type QrisProvider interface {
	Generate(ctx context.Context, q QrisRequest) (*QrisCreated, error)
	Query(ctx context.Context, p QrisRef) (*QrisStatus, error)
	Expire(ctx context.Context, p QrisRef) error
}

// Qris is a QR shown to the customer, as the app polls it.
type Qris struct {
	ID        uuid.UUID  `json:"paymentId"`
	Status    string     `json:"status"`
	Amount    int64      `json:"amount"`
	QrContent string     `json:"qrContent,omitempty"`
	ExpiresAt time.Time  `json:"expiresAt"`
	OrderID   *uuid.UUID `json:"orderId,omitempty"`
	Reference string     `json:"reference,omitempty"`
	Issuer    string     `json:"issuer,omitempty"`
	// Late: paid after the sale finished another way (QRIS terlambat, information only).
	Late bool `json:"late,omitempty"`
}

// Store DOKU sub-merchant status.
const (
	DokuNone     = "NONE"
	DokuPending  = "PENDING"
	DokuActive   = "ACTIVE"
	DokuRejected = "REJECTED"
)

type Doku struct {
	Status     string  `json:"status"`
	Note       *string `json:"note,omitempty"`
	MerchantID *string `json:"merchantId,omitempty"`
	PostalCode *string `json:"postalCode,omitempty"`
	WhatsApp   *string `json:"whatsapp,omitempty"`
}

type DokuRequest struct {
	WhatsApp string `json:"whatsapp" binding:"required"`
}

// DokuUpdate is the Bhoomy team's entry once DOKU approved or rejected the store.
type DokuUpdate struct {
	Status     string  `json:"status" binding:"required"`
	MerchantID *string `json:"merchantId"`
	PostalCode *string `json:"postalCode"`
	Note       *string `json:"note"`
}

// LateQris is a QRIS Dinamis payment that did not become an order.
type LateQris struct {
	Amount    int64     `json:"amount"`
	PaidAt    time.Time `json:"paidAt"`
	Reference string    `json:"reference"`
	Staff     string    `json:"staff"`
}
