package authn

import (
	"context"
	"errors"

	"github.com/igoroutine-courses/microservices.ecommerce.pkg/identity"
	"github.com/igoroutine-courses/microservices.ecommerce.pkg/validation"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

const (
	public                 = "public"
	authorizationHeader    = "authorization"
	internalError          = "internal error"
	authenticationRequired = "authentication required"
	operationForbidden     = "operation forbidden"
)

type accessRule struct {
	role  string
	check func(context.Context, Principal, any) error
}

type Policy map[string]accessRule

func (p Policy) Allow(service grpc.ServiceDesc, role string, methods ...string) {
	for _, method := range methods {
		p["/"+service.ServiceName+"/"+method] = accessRule{role: role}
	}
}

func (p Policy) AllowPublic(service grpc.ServiceDesc, methods ...string) {
	p.Allow(service, public, methods...)
}

func (p Policy) AllowOwnOrder(service grpc.ServiceDesc, owns func(context.Context, string, string) (bool, error), methods ...string) {
	p.allowOwn(service, func(ctx context.Context, principal Principal, request any) error {
		order, ok := request.(interface{ GetOrderId() string })
		if !ok {
			return status.Error(codes.Internal, internalError)
		}
		id := order.GetOrderId()
		if !validation.UUID(id) {
			return status.Error(codes.InvalidArgument, "invalid order ID")
		}
		found, err := owns(ctx, principal.UserID, identity.Normalize(id))
		if err != nil {
			return status.Error(codes.Internal, internalError)
		}
		if !found {
			return status.Error(codes.NotFound, "order not found")
		}
		return nil
	}, methods...)
}

func (p Policy) allowOwn(service grpc.ServiceDesc, check func(context.Context, Principal, any) error, methods ...string) {
	for _, method := range methods {
		p["/"+service.ServiceName+"/"+method] = accessRule{role: Customer, check: check}
	}
}

func OwnUser(ctx context.Context, requestedID string) (string, error) {
	principal, ok := Current(ctx)
	if !ok {
		return "", status.Error(codes.Unauthenticated, authenticationRequired)
	}
	if !principal.Has(Customer) {
		return "", status.Error(codes.PermissionDenied, operationForbidden)
	}
	if identity.Normalize(requestedID) != principal.UserID {
		return "", status.Error(codes.NotFound, "resource not found")
	}
	return principal.UserID, nil
}

func (p Policy) ServerOptions(v *Verifier) []grpc.ServerOption {
	return []grpc.ServerOption{
		grpc.UnaryInterceptor(func(ctx context.Context, request any, info *grpc.UnaryServerInfo, next grpc.UnaryHandler) (any, error) {
			rule := p[info.FullMethod]
			verified, err := v.authorizeRPC(ctx, rule.role)
			if err != nil {
				return nil, err
			}
			ctx = verified.attach(ctx)
			if rule.check != nil {
				if err = rule.check(ctx, verified.Principal, request); err != nil {
					return nil, err
				}
			}
			return next(ctx, request)
		}),
		grpc.StreamInterceptor(func(service any, stream grpc.ServerStream, info *grpc.StreamServerInfo, next grpc.StreamHandler) error {
			rule := p[info.FullMethod]
			verified, err := v.authorizeRPC(stream.Context(), rule.role)
			if err != nil {
				return err
			}
			protected := authorizedStream{ServerStream: stream, verified: verified, check: rule.check}
			return next(service, &protected)
		}),
	}
}

type authorizedStream struct {
	grpc.ServerStream
	verified credentials
	check    func(context.Context, Principal, any) error
}

func (s *authorizedStream) Context() context.Context {
	return s.verified.attach(s.ServerStream.Context())
}

func (s *authorizedStream) RecvMsg(request any) error {
	if err := s.ServerStream.RecvMsg(request); err != nil {
		return err
	}
	if s.check != nil {
		return s.check(s.Context(), s.verified.Principal, request)
	}
	return nil
}

func (c credentials) attach(ctx context.Context) context.Context {
	if c.Token == "" {
		return ctx
	}
	return WithPrincipal(ctx, c.Principal, c.Token)
}

func (v *Verifier) authorizeRPC(ctx context.Context, role string) (credentials, error) {
	if role == "" {
		return credentials{}, status.Error(codes.PermissionDenied, operationForbidden)
	}
	values := metadata.ValueFromIncomingContext(ctx, authorizationHeader)
	if role == public && len(values) == 0 {
		return credentials{}, nil
	}
	token, err := ParseBearer(values)
	if err != nil {
		return credentials{}, status.Error(codes.Unauthenticated, authenticationRequired)
	}
	principal, err := v.Verify(ctx, token)
	if errors.Is(err, ErrUnavailable) {
		return credentials{}, status.Error(codes.Unavailable, "identity provider unavailable")
	}
	if err != nil {
		return credentials{}, status.Error(codes.Unauthenticated, authenticationRequired)
	}
	if role != public && !principal.Has(role) {
		return credentials{}, status.Error(codes.PermissionDenied, operationForbidden)
	}
	return credentials{Principal: principal, Token: token}, nil
}

func WithBearer(ctx context.Context, token string) context.Context {
	outgoing, _ := metadata.FromOutgoingContext(ctx)
	if token == "" {
		if len(outgoing.Get(authorizationHeader)) == 0 {
			return ctx
		}
		outgoing.Delete(authorizationHeader)
		return metadata.NewOutgoingContext(ctx, outgoing)
	}
	if outgoing == nil {
		outgoing = metadata.MD{}
	}
	outgoing.Set(authorizationHeader, "Bearer "+token)
	return metadata.NewOutgoingContext(ctx, outgoing)
}
