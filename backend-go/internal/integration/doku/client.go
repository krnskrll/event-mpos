// Package doku talks to DOKU's SNAP QRIS API (one platform key set for every store).
package doku

import (
	"bytes"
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
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"strings"
	"sync"
	"time"

	paymentiface "github.com/krnskrll/event-mpos/internal/payment/iface"
)

const qrPath = "/snap-adapter/b2b/v1.0/qr/"

var wib = time.FixedZone("WIB", 7*3600)

type Client struct {
	base, clientID, secret string
	key                    *rsa.PrivateKey
	http                   *http.Client
	now                    func() time.Time

	mu      sync.Mutex
	token   string
	expires time.Time
}

var _ paymentiface.QrisProvider = (*Client)(nil)

// New reads the merchant private key (PKCS8 or PKCS1 PEM).
func New(base, clientID, secret string, privatePEM []byte) (*Client, error) {
	block, _ := pem.Decode(privatePEM)
	if block == nil {
		return nil, errors.New("doku: private key is not PEM")
	}
	var key *rsa.PrivateKey
	if k, err := x509.ParsePKCS8PrivateKey(block.Bytes); err == nil {
		key, _ = k.(*rsa.PrivateKey)
	} else if key, err = x509.ParsePKCS1PrivateKey(block.Bytes); err != nil {
		return nil, fmt.Errorf("doku: private key: %w", err)
	}
	if key == nil {
		return nil, errors.New("doku: private key is not RSA")
	}
	return &Client{base: strings.TrimRight(base, "/"), clientID: clientID, secret: secret, key: key,
		http: &http.Client{Timeout: 10 * time.Second}, now: time.Now}, nil
}

func (c *Client) stamp() string { return c.now().In(wib).Format("2006-01-02T15:04:05+07:00") }

func (c *Client) accessToken(ctx context.Context) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.token != "" && c.now().Before(c.expires) {
		return c.token, nil
	}
	ts := c.stamp()
	sum := sha256.Sum256([]byte(c.clientID + "|" + ts))
	sig, err := rsa.SignPKCS1v15(rand.Reader, c.key, crypto.SHA256, sum[:])
	if err != nil {
		return "", err
	}
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, c.base+"/authorization/v1/access-token/b2b", strings.NewReader(`{"grantType":"client_credentials"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-CLIENT-KEY", c.clientID)
	req.Header.Set("X-TIMESTAMP", ts)
	req.Header.Set("X-SIGNATURE", base64.StdEncoding.EncodeToString(sig))
	var out struct {
		ResponseCode, ResponseMessage, AccessToken string
		ExpiresIn                                  int
	}
	if err := c.do(req, &out); err != nil {
		return "", err
	}
	if out.AccessToken == "" {
		return "", fmt.Errorf("doku token: %s %s", out.ResponseCode, out.ResponseMessage)
	}
	c.token, c.expires = out.AccessToken, c.now().Add(time.Duration(out.ExpiresIn-60)*time.Second)
	return c.token, nil
}

// call signs body with HMAC-SHA512 over METHOD:path:token:sha256(body):timestamp.
func (c *Client) call(ctx context.Context, op string, body any, out any) error {
	token, err := c.accessToken(ctx)
	if err != nil {
		return err
	}
	raw, _ := json.Marshal(body)
	ts, path := c.stamp(), qrPath+op
	digest := sha256.Sum256(raw)
	mac := hmac.New(sha512.New, []byte(c.secret))
	mac.Write([]byte("POST:" + path + ":" + token + ":" + hex.EncodeToString(digest[:]) + ":" + ts))
	n, _ := rand.Int(rand.Reader, big.NewInt(1e15))
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, c.base+path, bytes.NewReader(raw))
	for k, v := range map[string]string{
		"Content-Type": "application/json", "Authorization": "Bearer " + token, "X-PARTNER-ID": c.clientID,
		"X-EXTERNAL-ID": fmt.Sprintf("%d%015d", c.now().Unix(), n), "X-TIMESTAMP": ts, "CHANNEL-ID": "H2H",
		"X-SIGNATURE": base64.StdEncoding.EncodeToString(mac.Sum(nil)),
	} {
		req.Header.Set(k, v)
	}
	return c.do(req, out)
}

func (c *Client) do(req *http.Request, out any) error {
	res, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	return json.NewDecoder(res.Body).Decode(out)
}

type reply struct {
	ResponseCode    string `json:"responseCode"`
	ResponseMessage string `json:"responseMessage"`
}

func (r reply) ok() error {
	if strings.HasPrefix(r.ResponseCode, "200") {
		return nil
	}
	return fmt.Errorf("doku: %s %s", r.ResponseCode, r.ResponseMessage)
}

func rupiah(n int64) string { return fmt.Sprintf("%d.00", n) }

func (c *Client) Generate(ctx context.Context, q paymentiface.QrisRequest) (*paymentiface.QrisCreated, error) {
	var out struct {
		reply
		ReferenceNo string `json:"referenceNo"`
		QrContent   string `json:"qrContent"`
	}
	err := c.call(ctx, "qr-mpm-generate", map[string]any{
		"partnerReferenceNo": q.PaymentID.String(),
		"amount":             map[string]string{"value": rupiah(q.Amount), "currency": "IDR"},
		"merchantId":         q.MerchantID, "terminalId": q.TerminalID,
		"validityPeriod": q.ExpiresAt.In(wib).Format("2006-01-02T15:04:05+07:00"),
		"additionalInfo": map[string]string{"postalCode": q.PostalCode, "feeType": "1"},
	}, &out)
	if err == nil {
		err = out.ok()
	}
	if err != nil {
		return nil, err
	}
	return &paymentiface.QrisCreated{QrContent: out.QrContent, ProviderRef: out.ReferenceNo}, nil
}

func (c *Client) Query(ctx context.Context, p paymentiface.QrisRef) (*paymentiface.QrisStatus, error) {
	var out struct {
		reply
		LatestTransactionStatus string `json:"latestTransactionStatus"`
		PaidTime                string `json:"paidTime"`
		Amount                  struct {
			Value json.Number `json:"value"`
		} `json:"amount"`
		AdditionalInfo struct {
			ApprovalCode string `json:"approvalCode"`
			IssuerName   string `json:"issuerName"`
		} `json:"additionalInfo"`
	}
	err := c.call(ctx, "qr-mpm-query", map[string]string{
		"originalReferenceNo": p.ProviderRef, "originalPartnerReferenceNo": p.PaymentID.String(),
		"serviceCode": "47", "merchantId": p.MerchantID,
	}, &out)
	if err == nil {
		err = out.ok()
	}
	if err != nil {
		return nil, err
	}
	amount, _ := out.Amount.Value.Float64()
	return &paymentiface.QrisStatus{Code: out.LatestTransactionStatus, Amount: int64(amount),
		ApprovalCode: out.AdditionalInfo.ApprovalCode, Issuer: out.AdditionalInfo.IssuerName}, nil
}

func (c *Client) Expire(ctx context.Context, p paymentiface.QrisRef) error {
	var out reply
	err := c.call(ctx, "qr-expire", map[string]string{
		"partnerReferenceNo": p.PaymentID.String(), "referenceNo": p.ProviderRef, "merchantId": p.MerchantID,
	}, &out)
	if err == nil {
		err = out.ok()
	}
	return err
}
