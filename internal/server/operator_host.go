package server

import (
	"net"
	"net/http"
	"net/url"
	"strings"
)

func withOperatorHost(listenAddr, operatorToken string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if wildcardBind(listenAddr) && operatorToken != "" {
			next.ServeHTTP(w, r)
			return
		}
		if !sameListenHost(r.Host, listenAddr) {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		if stateChanging(r.Method) && !operatorOriginOK(r, listenAddr) {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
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
	if gerr != nil || lerr != nil || gp != lp {
		return false
	}
	if wildcardBind(listen) {
		return loopbackHost(gh)
	}
	if loopbackHost(lh) {
		return loopbackHost(gh)
	}
	return strings.EqualFold(gh, lh)
}

func wildcardBind(listen string) bool {
	host, _, err := net.SplitHostPort(listen)
	if err != nil {
		host = listen
	}
	host = strings.Trim(host, "[]")
	return host == "" || host == "0.0.0.0" || host == "::" || host == "::0"
}

func loopbackHost(host string) bool {
	host = strings.Trim(host, "[]")
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func operatorOriginOK(r *http.Request, listen string) bool {
	origin := r.Header.Get("Origin")
	if origin == "" {
		return true
	}
	// Browsers set this and do not let a page spoof it. A same-origin form
	// post from the dashboard is the operator clicking Add or Remove.
	switch r.Header.Get("Sec-Fetch-Site") {
	case "same-origin", "none":
		return true
	}
	return sameLoopbackOrigin(origin, listen)
}

func sameLoopbackOrigin(origin, listen string) bool {
	parsed, err := url.Parse(origin)
	if err != nil || parsed.Host == "" {
		return false
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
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
