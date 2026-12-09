package desktop

import "context"

type proxyTargetContextKey struct{}

// WithProxyTarget attaches a resolved viewer target to a request context.
func WithProxyTarget(ctx context.Context, target ProxyTarget) context.Context {
	return context.WithValue(ctx, proxyTargetContextKey{}, target)
}

// ProxyTargetFromContext returns the resolved viewer target.
func ProxyTargetFromContext(ctx context.Context) (ProxyTarget, bool) {
	t, ok := ctx.Value(proxyTargetContextKey{}).(ProxyTarget)
	return t, ok
}
