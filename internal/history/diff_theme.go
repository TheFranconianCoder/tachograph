package history

import (
	"context"

	"github.com/TheFranconianCoder/tachograph/internal/diffview"
)

// WithDiffTheme marks a request's ANSI diff theme. It delegates to diffview so
// the timeline, the change list and the project graph share one renderer.
func WithDiffTheme(ctx context.Context, theme string) context.Context {
	return diffview.WithTheme(ctx, theme)
}
