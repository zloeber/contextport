package server

import (
	"net"
	"net/http"
	"net/url"
	"strings"
)

func withOperatorHost(listenAddr string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !sameListenHost(r.Host, listenAddr) {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		if stateChanging(r.Method) {
			origin := r.Header.Get("Origin")
			if origin != "" && !sameLoopbackOrigin(origin, listenAddr) {
				http.Error(w, "forbidden", http.StatusForbidden)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func stateChanging(method string) bool {
	switch method {
	case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
		return true
	default:
		return false
	}
}

func sameListenHost(got, listen string) bool {
	gh, gp, gerr := net.SplitHostPort(got)
	lh, lp, lerr := net.SplitHostPort(listen)
	if gerr != nil || lerr != nil {
		return false
	}
	return strings.EqualFold(gh, lh) && gp == lp
}

func sameLoopbackOrigin(origin, listen string) bool {
	parsed, err := url.Parse(origin)
	if err != nil || parsed.Scheme != "http" || parsed.Host == "" {
		return false
	}
	if parsed.Path != "" && parsed.Path != "/" {
		return false
	}
	if parsed.RawQuery != "" || parsed.User != nil {
		return false
	}
	return sameListenHost(parsed.Host, listen)
}
