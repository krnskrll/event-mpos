package service

import (
	"net/http"
	"regexp"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/krnskrll/event-mpos/internal/platform/common"
	"github.com/krnskrll/event-mpos/internal/promotion/iface"
	"github.com/krnskrll/event-mpos/internal/promotion/repository"
)

var emailPattern = regexp.MustCompile(`^[^@\s]+@[^@\s]+\.[^@\s]+$`)

// SetEmails replaces the promotion's list with the uploaded lines. A first line "email" (the
// template header) and blank lines are ignored; other lines that are not an email are skipped.
func (s *Service) SetEmails(storeID, id uuid.UUID, lines []string) (*iface.EmailListResult, error) {
	if _, err := s.find(storeID, id); err != nil {
		return nil, err
	}
	if len(lines) > iface.MaxEmailLines {
		return nil, common.NewAppError(http.StatusBadRequest, "the list has more than 50,000 lines")
	}
	res := &iface.EmailListResult{SkippedLines: []int{}}
	seen := map[string]bool{}
	rows := make([]repository.PromotionEmail, 0, len(lines))
	for i, line := range lines {
		email := iface.NormalizeEmail(line)
		switch {
		case email == "" || (i == 0 && email == "email"):
		case !emailPattern.MatchString(email):
			res.Skipped++
			if len(res.SkippedLines) < 20 {
				res.SkippedLines = append(res.SkippedLines, i+1)
			}
		case seen[email]:
			res.Duplicates++
		default:
			seen[email] = true
			rows = append(rows, repository.PromotionEmail{PromotionID: id, Email: email})
		}
	}
	res.Count = len(rows)
	err := s.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("promotion_id = ?", id).Delete(&repository.PromotionEmail{}).Error; err != nil {
			return err
		}
		if len(rows) == 0 {
			return nil
		}
		return tx.CreateInBatches(rows, 1000).Error
	})
	return res, err
}

func (s *Service) ClearEmails(storeID, id uuid.UUID) error {
	if _, err := s.find(storeID, id); err != nil {
		return err
	}
	return s.db.Where("promotion_id = ?", id).Delete(&repository.PromotionEmail{}).Error
}

// HasEmail is the back office's "Cek salah satu email".
func (s *Service) HasEmail(storeID, id uuid.UUID, email string) (bool, error) {
	if _, err := s.find(storeID, id); err != nil {
		return false, err
	}
	var n int64
	err := s.db.Model(&repository.PromotionEmail{}).Where("promotion_id = ? AND email = ?", id, iface.NormalizeEmail(email)).Count(&n).Error
	return n > 0, err
}

// CheckEmail is the cashier app's online check at a location: the email-only promotions running
// now whose list holds the email.
func (s *Service) CheckEmail(eventID uuid.UUID, email string) (*iface.EmailCheck, error) {
	promos, err := s.atLocation(eventID, true)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	running := make([]repository.Promotion, 0, len(promos))
	for _, p := range promos {
		if (p.StartsAt == nil || !now.Before(*p.StartsAt)) && (p.EndsAt == nil || !now.After(*p.EndsAt)) {
			running = append(running, p)
		}
	}
	listed, err := s.listing(running, iface.NormalizeEmail(email))
	if err != nil {
		return nil, err
	}
	ids := make([]uuid.UUID, 0, len(listed))
	for _, p := range running {
		if listed[p.ID] {
			ids = append(ids, p.ID)
		}
	}
	return &iface.EmailCheck{Registered: len(ids) > 0, PromotionIDs: ids}, nil
}

// forEmail drops the email-only promotions whose list lacks email (all of them when it is "").
func (s *Service) forEmail(promos []repository.Promotion, email string) ([]repository.Promotion, error) {
	listed, err := s.listing(promos, iface.NormalizeEmail(email))
	if err != nil {
		return nil, err
	}
	out := promos[:0]
	for _, p := range promos {
		if p.Customers != iface.CustomersEmailList || listed[p.ID] {
			out = append(out, p)
		}
	}
	return out, nil
}

// listing is the set of email-only promotions among promos that list email.
func (s *Service) listing(promos []repository.Promotion, email string) (map[uuid.UUID]bool, error) {
	ids := []uuid.UUID{}
	for _, p := range promos {
		if p.Customers == iface.CustomersEmailList {
			ids = append(ids, p.ID)
		}
	}
	out := map[uuid.UUID]bool{}
	if len(ids) == 0 || email == "" {
		return out, nil
	}
	var hits []uuid.UUID
	err := s.db.Model(&repository.PromotionEmail{}).Where("promotion_id IN ? AND email = ?", ids, email).Pluck("promotion_id", &hits).Error
	for _, id := range hits {
		out[id] = true
	}
	return out, err
}

// emailCounts is the size of every promotion's email list.
func (s *Service) emailCounts() (map[uuid.UUID]int, error) {
	var rows []struct {
		PromotionID uuid.UUID
		N           int
	}
	err := s.db.Model(&repository.PromotionEmail{}).Select("promotion_id, count(*) AS n").Group("promotion_id").Scan(&rows).Error
	out := make(map[uuid.UUID]int, len(rows))
	for _, r := range rows {
		out[r.PromotionID] = r.N
	}
	return out, err
}
