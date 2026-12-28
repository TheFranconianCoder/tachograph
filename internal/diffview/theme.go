package diffview

import (
	"context"
	"strings"
)

type themeKey struct{}

// WithTheme marks a request's ANSI diff theme. The server renders the diff
// before the browser paints it, so the UI has to pass its effective theme.
func WithTheme(ctx context.Context, theme string) context.Context {
	return context.WithValue(ctx, themeKey{}, normalizeTheme(theme))
}

// Theme returns the request's diff theme, dark by default.
func Theme(ctx context.Context) string {
	if value, ok := ctx.Value(themeKey{}).(string); ok && value != "" {
		return value
	}

	return "dark"
}

func normalizeTheme(theme string) string {
	if strings.EqualFold(strings.TrimSpace(theme), "light") {
		return "light"
	}

	return "dark"
}
