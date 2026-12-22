package adapter

import (
	"testing"

	lomspb "github.com/igoroutine-courses/microservices.ecommerce.pkg/generated/loms/api/loms/v1"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/encoding/protojson"
)

func TestCreateOrderOnlyAcceptsPurchaseInputs(t *testing.T) {
	t.Parallel()

	var request lomspb.CreateOrderRequest
	require.NoError(t, protojson.Unmarshal([]byte(`{"items":[{"sku":"SHIRT","count":1}]}`), &request))
	require.Equal(t, "SHIRT", request.GetItems()[0].GetSku())

	for _, payload := range []string{
		`{"items":[{"sku":"SHIRT","count":1,"price":5}]}`,
		`{"status":"ORDER_STATUS_PAID"}`,
		`{"total_amount_minor":"100"}`,
	} {
		require.Error(t, protojson.Unmarshal([]byte(payload), &request))
	}
}
