package service

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	orderiface "github.com/krnskrll/event-mpos/internal/order/iface"
	"github.com/krnskrll/event-mpos/internal/payment/iface"
	"github.com/krnskrll/event-mpos/internal/payment/repository"
	"github.com/krnskrll/event-mpos/internal/platform/common"
)

// checkEvery limits how often one QR is asked about at DOKU.
const checkEvery = 5 * time.Second

var notAlnum = regexp.MustCompile(`[^A-Za-z0-9]`)

// CreateQris prices the cart, switches off any open QR for it, and asks DOKU for a new one.
// The cart is kept so the order is saved here once DOKU says paid, even if the phone is gone.
func (s *Service) CreateQris(ctx context.Context, locationID, staffID uuid.UUID, cart orderiface.SubmitOrderRequest) (*iface.Qris, error) {
	if s.qris == nil {
		return nil, common.NewAppError(http.StatusServiceUnavailable, "QRIS Dinamis is not set up on this server")
	}
	loc, err := s.events.Get(locationID)
	if err != nil {
		return nil, err
	}
	doku, err := s.storeDoku(loc.StoreID)
	if err != nil {
		return nil, err
	}
	if doku.Status != iface.DokuActive || doku.MerchantID == nil {
		return nil, common.NewAppError(http.StatusConflict, "QRIS Dinamis is not active for this store")
	}
	total, err := s.orders.Total(locationID, cart)
	if err != nil {
		return nil, err
	}
	var open []repository.Payment
	if err := s.db.Where("location_id = ? AND status = ? AND cart->>'idempotencyKey' = ?", locationID, iface.StatusPending, cart.IdempotencyKey).Find(&open).Error; err != nil {
		return nil, err
	}
	for i := range open {
		if _, err := s.close(ctx, &open[i]); err != nil {
			return nil, err
		}
	}
	cart.Payment = nil
	raw, _ := json.Marshal(cart)
	now := time.Now().UTC()
	expires := now.Add(iface.QrisTTL)
	p := repository.Payment{ID: uuid.New(), LocationID: locationID, Method: string(iface.QrisDynamic), Status: iface.StatusPending,
		Amount: total.IntPart(), StaffID: &staffID, CreatedAt: now, ExpiresAt: &expires, Cart: ptr(string(raw))}
	if err := s.db.Create(&p).Error; err != nil {
		return nil, err
	}
	postal := ""
	if doku.PostalCode != nil {
		postal = *doku.PostalCode
	}
	qr, err := s.qris.Generate(ctx, iface.QrisRequest{PaymentID: p.ID, Amount: p.Amount, MerchantID: *doku.MerchantID,
		TerminalID: terminal(loc.Code), PostalCode: postal, ExpiresAt: expires})
	if err != nil {
		log.Printf("qris %s: generate failed: %v", p.ID, err)
		s.db.Model(&p).Updates(map[string]any{"status": iface.StatusExpired, "cancelled_at": now})
		return nil, common.NewAppError(http.StatusBadGateway, "DOKU did not make the QR. Try again or choose another method.")
	}
	if err := s.db.Model(&p).Updates(map[string]any{"provider_ref": qr.ProviderRef, "qr_content": qr.QrContent}).Error; err != nil {
		return nil, err
	}
	p.ProviderRef, p.QrContent = &qr.ProviderRef, &qr.QrContent
	log.Printf("qris %s: created, Rp %d", p.ID, p.Amount)
	return view(&p), nil
}

// Qris is the QR's status; while pending it asks DOKU at most every 5 s.
func (s *Service) Qris(ctx context.Context, id, locationID uuid.UUID) (*iface.Qris, error) {
	p, err := s.find(id, locationID)
	if err != nil {
		return nil, err
	}
	if p.Status == iface.StatusPending && (p.CheckedAt == nil || time.Since(*p.CheckedAt) >= checkEvery) {
		if p, err = s.check(ctx, p.ID); err != nil {
			return nil, err
		}
	}
	return view(p), nil
}

// CancelQris is Ganti metode: DOKU switches the QR off; a payment that slipped in still counts.
func (s *Service) CancelQris(ctx context.Context, id, locationID uuid.UUID) (*iface.Qris, error) {
	p, err := s.find(id, locationID)
	if err != nil {
		return nil, err
	}
	if p.Status == iface.StatusPending {
		if p, err = s.close(ctx, p); err != nil {
			return nil, err
		}
	}
	return view(p), nil
}

// Notify is DOKU's payment message. It only triggers a check: DOKU's own answer to the query decides.
func (s *Service) Notify(ctx context.Context, partnerRef string) {
	id, err := uuid.Parse(partnerRef)
	if err != nil {
		return
	}
	if _, err := s.check(ctx, id); err != nil {
		log.Printf("qris %s: notify check failed: %v", id, err)
	}
}

// Sweep closes QRs past their expiry (asking DOKU once more first).
func (s *Service) Sweep(ctx context.Context) {
	var due []repository.Payment
	s.db.Where("status = ? AND expires_at < ?", iface.StatusPending, time.Now().UTC()).Limit(100).Find(&due)
	for i := range due {
		if _, err := s.close(ctx, &due[i]); err != nil {
			log.Printf("qris %s: sweep: %v", due[i].ID, err)
		}
	}
}

// close switches a pending QR off at DOKU, then asks once more: paid → kept, else EXPIRED.
func (s *Service) close(ctx context.Context, p *repository.Payment) (*repository.Payment, error) {
	if ref, ok := s.ref(p); ok {
		if err := s.qris.Expire(ctx, ref); err != nil {
			log.Printf("qris %s: expire: %v", p.ID, err)
		}
	}
	q, err := s.check(ctx, p.ID)
	if err != nil || q.Status != iface.StatusPending {
		return q, err
	}
	now := time.Now().UTC()
	err = s.db.Model(&repository.Payment{}).Where("id = ? AND status = ?", p.ID, iface.StatusPending).
		Updates(map[string]any{"status": iface.StatusExpired, "cancelled_at": now}).Error
	if err != nil {
		return nil, err
	}
	log.Printf("qris %s: expired", p.ID)
	return s.reload(p.ID)
}

// check asks DOKU; a paid QR becomes PAID (only from PENDING, only with the same amount) and its order is saved.
func (s *Service) check(ctx context.Context, id uuid.UUID) (*repository.Payment, error) {
	p, err := s.reload(id)
	if err != nil || p.Status != iface.StatusPending {
		if err == nil && p.Status == iface.StatusPaid && p.OrderID == nil {
			s.saveOrder(p)
			return s.reload(id)
		}
		return p, err
	}
	ref, ok := s.ref(p)
	if !ok {
		return p, nil
	}
	st, err := s.qris.Query(ctx, ref)
	s.db.Model(&repository.Payment{}).Where("id = ?", id).Update("checked_at", time.Now().UTC())
	if err != nil {
		log.Printf("qris %s: query: %v", id, err)
		return p, nil
	}
	if !st.Paid() {
		return s.reload(id)
	}
	if st.Amount != p.Amount {
		log.Printf("qris %s: DOKU amount %d differs from %d, not marked paid", id, st.Amount, p.Amount)
		return p, nil
	}
	now := time.Now().UTC()
	res := s.db.Model(&repository.Payment{}).Where("id = ? AND status = ?", id, iface.StatusPending).
		Updates(map[string]any{"status": iface.StatusPaid, "paid_at": now, "reference": st.ApprovalCode, "issuer": st.Issuer})
	if res.Error != nil {
		return nil, res.Error
	}
	if p, err = s.reload(id); err != nil {
		return nil, err
	}
	if res.RowsAffected == 1 {
		log.Printf("qris %s: paid", id)
	}
	if p.OrderID == nil {
		s.saveOrder(p)
		return s.reload(id)
	}
	return p, nil
}

// saveOrder submits the kept cart as the paid order. When the sale already finished another way,
// Submit returns that order and this payment stays without one: QRIS terlambat.
func (s *Service) saveOrder(p *repository.Payment) {
	if p.Cart == nil || p.StaffID == nil {
		return
	}
	var cart orderiface.SubmitOrderRequest
	if err := json.Unmarshal([]byte(*p.Cart), &cart); err != nil {
		return
	}
	cart.Payment = &iface.Request{Method: iface.QrisDynamic, PaymentID: &p.ID}
	if _, err := s.orders.Submit(p.LocationID, *p.StaffID, cart); err != nil {
		log.Printf("qris %s: saving the order failed: %v", p.ID, err)
	}
}

func (s *Service) ref(p *repository.Payment) (iface.QrisRef, bool) {
	if s.qris == nil || p.ProviderRef == nil {
		return iface.QrisRef{}, false
	}
	loc, err := s.events.Get(p.LocationID)
	if err != nil {
		return iface.QrisRef{}, false
	}
	d, err := s.storeDoku(loc.StoreID)
	if err != nil || d.MerchantID == nil {
		return iface.QrisRef{}, false
	}
	return iface.QrisRef{PaymentID: p.ID, ProviderRef: *p.ProviderRef, MerchantID: *d.MerchantID}, true
}

func (s *Service) find(id, locationID uuid.UUID) (*repository.Payment, error) {
	p, err := s.reload(id)
	if errors.Is(err, gorm.ErrRecordNotFound) || (err == nil && (p.LocationID != locationID || p.Method != string(iface.QrisDynamic))) {
		return nil, common.NewAppError(http.StatusNotFound, "Payment not found")
	}
	return p, err
}

func (s *Service) reload(id uuid.UUID) (*repository.Payment, error) {
	var p repository.Payment
	return &p, s.db.Take(&p, "id = ?", id).Error
}

func view(p *repository.Payment) *iface.Qris {
	q := &iface.Qris{ID: p.ID, Status: p.Status, Amount: p.Amount, OrderID: p.OrderID, Late: p.Status == iface.StatusPaid && p.OrderID == nil}
	if p.ExpiresAt != nil {
		q.ExpiresAt = *p.ExpiresAt
	}
	if p.Status == iface.StatusPending && p.QrContent != nil {
		q.QrContent = *p.QrContent
	}
	if p.Reference != nil {
		q.Reference = *p.Reference
	}
	if p.Issuer != nil {
		q.Issuer = *p.Issuer
	}
	return q
}

// terminal is the location code with letters and digits only (DOKU: 3–16).
func terminal(code string) string {
	t := strings.ToUpper(notAlnum.ReplaceAllString(code, ""))
	if len(t) > 16 {
		t = t[:16]
	}
	for len(t) < 3 {
		t += "0"
	}
	return t
}

func ptr[T any](v T) *T { return &v }
