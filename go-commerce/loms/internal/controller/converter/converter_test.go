package converter

import (
	"errors"
	"testing"

	"github.com/igoroutine-courses/microservices.ecommerce.loms/internal/entity"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func TestError(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want codes.Code
	}{
		{"nil", nil, codes.OK},
		{"invalid", entity.ErrInvalid, codes.InvalidArgument},
		{"missing", entity.ErrMissing, codes.NotFound},
		{"conflict", entity.ErrConflict, codes.AlreadyExists},
		{"duplicate", entity.ErrDuplicateSKU, codes.AlreadyExists},
		{"stock", entity.ErrStock, codes.FailedPrecondition},
		{"state", entity.ErrState, codes.FailedPrecondition},
		{"declined", entity.ErrDeclined, codes.FailedPrecondition},
		{"passthrough-status", status.Error(codes.Unavailable, "down"), codes.Unavailable},
		{"unknown", errors.New("boom"), codes.Internal},
		{"dependency", entity.ErrDependency, codes.Internal},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := Error(tc.err)
			if tc.want == codes.OK {
				require.NoError(t, got)
				return
			}
			require.Equal(t, tc.want, status.Code(got))
		})
	}
}

func TestPageSize(t *testing.T) {
	require.Equal(t, uint32(defaultPageSize), PageSize(0))
	require.Equal(t, uint32(25), PageSize(25))
	require.Equal(t, uint32(100), PageSize(100))
}
