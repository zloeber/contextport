package server

import "strings"

func redactPath(path string) string {
	rest, ok := strings.CutPrefix(path, "/s/")
	if !ok || rest == "" {
		return path
	}
	if _, after, found := strings.Cut(rest, "/"); found {
		return "/s/:token/" + after
	}
	return "/s/:token"
}
