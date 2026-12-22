package telegram

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/igoroutine-courses/microservices.ecommerce.notifier/internal/entity"
)

type httpClient interface {
	Do(*http.Request) (*http.Response, error)
}

var _ httpClient = (*http.Client)(nil)

const requestTimeout = 5 * time.Second

type Client struct {
	http    httpClient
	baseURL string
	token   string
}

func New(baseURL, token string) *Client {
	return &Client{http: &http.Client{Timeout: requestTimeout}, baseURL: strings.TrimRight(baseURL, "/"), token: token}
}

func (c *Client) Send(ctx context.Context, chatID, text string) error {
	body, err := json.Marshal(map[string]string{"chat_id": chatID, "text": text})
	if err != nil {
		return entity.ErrInvalid
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/bot"+c.token+"/sendMessage", bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("%w: %v", entity.ErrDependency, err)
	}
	request.Header.Set("Content-Type", "application/json")
	response, err := c.http.Do(request)
	if err != nil {
		return fmt.Errorf("%w: %v", entity.ErrUnavailable, err)
	}
	defer response.Body.Close()
	if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
		return entity.ErrDependency
	}
	return nil
}
