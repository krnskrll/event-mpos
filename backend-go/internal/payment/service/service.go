package service

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	eventiface "github.com/krnskrll/event-mpos/internal/event/iface"
	orderiface "github.com/krnskrll/event-mpos/internal/order/iface"
	"github.com/krnskrll/event-mpos/internal/payment/iface"
	"github.com/krnskrll/event-mpos/internal/payment/repository"
	"github.com/krnskrll/event-mpos/internal/platform/common"
	"github.com/krnskrll/event-mpos/internal/platform/database"
)

type Service struct {
	db     *gorm.DB
	events eventiface.Events
	orders orderiface.Orders
	names  func(staffID uuid.UUID) string
	qris   iface.QrisProvider // nil: QRIS Dinamis not set up
}

var _ iface.Payments = (*Service)(nil)

func NewService(db *gorm.DB, events eventiface.Events, qris iface.QrisProvider) *Service {
	return &Service{db: db, events: events, qris: qris}
}

// SetQrisProvider swaps DOKU (tests use a fake).
func (s *Service) SetQrisProvider(q iface.QrisProvider) { s.qris = q }

// SetOrders closes the loop: a paid QR saves its order.
func (s *Service) SetOrders(orders orderiface.Orders, names func(staffID uuid.UUID) string) {
	s.orders, s.names = orders, names
}

func (s *Service) Record(tx database.Tx, locationID, orderID, staffID uuid.UUID, v iface.View) error {
	if v.Method == iface.QrisDynamic {
		res := tx.Model(&repository.Payment{}).
			Where("id = ? AND location_id = ? AND status = ? AND order_id IS NULL AND amount = ?", *v.PaymentID, locationID, iface.StatusPaid, v.Amount).
			Update("order_id", orderID)
		if res.Error == nil && res.RowsAffected == 0 {
			return common.NewAppError(http.StatusConflict, "payment.paymentId: not a paid QRIS for this total, or already used")
		}
		return res.Error
	}
	now := time.Now().UTC()
	p := repository.Payment{
		ID: uuid.New(), LocationID: locationID, OrderID: &orderID, Method: string(v.Method), Status: iface.StatusPaid,
		Amount: v.Amount, CashReceived: v.CashReceived, ChangeAmount: v.Change, StaffID: &staffID, CreatedAt: now, PaidAt: &now,
	}
	if v.Reference != "" {
		p.Reference = &v.Reference
	}
	return tx.Create(&p).Error
}

func (s *Service) Cancel(tx database.Tx, orderID uuid.UUID) error {
	return tx.Model(&repository.Payment{}).Where("order_id = ? AND status = ?", orderID, iface.StatusPaid).
		Updates(map[string]any{"status": iface.StatusCancelled, "cancelled_at": time.Now().UTC()}).Error
}

func (s *Service) Of(orderIDs []uuid.UUID) (map[uuid.UUID]iface.View, error) {
	out := map[uuid.UUID]iface.View{}
	if len(orderIDs) == 0 {
		return out, nil
	}
	var rows []repository.Payment
	if err := s.db.Where("order_id IN ?", orderIDs).Find(&rows).Error; err != nil {
		return nil, err
	}
	for _, p := range rows {
		v := iface.View{Method: iface.Method(p.Method), Amount: p.Amount, CashReceived: p.CashReceived, Change: p.ChangeAmount}
		if p.Reference != nil {
			v.Reference = *p.Reference
		}
		if p.Issuer != nil {
			v.Issuer = *p.Issuer
		}
		if p.Method == string(iface.QrisDynamic) {
			v.PaymentID = &p.ID
		}
		out[*p.OrderID] = v
	}
	return out, nil
}

func (s *Service) LateQris(locationID uuid.UUID, from, to time.Time) ([]iface.LateQris, error) {
	q := s.db.Where("location_id = ? AND method = ? AND status = ? AND order_id IS NULL", locationID, iface.QrisDynamic, iface.StatusPaid)
	if !from.IsZero() {
		q = q.Where("paid_at >= ?", from)
	}
	if !to.IsZero() {
		q = q.Where("paid_at < ?", to)
	}
	var rows []repository.Payment
	if err := q.Order("paid_at DESC").Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]iface.LateQris, 0, len(rows))
	for _, p := range rows {
		l := iface.LateQris{Amount: p.Amount, PaidAt: *p.PaidAt}
		if p.Reference != nil {
			l.Reference = *p.Reference
		}
		if p.StaffID != nil && s.names != nil {
			l.Staff = s.names(*p.StaffID)
		}
		out = append(out, l)
	}
	return out, nil
}

// ---- the store's DOKU sub-merchant status ----

func (s *Service) storeDoku(storeID uuid.UUID) (*repository.StoreDoku, error) {
	d := repository.StoreDoku{StoreID: storeID, Status: iface.DokuNone}
	err := s.db.Take(&d, "store_id = ?", storeID).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return &d, nil
	}
	return &d, err
}

func (s *Service) QrisReady(storeID uuid.UUID) bool {
	d, err := s.storeDoku(storeID)
	return err == nil && d.Status == iface.DokuActive && d.MerchantID != nil && s.qris != nil
}

// Doku is the store's status; the owner sees status and note, the Bhoomy team everything.
func (s *Service) Doku(storeID uuid.UUID) (*iface.Doku, error) {
	d, err := s.storeDoku(storeID)
	if err != nil {
		return nil, err
	}
	return &iface.Doku{Status: d.Status, Note: d.Note, MerchantID: d.MerchantID, PostalCode: d.PostalCode, WhatsApp: d.WhatsApp}, nil
}

// RequestDoku is the owner's "Kirim permintaan": the Bhoomy team contacts them on WhatsApp.
func (s *Service) RequestDoku(storeID uuid.UUID, req iface.DokuRequest) (*iface.Doku, error) {
	d, err := s.storeDoku(storeID)
	if err != nil {
		return nil, err
	}
	if d.Status == iface.DokuActive || d.Status == iface.DokuPending {
		return nil, common.NewAppError(http.StatusConflict, "QRIS Dinamis is already "+strings.ToLower(d.Status)+" for this store")
	}
	wa := strings.TrimSpace(req.WhatsApp)
	if len(wa) < 8 || len(wa) > 20 {
		return nil, common.NewAppError(http.StatusBadRequest, "whatsapp: 8–20 characters")
	}
	d.Status, d.Note, d.WhatsApp, d.UpdatedAt = iface.DokuPending, nil, &wa, time.Now().UTC()
	if err := s.db.Save(d).Error; err != nil {
		return nil, err
	}
	return s.Doku(storeID)
}

// SetDoku is the Bhoomy team's entry: ACTIVE needs the merchant id and postal code; leaving ACTIVE
// switches QRIS Dinamis off at every location of the store.
func (s *Service) SetDoku(storeID uuid.UUID, u iface.DokuUpdate) (*iface.Doku, error) {
	d, err := s.storeDoku(storeID)
	if err != nil {
		return nil, err
	}
	switch u.Status {
	case iface.DokuActive:
		if u.MerchantID == nil || strings.TrimSpace(*u.MerchantID) == "" || u.PostalCode == nil || len(strings.TrimSpace(*u.PostalCode)) != 5 {
			return nil, common.NewAppError(http.StatusBadRequest, "ACTIVE needs merchantId and a 5-digit postalCode")
		}
		d.MerchantID, d.PostalCode = ptr(strings.TrimSpace(*u.MerchantID)), ptr(strings.TrimSpace(*u.PostalCode))
	case iface.DokuNone, iface.DokuPending, iface.DokuRejected:
	default:
		return nil, common.NewAppError(http.StatusBadRequest, "status: one of NONE, PENDING, ACTIVE, REJECTED")
	}
	d.Status, d.Note, d.UpdatedAt = u.Status, u.Note, time.Now().UTC()
	err = s.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Save(d).Error; err != nil {
			return err
		}
		if u.Status != iface.DokuActive {
			return s.events.DropMethod(storeID, string(iface.QrisDynamic))
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return s.Doku(storeID)
}
