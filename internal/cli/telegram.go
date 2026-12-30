package cli

import "context"

type telegramGrantKey struct{}
type telegramGrant struct {
	project      uint
	slug, update string
	check        func(context.Context) bool
}

// WithTelegramGrant marks a single authenticated Telegram request. The CLI
// cannot request this environment variable through model-supplied arguments.
func WithTelegramGrant(ctx context.Context, project uint, slug, update string) context.Context {
	return context.WithValue(ctx, telegramGrantKey{}, telegramGrant{project: project, slug: slug, update: update})
}

// WithTelegramGrantCheck restricts an existing grant at execution time.
func WithTelegramGrantCheck(ctx context.Context, check func(context.Context) bool) context.Context {
	g, ok := ctx.Value(telegramGrantKey{}).(telegramGrant)
	if !ok {
		return ctx
	}
	g.check = check
	return context.WithValue(ctx, telegramGrantKey{}, g)
}

// TelegramUpdate returns the scoped update ID only for an active grant.
func TelegramUpdate(ctx context.Context, project uint, slug string) string {
	g, ok := ctx.Value(telegramGrantKey{}).(telegramGrant)
	if !ok || g.project != project || g.slug != slug || (g.check != nil && !g.check(ctx)) {
		return ""
	}
	return g.update
}
