package templates

import (
	"context"
	"strings"
)

// Site holds instance-level branding shown in page titles, link previews and
// the top bar, so a self-hosted instance doesn't present itself as yaps.sh.
type Site struct {
	Name string
}

const defaultSiteName = "yaps.sh"

type siteKey struct{}

// WithSite attaches the instance's branding to a request context.
func WithSite(ctx context.Context, s Site) context.Context {
	return context.WithValue(ctx, siteKey{}, s)
}

func siteFrom(ctx context.Context) Site {
	if s, ok := ctx.Value(siteKey{}).(Site); ok && s.Name != "" {
		return s
	}
	return Site{Name: defaultSiteName}
}

func siteName(ctx context.Context) string {
	return siteFrom(ctx).Name
}

// brandParts splits the name for the two-tone logo: "yaps.sh" becomes
// "yaps" and ".sh", "paste.example.com" becomes "paste" and ".example.com".
func brandParts(ctx context.Context) (string, string) {
	name := siteName(ctx)
	if i := strings.Index(name, "."); i > 0 {
		return name[:i], name[i:]
	}
	return name, ""
}

func brandHead(ctx context.Context) string {
	head, _ := brandParts(ctx)
	return head
}

func brandTail(ctx context.Context) string {
	_, tail := brandParts(ctx)
	return tail
}
