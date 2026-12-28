package app

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestGuardRejectsForeignHostAndOrigin(t *testing.T) {
	next := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	handler := guardRequests(next)

	cases := []struct {
		name   string
		method string
		host   string
		origin string
		body   string
		want   int
	}{
		{
			name:   "foreign host",
			method: http.MethodGet,
			host:   "attacker.example:9211",
			want:   http.StatusForbidden,
		},
		{
			name:   "loopback read",
			method: http.MethodGet,
			host:   "127.0.0.1:9211",
			want:   http.StatusNoContent,
		},
		{
			name:   "localhost read",
			method: http.MethodGet,
			host:   "localhost:9211",
			want:   http.StatusNoContent,
		},
		{
			name:   "foreign origin",
			method: http.MethodPost,
			host:   "127.0.0.1:9211",
			origin: "https://attacker.example",
			body:   `{}`,
			want:   http.StatusForbidden,
		},
		{
			name:   "same origin",
			method: http.MethodPost,
			host:   "127.0.0.1:9211",
			origin: "http://127.0.0.1:9211",
			body:   `{}`,
			want:   http.StatusNoContent,
		},
		{
			name:   "cli without origin",
			method: http.MethodPost,
			host:   "127.0.0.1:9211",
			body:   `{}`,
			want:   http.StatusNoContent,
		},
		{
			name:   "missing json content type",
			method: http.MethodPost,
			host:   "127.0.0.1:9211",
			body:   `{}`,
			want:   http.StatusUnsupportedMediaType,
		},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			request := httptest.NewRequestWithContext(t.Context(), test.method, "/api/v1/git/fetch", strings.NewReader(test.body))
			request.Host = test.host
			if test.body != "" {
				request.Header.Set("Content-Type", "application/json")
			}
			if test.name == "missing json content type" {
				request.Header.Del("Content-Type")
			}
			if test.origin != "" {
				request.Header.Set("Origin", test.origin)
			}
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, request)
			if response.Code != test.want {
				t.Errorf("status = %d, want %d (%s)", response.Code, test.want, response.Body.String())
			}
		})
	}
}

func TestGuardAllowsEmptyBodyPostWithoutContentType(t *testing.T) {
	next := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	handler := guardRequests(next)

	request := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/v1/scan", nil)
	request.Host = "127.0.0.1:9211"
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusNoContent {
		t.Errorf("status = %d, want %d", response.Code, http.StatusNoContent)
	}
}
