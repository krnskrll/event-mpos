package repository

import (
	"time"

	"github.com/google/uuid"
	"github.com/lib/pq"
	"gorm.io/gorm"

	"github.com/krnskrll/event-mpos/internal/event/iface"
	"github.com/krnskrll/event-mpos/internal/platform/common"
)

// Event is a POS location (pos_locations): an outlet or an event.
type Event struct {
	ID        uuid.UUID          `gorm:"type:uuid;primaryKey"`
	StoreID   uuid.UUID          `gorm:"column:store_id;type:uuid;not null"`
	Type      iface.LocationType `gorm:"type:varchar(8);not null"`
	Address   *string
	Code      string            `gorm:"not null"`
	Name      string            `gorm:"not null"`
	StartDate *common.Date      `gorm:"column:start_date;type:date"`
	EndDate   *common.Date      `gorm:"column:end_date;type:date"`
	Status    iface.EventStatus `gorm:"type:varchar(20);not null"`
	CreatedAt time.Time         `gorm:"column:created_at;not null"`
	// Bumped on any edit/status change; feeds the snapshot version so devices know when to re-sync.
	UpdatedAt time.Time `gorm:"column:updated_at;not null"`
	// When the event moved to CLOSED; queued orders created before it are still accepted for 24h.
	ClosedAt       *time.Time     `gorm:"column:closed_at"`
	PayElsewhere   bool           `gorm:"column:pay_elsewhere;not null"`
	PaymentMethods pq.StringArray `gorm:"column:payment_methods;type:text[];not null"`
}

// DefaultPaymentMethods are on for a new location.
var DefaultPaymentMethods = pq.StringArray{"CASH", "CARD_EDC", "QRIS_EDC"}

func (Event) TableName() string { return "pos_locations" }

func (e *Event) BeforeCreate(_ *gorm.DB) error {
	if e.ID == uuid.Nil {
		e.ID = uuid.New()
	}
	now := time.Now().UTC()
	if e.CreatedAt.IsZero() {
		e.CreatedAt = now
	}
	if e.UpdatedAt.IsZero() {
		e.UpdatedAt = now
	}
	if e.PaymentMethods == nil {
		e.PaymentMethods = DefaultPaymentMethods
	}
	return nil
}

func (e *Event) ToResponse() iface.EventResponse {
	return iface.EventResponse{
		ID:             e.ID,
		StoreID:        e.StoreID,
		Type:           e.Type,
		Address:        e.Address,
		Code:           e.Code,
		Name:           e.Name,
		StartDate:      e.StartDate,
		EndDate:        e.EndDate,
		ClosedAt:       e.ClosedAt,
		Status:         e.Status,
		PayElsewhere:   e.PayElsewhere,
		PaymentMethods: e.PaymentMethods,
	}
}
