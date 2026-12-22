package web

import "net/http"

// SecurityHeaders sets the headers every response should have. Handlers can
// override them, as burn-after-read pages do with a stricter Referrer-Policy.
func SecurityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			h := w.Header()
			h.Set("X-Content-Type-Options", "nosniff")
			// A paste's URL is all it takes to read it, so don't tell other sites.
			h.Set("Referrer-Policy", "same-origin")
			// No other site may frame YAPS. X-Frame-Options is for old browsers.
			h.Set("Content-Security-Policy", "frame-ancestors 'none'; base-uri 'none'; object-src 'none'")
			h.Set("X-Frame-Options", "DENY")
			next.ServeHTTP(w, r)
		},
	)
}
