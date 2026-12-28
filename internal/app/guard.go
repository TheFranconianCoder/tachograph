package app

import (
	"net"
	"net/http"
	"net/url"
	"strings"
)

// guardRequests hardens the loopback API without changing the handler contract:
// a browser may only talk to the app's own origin, and every JSON body must
// announce itself as JSON. The CLI sends no Origin header and keeps working.
func guardRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !loopbackHost(r.Host) {
			writeError(w, http.StatusForbidden, "invalid Host header")

			return
		}
		if mutatingMethod(r.Method) {
			if origin := strings.TrimSpace(r.Header.Get("Origin")); origin != "" && !sameOrigin(origin, r) {
				writeError(w, http.StatusForbidden, "cross-origin requests are not allowed")

				return
			}
			if r.ContentLength != 0 && !jsonContentType(r.Header.Get("Content-Type")) {
				writeError(w, http.StatusUnsupportedMediaType, "Content-Type must be application/json")

				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func mutatingMethod(method string) bool {
	switch method {
	case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
		return true
	default:
		return false
	}
}

func loopbackHost(host string) bool {
	host = strings.TrimSpace(host)
	if host == "" {
		return false
	}
	hostname := host
	if parsed, _, err := net.SplitHostPort(host); err == nil {
		hostname = parsed
	}
	hostname = strings.Trim(hostname, "[]")
	if ip := net.ParseIP(hostname); ip != nil {
		return ip.IsLoopback()
	}

	return strings.EqualFold(hostname, "localhost")
}

// sameOrigin compares the Origin header with the request host. The service is
// plain HTTP on loopback, so an HTTPS origin is a different origin even when
// the host and port match.
func sameOrigin(origin string, r *http.Request) bool {
	parsed, err := url.Parse(origin)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return false
	}
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}

	return strings.EqualFold(parsed.Scheme, scheme) && strings.EqualFold(parsed.Host, r.Host)
}

func jsonContentType(value string) bool {
	mediaType := strings.TrimSpace(strings.SplitN(value, ";", 2)[0])

	return strings.EqualFold(mediaType, "application/json")
}
