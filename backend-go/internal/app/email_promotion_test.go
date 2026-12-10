package app_test

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"

	orderiface "github.com/krnskrll/event-mpos/internal/order/iface"
	productrepo "github.com/krnskrll/event-mpos/internal/product/repository"
	promotioniface "github.com/krnskrll/event-mpos/internal/promotion/iface"
	staffiface "github.com/krnskrll/event-mpos/internal/staff/iface"
	"github.com/krnskrll/event-mpos/internal/testutil"
)

// Promotion for registered emails (Parastore): an uploaded list per promotion, checked online by the
// cashier app and again by the server when the order arrives.
func TestEmailPromotion(t *testing.T) {
	a := testutil.NewApp(t)
	bhoomyStore := uuid.New()
	store := posStore(t, a, bhoomyStore)
	ev := a.ActiveEventIn(store)
	p := a.ProductIn(store, "100000")
	if err := a.DB.Create(&productrepo.LocationItem{LocationID: ev.ID, ItemVariantID: p.Default().ID, Active: true}).Error; err != nil {
		t.Fatal(err)
	}

	promo := ok[promotioniface.PromotionResponse](t, a.Back(http.MethodPost, "/promotions",
		J{"name": "Member Parastore 25%", "type": "PERCENTAGE", "percentOff": 25, "customers": "EMAIL_LIST"}, bhoomyStore), http.StatusCreated)
	if promo.Customers != promotioniface.CustomersEmailList || promo.EmailCount != 0 {
		t.Fatalf("created %+v: want an email-only promotion with an empty list", promo)
	}
	path := "/promotions/" + promo.ID.String()

	// Upload: header and blank lines ignored, trimmed and lower-cased, bad lines reported, duplicates once.
	res := ok[promotioniface.EmailListResult](t, a.Back(http.MethodPut, path+"/emails",
		J{"lines": []string{"email", " Rina@Gmail.com ", "not-an-email", "budi@parastore.id", "", "rina@gmail.com"}}, bhoomyStore), http.StatusOK)
	if res.Count != 2 || res.Skipped != 1 || len(res.SkippedLines) != 1 || res.SkippedLines[0] != 3 || res.Duplicates != 1 {
		t.Fatalf("upload %+v: want 2 emails, line 3 skipped, 1 duplicate", res)
	}
	if got := ok[promotioniface.PromotionResponse](t, a.Back(http.MethodGet, path, nil, bhoomyStore), http.StatusOK); got.EmailCount != 2 {
		t.Errorf("emailCount %d, want 2", got.EmailCount)
	}
	inList := func(email string) bool {
		t.Helper()
		return ok[J](t, a.Back(http.MethodGet, path+"/emails/check?email="+url.QueryEscape(email), nil, bhoomyStore), http.StatusOK)["registered"] == true
	}
	if !inList("RINA@gmail.com ") || inList("andi@mail.com") {
		t.Error("back-office check: want rina registered, andi not")
	}

	// The cashier app checks online; the snapshot marks the promotion as email-only.
	d := a.PairDevice(ev.ID)
	staff := a.NewStaff(store, staffiface.RoleKasir, ev.ID)
	check := func(email string) J {
		t.Helper()
		rec := a.DeviceDo(http.MethodPost, "/api/me/events/"+ev.ID.String()+"/promotions/email-check", J{"email": email}, d, staff.ID)
		return ok[J](t, rec, http.StatusOK)
	}
	if got := check("Rina@gmail.com"); got["registered"] != true || len(got["promotionIds"].([]any)) != 1 || got["promotionIds"].([]any)[0] != promo.ID.String() {
		t.Errorf("device check rina: %v", got)
	}
	if got := check("andi@mail.com"); got["registered"] != false || len(got["promotionIds"].([]any)) != 0 {
		t.Errorf("device check andi: %v", got)
	}
	snap, err := a.Events.SnapshotForEvent(ev.ID)
	if err != nil || len(snap.Promotions) != 1 || snap.Promotions[0].(promotioniface.PromotionSnapshotDto).Customers != promotioniface.CustomersEmailList {
		t.Fatalf("snapshot promotions %+v (%v)", snap.Promotions, err)
	}

	// The server prices the order again: 25% only for an email on the list, and the order keeps it.
	sell := func(email *string) *orderiface.OrderConfirmation {
		t.Helper()
		o, err := a.Orders.Submit(ev.ID, uuid.New(), orderiface.SubmitOrderRequest{
			IdempotencyKey: uuid.NewString(), Customer: orderiface.CustomerInfo{Name: "Walk-in", Email: email},
			Lines: []orderiface.OrderLineRequest{{ProductID: p.ID, Qty: 1}},
		})
		if err != nil {
			t.Fatal(err)
		}
		return o
	}
	str := func(s string) *string { return &s }
	with := sell(str(" Rina@gmail.com"))
	if with.Discount.String() != "25000" || with.PromotionName == nil || *with.PromotionName != "Member Parastore 25%" {
		t.Errorf("registered email: discount %s promo %v, want 25000 Member Parastore 25%%", with.Discount, with.PromotionName)
	}
	var stored string
	a.DB.Raw("SELECT customer_email FROM orders WHERE id = ?", with.ID).Scan(&stored)
	if stored != "rina@gmail.com" {
		t.Errorf("order customer_email %q, want rina@gmail.com", stored)
	}
	for name, email := range map[string]*string{"no email": nil, "not on the list": str("andi@mail.com")} {
		if o := sell(email); !o.Discount.IsZero() {
			t.Errorf("%s: discount %s, want none", name, o.Discount)
		}
	}

	// Limits and isolation, then Hapus empties the list.
	big := make([]string, 50001)
	for i := range big {
		big[i] = "u" + strings.Repeat("x", 3) + "@mail.com"
	}
	if rec := a.Back(http.MethodPut, path+"/emails", J{"lines": big}, bhoomyStore); rec.Code != http.StatusBadRequest {
		t.Errorf("50,001 lines: got %d, want 400", rec.Code)
	}
	if rec := a.Back(http.MethodPut, path+"/emails", J{"lines": []string{"x@y.com"}}, uuid.New()); rec.Code != http.StatusNotFound {
		t.Errorf("another store uploading: got %d, want 404", rec.Code)
	}
	if rec := a.Back(http.MethodDelete, path+"/emails", nil, bhoomyStore); rec.Code != http.StatusNoContent {
		t.Fatalf("clear: got %d, want 204", rec.Code)
	}
	if inList("rina@gmail.com") || !sell(str("rina@gmail.com")).Discount.IsZero() {
		t.Error("after Hapus: want no registered emails and no discount")
	}
}
