package templates

import (
	"context"
	"strings"
)

// Site holds instance-level branding shown in page titles, link previews and
// the top bar, so a self-hosted instance doesn't present itself as yaps.sh.
type Site struct {
	Name       string
	ContactURL string
	Accounts   bool
	Signups    bool
	// Invites is set when sign-ups need an invite.
	Invites  bool
	Policies bool
	Reports  bool
}

type Page struct {
	Path     string
	Username string
	Admin    bool
	// ReadOnly is set until the person accepts the terms in force.
	ReadOnly bool
}

type pageKey struct{}

func WithPage(ctx context.Context, p Page) context.Context {
	return context.WithValue(ctx, pageKey{}, p)
}

func pageFrom(ctx context.Context) Page {
	p, _ := ctx.Value(pageKey{}).(Page)
	return p
}

func Username(ctx context.Context) string {
	return pageFrom(ctx).Username
}

func Admin(ctx context.Context) bool {
	return pageFrom(ctx).Admin
}

func ReadOnly(ctx context.Context) bool {
	return pageFrom(ctx).ReadOnly
}

func isCurrent(ctx context.Context, path string) bool {
	p := pageFrom(ctx).Path
	return p == path || strings.HasPrefix(p, path+"/")
}

const defaultSiteName = "yaps.sh"

type siteKey struct{}

// WithSite attaches the instance's branding to a request context.
func WithSite(ctx context.Context, s Site) context.Context {
	return context.WithValue(ctx, siteKey{}, s)
}

func siteFrom(ctx context.Context) Site {
	s, _ := ctx.Value(siteKey{}).(Site)
	if s.Name == "" {
		s.Name = defaultSiteName
	}
	return s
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
