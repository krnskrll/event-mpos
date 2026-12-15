package doku

import (
	"context"
	"crypto"
	"crypto/hmac"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/sha512"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	paymentiface "github.com/krnskrll/event-mpos/internal/payment/iface"
)

// The fake checks both signatures the way DOKU's sandbox accepted them (P1, 2026-12-15).
func TestClientSignsLikeDoku(t *testing.T) {
	key, _ := rsa.GenerateKey(rand.Reader, 2048)
	der, _ := x509.MarshalPKCS8PrivateKey(key)
	tokens, bodies := 0, map[string]map[string]any{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		ts := r.Header.Get("X-TIMESTAMP")
		if r.URL.Path == "/authorization/v1/access-token/b2b" {
			tokens++
			sum := sha256.Sum256([]byte("BRN-1|" + ts))
			sig, _ := base64.StdEncoding.DecodeString(r.Header.Get("X-SIGNATURE"))
			if rsa.VerifyPKCS1v15(&key.PublicKey, crypto.SHA256, sum[:], sig) != nil {
				t.Error("token signature")
			}
			_, _ = w.Write([]byte(`{"responseCode":"2007300","accessToken":"tok","expiresIn":900}`))
			return
		}
		digest := sha256.Sum256(raw)
		mac := hmac.New(sha512.New, []byte("SK-1"))
		mac.Write([]byte("POST:" + r.URL.Path + ":tok:" + hex.EncodeToString(digest[:]) + ":" + ts))
		if r.Header.Get("X-SIGNATURE") != base64.StdEncoding.EncodeToString(mac.Sum(nil)) || r.Header.Get("X-PARTNER-ID") != "BRN-1" {
			t.Errorf("%s signature", r.URL.Path)
		}
		var b map[string]any
		_ = json.Unmarshal(raw, &b)
		bodies[r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]] = b
		switch {
		case strings.HasSuffix(r.URL.Path, "qr-mpm-generate"):
			_, _ = w.Write([]byte(`{"responseCode":"2004700","referenceNo":"R1","qrContent":"000201"}`))
		case strings.HasSuffix(r.URL.Path, "qr-mpm-query"):
			_, _ = w.Write([]byte(`{"responseCode":"2005100","latestTransactionStatus":"00","amount":{"value":10000.00,"currency":"IDR"},"additionalInfo":{"approvalCode":"TW1","issuerName":"UOB"}}`))
		default:
			_, _ = w.Write([]byte(`{"responseCode":"2000000"}`))
		}
	}))
	defer srv.Close()

	c, err := New(srv.URL, "BRN-1", "SK-1", pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}))
	if err != nil {
		t.Fatal(err)
	}
	ctx, id := context.Background(), uuid.New()
	qr, err := c.Generate(ctx, paymentiface.QrisRequest{PaymentID: id, Amount: 10000, MerchantID: "21828", TerminalID: "A01", PostalCode: "12190", ExpiresAt: time.Now()})
	if err != nil || qr.ProviderRef != "R1" || qr.QrContent != "000201" {
		t.Fatalf("generate %+v %v", qr, err)
	}
	if g := bodies["qr-mpm-generate"]; g["amount"].(map[string]any)["value"] != "10000.00" || g["partnerReferenceNo"] != id.String() {
		t.Fatalf("generate body %v", g)
	}
	ref := paymentiface.QrisRef{PaymentID: id, ProviderRef: "R1", MerchantID: "21828"}
	st, err := c.Query(ctx, ref)
	if err != nil || !st.Paid() || st.Amount != 10000 || st.ApprovalCode != "TW1" || st.Issuer != "UOB" {
		t.Fatalf("query %+v %v", st, err)
	}
	if err := c.Expire(ctx, ref); err != nil || bodies["qr-expire"]["referenceNo"] != "R1" {
		t.Fatalf("expire %v %v", bodies["qr-expire"], err)
	}
	if tokens != 1 {
		t.Errorf("token fetched %d times, want 1 (cached)", tokens)
	}
}
