package converter

import (
	"errors"

	"github.com/igoroutine-courses/microservices.ecommerce.loms/internal/entity"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

const defaultPageSize = 50

func Error(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, entity.ErrInvalid):
		return status.Error(codes.InvalidArgument, err.Error())
	case errors.Is(err, entity.ErrMissing):
		return status.Error(codes.NotFound, err.Error())
	case errors.Is(err, entity.ErrConflict), errors.Is(err, entity.ErrDuplicateSKU):
		return status.Error(codes.AlreadyExists, err.Error())
	case errors.Is(err, entity.ErrStock), errors.Is(err, entity.ErrState), errors.Is(err, entity.ErrDeclined):
		return status.Error(codes.FailedPrecondition, err.Error())
	case status.Code(err) != codes.Unknown:
		return err
	default:
		return status.Error(codes.Internal, "internal error")
	}
}

func PageSize(value uint32) uint32 {
	if value == 0 {
		return defaultPageSize
	}
	return value
}
