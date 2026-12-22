package authn

import (
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

func TestRPCPolicyRequiresExplicitAccess(t *testing.T) {
	t.Parallel()

	service := grpc.ServiceDesc{ServiceName: "shop"}
	policy := Policy{}
	policy.AllowPublic(service, "Catalog")
	policy.Allow(service, Customer, "Cart")

	var verifier Verifier
	for _, test := range []struct {
		method string
		want   codes.Code
	}{
		{"/shop/Catalog", codes.OK},
		{"/shop/Cart", codes.Unauthenticated},
		{"/shop/Unlisted", codes.PermissionDenied},
	} {
		t.Run(test.method, func(t *testing.T) {
			t.Parallel()

			_, err := verifier.authorizeRPC(t.Context(), policy[test.method].role)
			require.Equal(t, test.want, status.Code(err))
		})
	}
}

func TestWithBearerPreservesOtherMetadata(t *testing.T) {
	t.Parallel()

	ctx := metadata.AppendToOutgoingContext(t.Context(), authorizationHeader, "Bearer old", "request-id", "123")
	values, ok := metadata.FromOutgoingContext(WithBearer(ctx, "original-token"))
	require.True(t, ok)
	require.Equal(t, []string{"Bearer original-token"}, values.Get(authorizationHeader))
	require.Equal(t, []string{"123"}, values.Get("request-id"))
	cleared, ok := metadata.FromOutgoingContext(WithBearer(ctx, ""))
	require.True(t, ok)
	require.Empty(t, cleared.Get(authorizationHeader))
	require.Equal(t, []string{"123"}, cleared.Get("request-id"))

	previous, _ := metadata.FromOutgoingContext(ctx)
	require.Equal(t, []string{"Bearer old"}, previous.Get(authorizationHeader))
}
