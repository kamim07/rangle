package main

import (
	"log/slog"
	"net/http"
	"strings"

	"github.com/Hosi121/rangle/internal/generation"
	"github.com/Hosi121/rangle/internal/serverlimit"
	"github.com/Hosi121/rangle/internal/takes"
)

func limitAPIRequests(next http.Handler, logger *slog.Logger) http.Handler {
	limited := serverlimit.New(next, logger)
	// Up to four phones per recording ask for the time every second, and all
	// send their tracks at the same moment. With places of their own they cannot
	// use up those of the feed, the sign-in or the person in charge.
	phones := serverlimit.New(next, logger)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if takes.IsCapture(r.URL.Path) {
			phones.ServeHTTP(w, r)
			return
		}
		if strings.HasPrefix(r.URL.Path, "/api/") || r.URL.Path == generation.SyncPath {
			limited.ServeHTTP(w, r)
			return
		}
		// Health, UI, manifests, and immutable media keep their existing route,
		// range, conditional-request, and cache behavior outside the API gate.
		next.ServeHTTP(w, r)
	})
}
