package grpc

import (
	"context"

	"github.com/igoroutine-courses/microservices.ecommerce.loms/internal/entity"
	billing "github.com/igoroutine-courses/microservices.ecommerce.pkg/generated/billing/api/billing/v1"
)

type Client struct {
	client billing.BillingClient
}

func New(client billing.BillingClient) *Client {
	return &Client{client: client}
}

func (c *Client) Create(ctx context.Context, externalID, userID string, amount uint64, currency string) (entity.Payment, error) {
	result, err := c.client.CreatePayment(ctx, &billing.CreatePaymentRequest{ExternalId: externalID, UserId: userID, AmountMinor: int64(amount), Currency: currency})
	if err != nil {
		return entity.Payment{}, err
	}
	return convert(result), nil
}

func (c *Client) Get(ctx context.Context, externalID string) (entity.Payment, error) {
	result, err := c.client.GetPayment(ctx, &billing.GetPaymentRequest{ExternalId: externalID})
	if err != nil {
		return entity.Payment{}, err
	}
	return convert(result), nil
}

func convert(payment *billing.Payment) entity.Payment {
	status := "PAYMENT_STATUS_UNSPECIFIED"
	switch payment.GetStatus() {
	case billing.PaymentStatus_PAYMENT_STATUS_SUCCEEDED:
		status = "PAYMENT_STATUS_SUCCEEDED"
	case billing.PaymentStatus_PAYMENT_STATUS_DECLINED:
		status = "PAYMENT_STATUS_DECLINED"
	case billing.PaymentStatus_PAYMENT_STATUS_UNSPECIFIED:
	}
	return entity.Payment{PaymentID: payment.GetPaymentId(), ExternalID: payment.GetExternalId(), AmountMinor: uint64(payment.GetAmountMinor()), Currency: payment.GetCurrency(), Status: status, RiskScore: payment.GetRiskScore(), ModelVersion: payment.GetModelVersion(), DeclineReason: payment.GetDeclineReason(), Resolved: true}
}
