package app_test

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	eventiface "github.com/krnskrll/event-mpos/internal/event/iface"
	orderiface "github.com/krnskrll/event-mpos/internal/order/iface"
	paymentiface "github.com/krnskrll/event-mpos/internal/payment/iface"
	productrepo "github.com/krnskrll/event-mpos/internal/product/repository"
	reportsvc "github.com/krnskrll/event-mpos/internal/report/service"
	staffiface "github.com/krnskrll/event-mpos/internal/staff/iface"
	"github.com/krnskrll/event-mpos/internal/testutil"
)

func TestPayments(t *testing.T) {
	a := testutil.NewApp(t)
	bhoomyStore := uuid.New()
	store := posStore(t, a, bhoomyStore)
	ev := a.ActiveEventIn(store)
	p := a.ProductIn(store, "100000")
	if err := a.DB.Create(&productrepo.LocationItem{LocationID: ev.ID, ItemVariantID: p.Default().ID, Active: true}).Error; err != nil {
		t.Fatal(err)
	}
	path := "/locations/" + ev.ID.String()

	// Location: flow B with Tunai, Kartu EDC, QRIS EDC by default; at least one method unless pay elsewhere.
	loc := ok[eventiface.EventResponse](t, a.Back(http.MethodGet, path, nil, bhoomyStore), http.StatusOK)
	if loc.PayElsewhere || strings.Join(loc.PaymentMethods, ",") != "CASH,CARD_EDC,QRIS_EDC" {
		t.Fatalf("defaults %v %v", loc.PayElsewhere, loc.PaymentMethods)
	}
	for _, body := range []J{{"paymentMethods": []string{}}, {"paymentMethods": []string{"QRIS_DYNAMIC"}}, {"paymentMethods": []string{"CASH", "CASH"}}} {
		if rec := a.Back(http.MethodPut, path, body, bhoomyStore); rec.Code != http.StatusBadRequest {
			t.Errorf("%v: %d, want 400", body, rec.Code)
		}
	}
	ok[eventiface.EventResponse](t, a.Back(http.MethodPut, path, J{"payElsewhere": true, "paymentMethods": []string{}}, bhoomyStore), http.StatusOK)
	loc = ok[eventiface.EventResponse](t, a.Back(http.MethodPut, path, J{"payElsewhere": false, "paymentMethods": []string{"CASH", "CARD_EDC"}}, bhoomyStore), http.StatusOK)
	if loc.PayElsewhere || len(loc.PaymentMethods) != 2 {
		t.Fatalf("saved %v %v", loc.PayElsewhere, loc.PaymentMethods)
	}
	if snap, err := a.Events.SnapshotForEvent(ev.ID); err != nil || strings.Join(snap.Event.PaymentMethods, ",") != "CASH,CARD_EDC" {
		t.Fatalf("snapshot methods %v %v", snap, err)
	}

	// Orders carry the payment; the server checks it against its own total.
	kasir, sari := a.NewStaff(store, staffiface.RoleKasir, ev.ID), a.NewStaff(store, staffiface.RoleSupervisor, ev.ID)
	submit := func(pay *paymentiface.Request) (*orderiface.OrderConfirmation, error) {
		return a.Orders.Submit(ev.ID, kasir.ID, orderiface.SubmitOrderRequest{IdempotencyKey: uuid.NewString(),
			Customer: orderiface.CustomerInfo{Name: "C"}, Lines: []orderiface.OrderLineRequest{{ProductID: p.ID, Qty: 1}}, Payment: pay})
	}
	cash := func(n int64) *paymentiface.Request { return &paymentiface.Request{Method: paymentiface.Cash, CashReceived: &n} }
	for name, pay := range map[string]*paymentiface.Request{
		"cash short":        cash(99000),
		"card without code": {Method: paymentiface.CardEDC, Reference: str("  ")},
		"unknown method":    {Method: "GOPAY"},
	} {
		if _, err := submit(pay); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	paid, err := submit(cash(150000))
	if err != nil || paid.Payment == nil || *paid.Payment.Change != 50000 || paid.Payment.Amount != 100000 {
		t.Fatalf("cash order %+v %v", paid, err)
	}
	if card, err := submit(&paymentiface.Request{Method: paymentiface.QrisEDC, Reference: str(" 004512 ")}); err != nil || card.Payment.Reference != "004512" {
		t.Fatalf("QRIS EDC order %+v %v", card, err)
	}
	if slip, err := submit(nil); err != nil || slip.Payment != nil {
		t.Fatalf("order without payment %+v %v", slip, err)
	}

	// Cancelling a paid order cancels its payment; the report counts by method and by cashier.
	if _, err := a.Orders.Cancel(paid.ID, kasir.ID, sari.Name, nil, false); err != nil {
		t.Fatal(err)
	}
	var status string
	a.DB.Raw("SELECT status FROM pos_payments WHERE order_id = ?", paid.ID).Scan(&status)
	if status != paymentiface.StatusCancelled {
		t.Errorf("payment after cancel: %q", status)
	}
	day, _ := reportsvc.Day(reportsvc.Today(time.Now()))
	r, err := a.Reports.Sales(ev.ID, day, day, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	got := []string{}
	for _, m := range r.Methods {
		got = append(got, m.Method+":"+m.Amount.String())
	}
	if strings.Join(got, ",") != "QRIS_EDC:100000,ELSEWHERE:100000" || len(r.Staff) != 1 || r.Staff[0].Name != kasir.Name || !r.Staff[0].Total.Equal(r.TotalRevenue) {
		t.Errorf("report methods %v staff %+v", got, r.Staff)
	}
}
