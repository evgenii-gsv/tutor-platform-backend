package auth

import "net/http"

func (p *Provider) ProtectRoute(pattern string, handler http.Handler) http.Handler {
	return p.Protect(pattern, handler)
}
