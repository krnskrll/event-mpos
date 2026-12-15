package service

import (
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/krnskrll/event-mpos/internal/payment/iface"
	"github.com/krnskrll/event-mpos/internal/payment/repository"
	"github.com/krnskrll/event-mpos/internal/platform/database"
)

type Service struct{ db *gorm.DB }

var _ iface.Payments = (*Service)(nil)

func NewService(db *gorm.DB) *Service { return &Service{db: db} }

func (s *Service) Record(tx database.Tx, locationID, orderID, staffID uuid.UUID, v iface.View) error {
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
		out[*p.OrderID] = v
	}
	return out, nil
}
