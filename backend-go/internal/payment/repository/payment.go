package repository

import (
	"time"

	"github.com/google/uuid"
)

type Payment struct {
	ID           uuid.UUID  `gorm:"type:uuid;primaryKey"`
	LocationID   uuid.UUID  `gorm:"column:location_id;type:uuid;not null"`
	OrderID      *uuid.UUID `gorm:"column:order_id;type:uuid"`
	Method       string     `gorm:"not null"`
	Status       string     `gorm:"not null"`
	Amount       int64      `gorm:"not null"`
	CashReceived *int64     `gorm:"column:cash_received"`
	ChangeAmount *int64     `gorm:"column:change_amount"`
	Reference    *string
	StaffID      *uuid.UUID `gorm:"column:staff_id;type:uuid"`
	CreatedAt    time.Time  `gorm:"column:created_at;not null"`
	PaidAt       *time.Time `gorm:"column:paid_at"`
	CancelledAt  *time.Time `gorm:"column:cancelled_at"`
}

func (Payment) TableName() string { return "pos_payments" }
