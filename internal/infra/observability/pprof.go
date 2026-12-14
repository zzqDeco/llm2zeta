package observability

import (
	"context"
	"net"
	"net/http"
	"net/http/pprof"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"go.uber.org/zap"
)

// StartLoopbackPprof starts an isolated net/http/pprof server ONLY when addr
// resolves to a loopback IP (e.g. 127.0.0.1:6060). Non-loopback bind addresses
// are safely rejected without terminating the service (aligned with teamie).
// Enforces debug<2 protection and single-flight capture serialization.
func StartLoopbackPprof(ctx context.Context, addr string, rt *Runtime) (func(context.Context) error, bool) {
	trimmed := strings.TrimSpace(addr)
	if trimmed == "" || strings.EqualFold(trimmed, "off") || strings.EqualFold(trimmed, "false") {
		return nil, false
	}

	host, _, err := net.SplitHostPort(trimmed)
	if err != nil {
		if rt != nil {
			rt.Logger().Warn("pprof-rejected", zap.String("event.action", "pprof-rejected"), zap.String("custom.reason", "invalid_address"))
		}
		return nil, false
	}
	ip := net.ParseIP(host)
	if ip == nil && strings.EqualFold(host, "localhost") {
		ip = net.ParseIP("127.0.0.1")
	}
	if ip == nil || !ip.IsLoopback() {
		if rt != nil {
			rt.Logger().Warn("pprof-rejected", zap.String("event.action", "pprof-rejected"), zap.String("custom.reason", "non_loopback_address"))
		}
		return nil, false
	}

	ln, err := net.Listen("tcp", trimmed)
	if err != nil {
		if rt != nil {
			rt.Logger().Warn("pprof-rejected", zap.String("event.action", "pprof-rejected"), zap.String("custom.reason", "listen_failed"))
		}
		return nil, false
	}

	srv := &http.Server{
		Handler:           newPprofHandler(),
		ReadHeaderTimeout: 5 * time.Second,
	}

	if rt != nil {
		rt.LogLifecycle("pprof-listening", zap.String("custom.pprof.addr", ln.Addr().String()))
	}

	go func() {
		_ = srv.Serve(ln)
	}()

	go func() {
		<-ctx.Done()
		shutCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutCtx)
	}()

	return func(shutCtx context.Context) error {
		err := srv.Shutdown(shutCtx)
		if rt != nil {
			rt.LogLifecycle("pprof-stopped")
		}
		return err
	}, true
}

func newPprofHandler() http.Handler {
	var busy atomic.Bool
	guardDebug := func(next http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if raw := strings.TrimSpace(r.URL.Query().Get("debug")); raw != "" {
				if n, err := strconv.Atoi(raw); err == nil && n >= 2 {
					http.Error(w, "debug>=2 is disabled", http.StatusBadRequest)
					return
				}
			}
			next(w, r)
		}
	}
	singleFlight := func(maxSec int, next http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if raw := strings.TrimSpace(r.URL.Query().Get("seconds")); raw != "" {
				if n, err := strconv.Atoi(raw); err != nil || n <= 0 || n > maxSec {
					http.Error(w, "seconds out of allowed range", http.StatusBadRequest)
					return
				}
			}
			if !busy.CompareAndSwap(false, true) {
				http.Error(w, "another profile capture is already in progress", http.StatusConflict)
				return
			}
			defer busy.Store(false)
			next(w, r)
		}
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/debug/pprof/", guardDebug(pprof.Index))
	mux.HandleFunc("/debug/pprof/cmdline", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = w.Write([]byte("llm2zeta"))
	})
	mux.HandleFunc("/debug/pprof/profile", singleFlight(60, pprof.Profile))
	mux.HandleFunc("/debug/pprof/symbol", pprof.Symbol)
	mux.HandleFunc("/debug/pprof/trace", singleFlight(10, pprof.Trace))
	return mux
}
