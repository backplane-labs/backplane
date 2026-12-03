// Package wsproto serves services over ws-proto (protobuf RPC over
// WebSocket) as a managed public api: gRPC services, with the same register
// function as Service.GRPC so one implementation serves both, or handlers
// generated for ws-proto itself. wsrpc owns call tracing; a panicking call
// ends with codes.Internal, like on the gRPC server.
package wsproto

import (
	"google.golang.org/grpc"

	"github.com/gopherex/ws-proto/wsrpc"

	"github.com/backplane-labs/backplane/pkg/backplane"
	"github.com/backplane-labs/backplane/pkg/backplane/api"
	"github.com/backplane-labs/backplane/pkg/backplane/internal/link"
	"github.com/backplane-labs/backplane/pkg/backplane/internal/recovery"
	"github.com/backplane-labs/backplane/pkg/backplane/internal/routes"
)

// Register is what Serve registers the endpoint's services with: the
// register function of Service.GRPC, or one that registers ws-proto
// generated handlers (Register<Service>Handler) on the endpoint's server.
type Register interface {
	func(grpc.ServiceRegistrar) | func(*wsrpc.Server)
}

// Serve mounts a ws-proto endpoint at prefix on a public port of svc and
// applies the service's configured listeners and middleware. origins is the
// browser origin policy: the zero value admits same-origin browsers and
// non-browser clients only.
//
// api.Middleware wraps the endpoint once per connection: the connection's
// context is the one it passes on (see api.Middleware). api.CallMiddleware
// wraps registered handlers and the optional api.UnknownHandler;
// api.Interceptors and api.StreamInterceptors wrap gRPC-registered handlers
// only. api.Keepalive tunes pings.
func Serve[St any, R Register](
	svc *backplane.Service[St], prefix string, origins api.Origins, register R, opts ...api.WSProtoOption,
) {
	spec := link.APIs.WS(opts)
	srv := wsrpc.NewServer(append([]wsrpc.ServerOption{
		originOption(origins),
		wsrpc.WithMiddleware(recovery.Calls(svc.Log(), recovery.WSProto)),
	}, spec.WS...)...)

	switch register := any(register).(type) {
	case func(grpc.ServiceRegistrar):
		register(wsrpc.GRPCRegistrar(srv,
			wsrpc.WithUnaryInterceptor(routes.ChainUnary(spec.Unary)),
			wsrpc.WithStreamInterceptor(routes.ChainStream(spec.Stream))))
	case func(*wsrpc.Server):
		register(srv)
	}

	link.MountWS(svc, prefix, srv, spec)
}

// originOption maps the policy onto wsrpc.
func originOption(o api.Origins) wsrpc.ServerOption {
	switch {
	case o.IsAny():
		return wsrpc.WithInsecureSkipOriginCheck()
	case len(o.Patterns()) == 0:
		return wsrpc.WithSameOriginOnly()
	default:
		return wsrpc.WithOriginPatterns(o.Patterns()...)
	}
}
