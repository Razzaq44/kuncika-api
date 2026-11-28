package payment

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const snapRequestTimeout = 10 * time.Second

type SnapClient interface {
	CreateTransaction(ctx context.Context, order Order) (SnapResponse, error)
}

type SnapResponse struct {
	Token       string `json:"token"`
	RedirectURL string `json:"redirect_url"`
}

type CoreClient interface {
	TransactionStatus(ctx context.Context, orderID string) (TransactionStatus, error)
	CancelTransaction(ctx context.Context, orderID string) error
}

type TransactionStatus struct {
	OrderID           string `json:"order_id"`
	StatusCode        string `json:"status_code"`
	GrossAmount       string `json:"gross_amount"`
	TransactionStatus string `json:"transaction_status"`
	FraudStatus       string `json:"fraud_status"`
}

type MidtransClient struct {
	baseURL    string
	apiURL     string
	serverKey  string
	httpClient *http.Client
}

type snapRequest struct {
	TransactionDetails snapTransactionDetails `json:"transaction_details"`
	CustomerDetails    snapCustomerDetails    `json:"customer_details"`
	Expiry             snapExpiry             `json:"expiry"`
}

type snapTransactionDetails struct {
	OrderID     string `json:"order_id"`
	GrossAmount int64  `json:"gross_amount"`
}

type snapCustomerDetails struct {
	FirstName string `json:"first_name"`
	Email     string `json:"email"`
	Phone     string `json:"phone,omitempty"`
}

type snapExpiry struct {
	StartTime string `json:"start_time"`
	Unit      string `json:"unit"`
	Duration  int    `json:"duration"`
}

func NewMidtransClient(baseURL, apiURL, serverKey string) *MidtransClient {
	return &MidtransClient{
		baseURL:    strings.TrimRight(baseURL, "/"),
		apiURL:     strings.TrimRight(apiURL, "/"),
		serverKey:  serverKey,
		httpClient: &http.Client{Timeout: snapRequestTimeout},
	}
}

func (c *MidtransClient) CreateTransaction(ctx context.Context, order Order) (SnapResponse, error) {
	payload := snapRequest{
		TransactionDetails: snapTransactionDetails{OrderID: order.OrderID, GrossAmount: order.GrossAmount},
		CustomerDetails:    snapCustomerDetails{FirstName: order.CustomerName, Email: order.CustomerEmail, Phone: order.CustomerPhone},
		Expiry: snapExpiry{
			StartTime: order.StartTime.In(wib).Format("2006-01-02 15:04:05 -0700"),
			Unit:      "minute",
			Duration:  order.ExpiryMinutes,
		},
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return SnapResponse{}, err
	}

	request, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/snap/v1/transactions", bytes.NewReader(body))
	if err != nil {
		return SnapResponse{}, err
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Accept", "application/json")
	request.Header.Set("Authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte(c.serverKey+":")))

	response, err := c.httpClient.Do(request)
	if err != nil {
		return SnapResponse{}, err
	}
	defer response.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(response.Body, 1<<20))
	if err != nil {
		return SnapResponse{}, err
	}
	if response.StatusCode != http.StatusCreated && response.StatusCode != http.StatusOK {
		return SnapResponse{}, fmt.Errorf("midtrans snap returned %d: %s", response.StatusCode, truncate(string(raw), 300))
	}

	var result SnapResponse
	if err := json.Unmarshal(raw, &result); err != nil {
		return SnapResponse{}, fmt.Errorf("midtrans snap response: %w", err)
	}
	if result.Token == "" || result.RedirectURL == "" {
		return SnapResponse{}, fmt.Errorf("midtrans snap response missing token or redirect_url: %s", truncate(string(raw), 300))
	}
	return result, nil
}

func truncate(text string, limit int) string {
	if len(text) <= limit {
		return text
	}
	return text[:limit]
}

func (c *MidtransClient) TransactionStatus(ctx context.Context, orderID string) (TransactionStatus, error) {
	raw, status, err := c.coreRequest(ctx, http.MethodGet, orderID, "status")
	if err != nil {
		return TransactionStatus{}, err
	}
	if status < 200 || status > 299 {
		return TransactionStatus{}, fmt.Errorf("midtrans status returned %d: %s", status, truncate(string(raw), 300))
	}
	var result TransactionStatus
	if err := json.Unmarshal(raw, &result); err != nil {
		return TransactionStatus{}, fmt.Errorf("midtrans status response: %w", err)
	}
	return result, nil
}

func (c *MidtransClient) CancelTransaction(ctx context.Context, orderID string) error {
	raw, status, err := c.coreRequest(ctx, http.MethodPost, orderID, "cancel")
	if err != nil {
		return err
	}
	if status < 200 || status > 299 {
		return fmt.Errorf("midtrans cancel returned %d: %s", status, truncate(string(raw), 300))
	}
	return nil
}

func (c *MidtransClient) coreRequest(ctx context.Context, method, orderID, action string) ([]byte, int, error) {
	address := c.apiURL + "/v2/" + url.PathEscape(orderID) + "/" + action
	request, err := http.NewRequestWithContext(ctx, method, address, nil)
	if err != nil {
		return nil, 0, err
	}
	request.Header.Set("Accept", "application/json")
	request.Header.Set("Authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte(c.serverKey+":")))

	response, err := c.httpClient.Do(request)
	if err != nil {
		return nil, 0, err
	}
	defer response.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(response.Body, 1<<20))
	return raw, response.StatusCode, err
}
