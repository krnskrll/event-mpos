package app_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync"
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

// fakeDoku answers like DOKU's sandbox: QRs stay pending until the test pays them.
type fakeDoku struct {
	mu      sync.Mutex
	made    []paymentiface.QrisRequest
	paid    map[uuid.UUID]bool
	expired map[uuid.UUID]bool
}

func (f *fakeDoku) Generate(_ context.Context, q paymentiface.QrisRequest) (*paymentiface.QrisCreated, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.made = append(f.made, q)
	return &paymentiface.QrisCreated{QrContent: "000201" + q.PaymentID.String(), ProviderRef: "REF-" + q.PaymentID.String()}, nil
}

func (f *fakeDoku) Query(_ context.Context, p paymentiface.QrisRef) (*paymentiface.QrisStatus, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, q := range f.made {
		if q.PaymentID == p.PaymentID && f.paid[p.PaymentID] {
			return &paymentiface.QrisStatus{Code: "00", Amount: q.Amount, ApprovalCode: "TW123", Issuer: "GoPay"}, nil
		}
	}
	return &paymentiface.QrisStatus{Code: "03"}, nil
}

func (f *fakeDoku) Expire(_ context.Context, p paymentiface.QrisRef) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.expired[p.PaymentID] = true
	return nil
}

func (f *fakeDoku) pay(id uuid.UUID) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.paid[id] = true
}

func TestQrisDynamic(t *testing.T) {
	a := testutil.NewApp(t)
	fake := &fakeDoku{paid: map[uuid.UUID]bool{}, expired: map[uuid.UUID]bool{}}
	a.Payments.SetQrisProvider(fake)
	bhoomyStore := uuid.New()
	store := posStore(t, a, bhoomyStore)
	ev := a.ActiveEventIn(store)
	p := a.ProductIn(store, "100000")
	if err := a.DB.Create(&productrepo.LocationItem{LocationID: ev.ID, ItemVariantID: p.Default().ID, Active: true}).Error; err != nil {
		t.Fatal(err)
	}
	d := a.PairDevice(ev.ID)
	kasir := a.NewStaff(store, staffiface.RoleKasir, ev.ID)
	qr := func(key string) *httptestResult {
		return result(a.DeviceDo(http.MethodPost, "/api/me/events/"+ev.ID.String()+"/payments/qris",
			J{"idempotencyKey": key, "customer": J{"name": "C"}, "lines": []J{{"productId": p.ID, "qty": 1}}}, d, kasir.ID))
	}
	status := func(id uuid.UUID) paymentiface.Qris {
		return ok[paymentiface.Qris](t, a.DeviceDo(http.MethodGet, "/api/me/payments/"+id.String(), nil, d, kasir.ID), http.StatusOK)
	}
	notify := func(id uuid.UUID) {
		rec := a.Send(http.MethodPost, "/api/payments/doku/qris/notify", J{"originalPartnerReferenceNo": id, "latestTransactionStatus": "00"}, nil)
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "2005600") {
			t.Fatalf("notify: %d %s", rec.Code, rec.Body.String())
		}
	}
	locPath := "/locations/" + ev.ID.String()

	// Locked until the Bhoomy team enters the store's DOKU merchant.
	if code := qr(uuid.NewString()).code; code != http.StatusConflict {
		t.Fatalf("QR before DOKU is active: %d", code)
	}
	if rec := a.Back(http.MethodPut, locPath, J{"paymentMethods": []string{"CASH", "QRIS_DYNAMIC"}}, bhoomyStore); rec.Code != http.StatusConflict {
		t.Fatalf("switch on before active: %d", rec.Code)
	}
	if got := ok[paymentiface.Doku](t, a.Back(http.MethodPost, "/store/doku-request", J{"whatsapp": "0812-3456-7890"}, bhoomyStore), http.StatusOK); got.Status != paymentiface.DokuPending {
		t.Fatalf("request: %+v", got)
	}
	if rec := a.Back(http.MethodPut, "/store/doku", J{"status": "ACTIVE"}, bhoomyStore); rec.Code != http.StatusBadRequest {
		t.Fatalf("ACTIVE without merchant: %d", rec.Code)
	}
	ok[paymentiface.Doku](t, a.Back(http.MethodPut, "/store/doku", J{"status": "ACTIVE", "merchantId": "21828", "postalCode": "12190"}, bhoomyStore), http.StatusOK)
	if got := ok[J](t, a.Back(http.MethodGet, "/store/doku", nil, bhoomyStore), http.StatusOK); got["status"] != "ACTIVE" || got["merchantId"] != nil {
		t.Fatalf("owner view %v: status only, no merchant id", got)
	}
	ok[eventiface.EventResponse](t, a.Back(http.MethodPut, locPath, J{"paymentMethods": []string{"CASH", "QRIS_DYNAMIC"}}, bhoomyStore), http.StatusOK)

	// Paid: DOKU's message triggers a query; the server saves the order itself.
	key := uuid.NewString()
	first := qr(key).qris(t)
	if first.Status != paymentiface.StatusPending || first.Amount != 100000 || first.QrContent == "" {
		t.Fatalf("created %+v", first)
	}
	if m := fake.made[0]; m.MerchantID != "21828" || m.PostalCode != "12190" || m.TerminalID != strings.ReplaceAll(ev.Code, "-", "") {
		t.Fatalf("sent to DOKU %+v", m)
	}
	again := qr(key).qris(t) // a new QR for the same cart switches the first one off
	if !fake.expired[first.ID] || status(first.ID).Status != paymentiface.StatusExpired {
		t.Fatal("the first QR should be switched off")
	}
	if status(again.ID).Status != paymentiface.StatusPending {
		t.Fatal("unpaid QR should stay pending")
	}
	fake.pay(again.ID)
	notify(again.ID)
	paid := status(again.ID)
	if paid.Status != paymentiface.StatusPaid || paid.OrderID == nil || paid.Reference != "TW123" || paid.Late {
		t.Fatalf("paid %+v", paid)
	}
	conf, err := a.Orders.Submit(ev.ID, kasir.ID, orderiface.SubmitOrderRequest{IdempotencyKey: key, Customer: orderiface.CustomerInfo{Name: "C"},
		Lines: []orderiface.OrderLineRequest{{ProductID: p.ID, Qty: 1}}, Payment: &paymentiface.Request{Method: paymentiface.QrisDynamic, PaymentID: &again.ID}})
	if err != nil || !conf.Duplicate || conf.ID != *paid.OrderID || conf.Payment.Issuer != "GoPay" {
		t.Fatalf("the app's own upload: %+v %v", conf, err)
	}

	// Paid after the sale finished in cash: kept as QRIS terlambat, no second order.
	key2 := uuid.NewString()
	late := qr(key2).qris(t)
	cash := int64(100000)
	if _, err := a.Orders.Submit(ev.ID, kasir.ID, orderiface.SubmitOrderRequest{IdempotencyKey: key2, Customer: orderiface.CustomerInfo{Name: "C"},
		Lines: []orderiface.OrderLineRequest{{ProductID: p.ID, Qty: 1}}, Payment: &paymentiface.Request{Method: paymentiface.Cash, CashReceived: &cash}}); err != nil {
		t.Fatal(err)
	}
	fake.pay(late.ID)
	notify(late.ID)
	if got := status(late.ID); got.Status != paymentiface.StatusPaid || !got.Late || got.OrderID != nil {
		t.Fatalf("late %+v", got)
	}
	day, _ := reportsvc.Day(reportsvc.Today(time.Now()))
	if r, err := a.Reports.Sales(ev.ID, day, day, time.Now()); err != nil || len(r.LateQris) != 1 || r.LateQris[0].Staff != kasir.Name || len(r.Methods) != 2 {
		t.Fatalf("report %+v %v", r, err)
	}

	// Ganti metode switches the QR off at DOKU.
	gone := qr(uuid.NewString()).qris(t)
	cancelled := ok[paymentiface.Qris](t, a.DeviceDo(http.MethodPost, "/api/me/payments/"+gone.ID.String()+"/cancel", nil, d, kasir.ID), http.StatusOK)
	if cancelled.Status != paymentiface.StatusExpired || !fake.expired[gone.ID] || cancelled.QrContent != "" {
		t.Fatalf("cancel %+v", cancelled)
	}

	// Suspending the store switches QRIS Dinamis off at its locations.
	ok[paymentiface.Doku](t, a.Back(http.MethodPut, "/store/doku", J{"status": "NONE"}, bhoomyStore), http.StatusOK)
	if loc := ok[eventiface.EventResponse](t, a.Back(http.MethodGet, locPath, nil, bhoomyStore), http.StatusOK); strings.Join(loc.PaymentMethods, ",") != "CASH" {
		t.Fatalf("after suspend: %v", loc.PaymentMethods)
	}
}

type httptestResult struct {
	code int
	body []byte
}

func result(rec interface {
	Result() *http.Response
}) *httptestResult {
	res := rec.Result()
	defer res.Body.Close()
	buf := new(strings.Builder)
	_, _ = io.Copy(buf, res.Body)
	return &httptestResult{code: res.StatusCode, body: []byte(buf.String())}
}

func (r *httptestResult) qris(t *testing.T) paymentiface.Qris {
	t.Helper()
	var q paymentiface.Qris
	if r.code != http.StatusOK || json.Unmarshal(r.body, &q) != nil {
		t.Fatalf("qris: %d %s", r.code, r.body)
	}
	return q
}
