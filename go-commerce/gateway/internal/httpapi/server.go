package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/igoroutine-courses/microservices.ecommerce.gateway/docs"
	"github.com/igoroutine-courses/microservices.ecommerce.gateway/internal/authn"
)

type Backend interface {
	Call(context.Context, string, json.RawMessage) (json.RawMessage, error)
}

const (
	InvalidArgument     = 3
	NotFound            = 5
	DeadlineExceeded    = 4
	Unimplemented       = 12
	Internal            = 13
	Unavailable         = 14
	Unauthenticated     = 16
	PermissionDenied    = 7
	ResourceExhausted   = 8
	nullValue           = "null"
	chatIDField         = "chat_id"
	methodNotAllowed    = "method not allowed"
	maxRequestBytes     = 1 << 20
	backendTimeout      = 8 * time.Second
	clientClosedRequest = 499
	skuField            = "sku"
	limitField          = "limit"
	listCartOperation   = "/v1/cart/list"
	ordersPrefix        = "/v1/orders/"
	userIDField         = "user_id"
	orderIDField        = "order_id"
	missingResource     = "resource not found"
	countField          = "count"
)

type Error struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func (e *Error) Error() string {
	return e.Message
}

type route struct {
	role                          string
	pattern, operation            string
	pathFields, queryFields       []string
	success                       int
	locationField, locationPrefix string
	requiredBody                  []string
	emptyBody                     bool
}

var routes = []route{
	{
		pattern:   "GET /v1/me",
		operation: meOperation,
		role:      authenticatedRole,
	},
	{
		pattern:   "POST /v1/notifications",
		role:      authn.Ingest,
		operation: "/v1/notifications/send",
		success:   http.StatusNoContent,
		requiredBody: []string{
			"event_id",
			userIDField,
			orderIDField,
			"status",
			"sequence",
		},
	},
	{
		pattern:        "POST /v1/products",
		role:           authn.Manager,
		operation:      "/v1/product/create",
		success:        http.StatusCreated,
		locationField:  skuField,
		locationPrefix: "/v1/products/",
	},
	{
		pattern:     "GET /v1/products",
		role:        publicRole,
		operation:   "/v1/product/list",
		queryFields: []string{"after_sku", limitField},
	},
	{
		pattern:    "GET /v1/products/{sku}",
		role:       publicRole,
		operation:  "/v1/product/info",
		pathFields: []string{skuField},
	},
	{
		pattern:      "PUT /v1/products/{sku}",
		role:         authn.Manager,
		operation:    "/v1/product/update",
		pathFields:   []string{skuField},
		success:      http.StatusNoContent,
		requiredBody: []string{"name", "price", "active"},
	},
	{
		pattern:    "GET /v1/products/{sku}/stock",
		role:       publicRole,
		operation:  "/v1/stock/info",
		pathFields: []string{skuField},
	},
	{
		pattern:      "PUT /v1/products/{sku}/stock",
		role:         authn.Manager,
		operation:    "/v1/stock/set",
		pathFields:   []string{skuField},
		success:      http.StatusNoContent,
		requiredBody: []string{countField},
	},
	{
		pattern:   "POST /v1/stock-receipts",
		role:      authn.Manager,
		operation: "/v1/stock/receive",
		success:   http.StatusNoContent,
	},
	{
		pattern:    "GET /v1/users/{user_id}/cart",
		role:       authn.Customer,
		operation:  listCartOperation,
		pathFields: []string{userIDField},
	},
	{
		pattern:    "DELETE /v1/users/{user_id}/cart",
		role:       authn.Customer,
		operation:  "/v1/cart/clear",
		pathFields: []string{userIDField},
		success:    http.StatusNoContent,
	},
	{
		pattern:    "POST /v1/users/{user_id}/cart/items",
		role:       authn.Customer,
		operation:  "/v1/cart/item/add",
		pathFields: []string{userIDField},
		success:    http.StatusNoContent,
	},
	{
		pattern:      "PUT /v1/users/{user_id}/cart/items/{sku}",
		role:         authn.Customer,
		operation:    "/v1/cart/item/set",
		pathFields:   []string{userIDField, skuField},
		success:      http.StatusNoContent,
		requiredBody: []string{countField},
	},
	{
		pattern:    "DELETE /v1/users/{user_id}/cart/items/{sku}",
		role:       authn.Customer,
		operation:  "/v1/cart/item/delete",
		pathFields: []string{userIDField, skuField},
		success:    http.StatusNoContent,
	},
	{
		pattern:        "POST /v1/users/{user_id}/checkouts",
		role:           authn.Customer,
		operation:      "/v1/cart/checkout",
		pathFields:     []string{userIDField},
		success:        http.StatusCreated,
		locationField:  orderIDField,
		locationPrefix: ordersPrefix,
	},
	{
		pattern:        "POST /v1/orders",
		role:           authn.Customer,
		operation:      "/v1/order/create",
		success:        http.StatusCreated,
		locationField:  orderIDField,
		locationPrefix: ordersPrefix,
	},
	{
		pattern:     "GET /v1/orders",
		role:        authn.Customer,
		operation:   "/v1/order/list",
		queryFields: []string{userIDField, "after_order_id", limitField},
	},
	{
		pattern:    "GET /v1/orders/{order_id}",
		role:       authn.Customer,
		operation:  "/v1/order/info",
		pathFields: []string{orderIDField},
	},
	{
		pattern:    "POST /v1/orders/{order_id}/payments",
		role:       authn.Customer,
		operation:  "/v1/order/pay",
		pathFields: []string{orderIDField},
		success:    http.StatusNoContent,
		emptyBody:  true,
	},
	{
		pattern:    "POST /v1/orders/{order_id}/cancellations",
		role:       authn.Customer,
		operation:  "/v1/order/cancel",
		pathFields: []string{orderIDField},
		success:    http.StatusNoContent,
	},
	{
		pattern:      "PUT /v1/users/{user_id}/telegram",
		role:         authn.Customer,
		operation:    "/v1/notifications/telegram/bind",
		pathFields:   []string{userIDField},
		success:      http.StatusNoContent,
		requiredBody: []string{chatIDField},
	},
}

type authorizer func(http.ResponseWriter, *http.Request, string) (context.Context, error)

func routingHandler(backend Backend, guards ...authorizer) http.Handler {
	mux := http.NewServeMux()

	docs.Register(mux)
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	for _, spec := range routes {
		mux.HandleFunc(spec.pattern, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Cache-Control", "no-store")

			if len(guards) > 0 {
				ctx, err := guards[0](w, r, spec.operation)

				if err != nil {
					writeError(w, err)

					return
				}

				r = r.WithContext(ctx)
			}

			raw, err := requestDTO(w, r, spec)

			if err != nil {
				writeError(w, err)

				return
			}

			ctx, cancel := context.WithTimeout(r.Context(), backendTimeout)

			defer cancel()

			response, err := backend.Call(ctx, spec.operation, raw)

			if err != nil {
				writeError(w, err)

				return
			}

			if spec.locationField != "" {
				var resource map[string]json.RawMessage

				var id string

				if json.Unmarshal(response, &resource) != nil || json.Unmarshal(resource[spec.locationField], &id) != nil || id == "" {
					writeError(w, errors.New("missing created resource ID"))

					return
				}

				w.Header().Set("Location", spec.locationPrefix+url.PathEscape(id))
			}

			code := spec.success

			if code == 0 {
				code = http.StatusOK
			}

			if code == http.StatusNoContent {
				w.Header().Del("Content-Type")
				w.WriteHeader(code)

				return
			}

			if spec.operation == listCartOperation {
				w.Header().Set("Content-Type", "application/x-ndjson")
			}

			if len(response) == 0 {
				response = json.RawMessage(`{}`)
			}

			w.WriteHeader(code)
			_, _ = w.Write(response)
		})
	}

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if path.Clean(r.URL.EscapedPath()) != r.URL.EscapedPath() {
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Cache-Control", "no-store")
			writeError(
				w,
				&Error{
					Code:    NotFound,
					Message: missingResource,
				},
			)

			return
		}

		fallback, pattern := mux.Handler(r)

		if pattern != "" {
			mux.ServeHTTP(w, r)

			return
		}

		capture := &routingError{header: make(http.Header)}

		fallback.ServeHTTP(capture, r)
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")

		if allow := capture.header.Get("Allow"); allow != "" {
			w.Header().Set("Allow", allow)
		}

		code, message := NotFound, missingResource

		if capture.status == http.StatusMethodNotAllowed {
			code, message = Unimplemented, methodNotAllowed
		}

		w.WriteHeader(capture.status)
		_ = json.NewEncoder(w).Encode(&Error{
			Code:    code,
			Message: message,
		})
	})
}

type routingError struct {
	header http.Header
	status int
}

func (r *routingError) Header() http.Header {
	return r.header
}

func (r *routingError) WriteHeader(code int) {
	r.status = code
}

func (r *routingError) Write(data []byte) (int, error) {
	return len(data), nil
}

func requestDTO(w http.ResponseWriter, r *http.Request, spec route) (json.RawMessage, error) {
	invalid := func(message string) (json.RawMessage, error) {
		return nil, &Error{
			Code:    InvalidArgument,
			Message: message,
		}
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxRequestBytes))

	if err != nil {
		var tooLarge *http.MaxBytesError

		if errors.As(err, &tooLarge) {
			return nil, tooLarge
		}

		return invalid("invalid body (maximum 1 MiB)")
	}

	fields := map[string]json.RawMessage{}

	if len(strings.TrimSpace(string(body))) > 0 {
		if r.Method == http.MethodGet || r.Method == http.MethodHead || r.Method == http.MethodDelete {
			return invalid("this method does not accept a body")
		}

		if json.Unmarshal(body, &fields) != nil || fields == nil {
			return invalid("body must be a JSON object")
		}
	}

	if spec.emptyBody && len(fields) != 0 {
		return invalid("this operation only accepts an empty body")
	}

	for _, key := range spec.requiredBody {
		value, exists := fields[key]

		if !exists || string(value) == nullValue {
			return invalid("required body field: " + key)
		}
	}

	for _, key := range spec.pathFields {
		if _, exists := fields[key]; exists {
			return invalid("path identifiers must not be repeated in the body")
		}

		fields[key], _ = json.Marshal(r.PathValue(key))
	}

	query, err := url.ParseQuery(r.URL.RawQuery)

	if err != nil {
		return invalid("invalid query string")
	}

	for key, values := range query {
		allowed := false

		for _, candidate := range spec.queryFields {
			if key == candidate {
				allowed = true

				break
			}
		}

		if !allowed || len(values) != 1 {
			return invalid("unknown or repeated query parameter")
		}

		if key == limitField {
			limit, err := strconv.ParseUint(values[0], 10, 32)

			if err != nil {
				return invalid("limit must be an unsigned integer")
			}

			fields[key], _ = json.Marshal(limit)
		} else {
			fields[key], _ = json.Marshal(values[0])
		}
	}

	return json.Marshal(fields)
}

func writeError(w http.ResponseWriter, err error) {
	var tooLarge *http.MaxBytesError

	if errors.As(err, &tooLarge) {
		w.WriteHeader(http.StatusRequestEntityTooLarge)
		_ = json.NewEncoder(w).Encode(&Error{
			Code:    ResourceExhausted,
			Message: "request body too large",
		})

		return
	}

	public := &Error{
		Code:    Internal,
		Message: "internal error",
	}

	if exposed, ok := errors.AsType[*Error](err); ok {
		public = exposed
	}

	if errors.Is(err, context.DeadlineExceeded) {
		public = &Error{
			Code:    4,
			Message: "deadline exceeded",
		}
	}

	if errors.Is(err, context.Canceled) {
		public = &Error{
			Code:    1,
			Message: "request canceled",
		}
	}

	status := map[int]int{
		1:  clientClosedRequest,
		3:  http.StatusBadRequest,
		4:  http.StatusGatewayTimeout,
		5:  http.StatusNotFound,
		6:  http.StatusConflict,
		7:  http.StatusForbidden,
		8:  http.StatusTooManyRequests,
		9:  http.StatusConflict,
		10: http.StatusConflict,
		11: http.StatusBadRequest,
		12: http.StatusNotImplemented,
		13: http.StatusInternalServerError,
		14: http.StatusServiceUnavailable,
		15: http.StatusInternalServerError,
		16: http.StatusUnauthorized,
	}[public.Code]

	if status == 0 {
		status = http.StatusInternalServerError
	}

	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(public)
}
