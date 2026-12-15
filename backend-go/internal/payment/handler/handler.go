package handler

import (
	"encoding/json"
	"io"
	"log"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	authiface "github.com/krnskrll/event-mpos/internal/auth/iface"
	orderiface "github.com/krnskrll/event-mpos/internal/order/iface"
	"github.com/krnskrll/event-mpos/internal/payment/iface"
	"github.com/krnskrll/event-mpos/internal/payment/service"
	"github.com/krnskrll/event-mpos/internal/platform/common"
)

type Handler struct{ svc *service.Service }

func NewHandler(svc *service.Service) *Handler { return &Handler{svc: svc} }

func reply(c *gin.Context, v any, err error) {
	if err != nil {
		common.Fail(c, err)
		return
	}
	c.JSON(http.StatusOK, v)
}

func paymentID(c *gin.Context) (uuid.UUID, bool) {
	id, err := uuid.Parse(c.Param("paymentId"))
	if err != nil {
		common.AbortError(c, http.StatusBadRequest, "Invalid payment id")
	}
	return id, err == nil
}

// CreateQris: POST /api/me/events/:eventId/payments/qris with the order as it will be submitted.
func (h *Handler) CreateQris(c *gin.Context) {
	var cart orderiface.SubmitOrderRequest
	if err := c.ShouldBindJSON(&cart); err != nil {
		common.AbortError(c, http.StatusBadRequest, common.BindingMessage(err))
		return
	}
	p, _ := authiface.PrincipalFrom(c)
	device := p.DeviceID.String()
	cart.DeviceID = &device
	q, err := h.svc.CreateQris(c.Request.Context(), p.LocationID, p.UserID, cart)
	reply(c, q, err)
}

func (h *Handler) Qris(c *gin.Context) {
	if id, ok := paymentID(c); ok {
		p, _ := authiface.PrincipalFrom(c)
		q, err := h.svc.Qris(c.Request.Context(), id, p.LocationID)
		reply(c, q, err)
	}
}

func (h *Handler) CancelQris(c *gin.Context) {
	if id, ok := paymentID(c); ok {
		p, _ := authiface.PrincipalFrom(c)
		q, err := h.svc.CancelQris(c.Request.Context(), id, p.LocationID)
		reply(c, q, err)
	}
}

// Notify: DOKU's payment message (public). It only triggers a check with DOKU, so a forged
// message can't mark anything paid. Headers are logged without their values' secrets.
func (h *Handler) Notify(c *gin.Context) {
	raw, _ := io.ReadAll(io.LimitReader(c.Request.Body, 64<<10))
	var body struct {
		OriginalPartnerReferenceNo string `json:"originalPartnerReferenceNo"`
		PartnerReferenceNo         string `json:"partnerReferenceNo"`
		LatestTransactionStatus    string `json:"latestTransactionStatus"`
	}
	_ = json.Unmarshal(raw, &body)
	ref := body.OriginalPartnerReferenceNo
	if ref == "" {
		ref = body.PartnerReferenceNo
	}
	log.Printf("doku notify: ref=%s status=%s ts=%s ext=%s signed=%t", ref, body.LatestTransactionStatus,
		c.GetHeader("X-TIMESTAMP"), c.GetHeader("X-EXTERNAL-ID"), c.GetHeader("X-SIGNATURE") != "")
	h.svc.Notify(c.Request.Context(), ref)
	c.JSON(http.StatusOK, gin.H{"responseCode": "2005600", "responseMessage": "Successful"})
}

// ---- back office: the store's DOKU status ----

func (h *Handler) Doku(c *gin.Context) {
	d, err := h.svc.Doku(authiface.StoreOf(c))
	if err == nil {
		d.MerchantID, d.PostalCode, d.WhatsApp = nil, nil, nil
	}
	reply(c, d, err)
}

func (h *Handler) RequestDoku(c *gin.Context) {
	var req iface.DokuRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		common.AbortError(c, http.StatusBadRequest, common.BindingMessage(err))
		return
	}
	d, err := h.svc.RequestDoku(authiface.StoreOf(c), req)
	reply(c, d, err)
}

// SetDoku is for the Bhoomy team only (Bhoomy admin); the owner's Bhoomy forwarder never sends it.
func (h *Handler) SetDoku(c *gin.Context) {
	var req iface.DokuUpdate
	if err := c.ShouldBindJSON(&req); err != nil {
		common.AbortError(c, http.StatusBadRequest, common.BindingMessage(err))
		return
	}
	d, err := h.svc.SetDoku(authiface.StoreOf(c), req)
	reply(c, d, err)
}
