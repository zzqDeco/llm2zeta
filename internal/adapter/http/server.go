package httpadapter

import (
	"context"
	"errors"
	"net"
	"net/http"
	"time"
)

const DefaultWriteTimeout = 60 * time.Second

// Server wraps net/http.Server with readiness drain and graceful shutdown.
type Server struct {
	httpServer *http.Server
	handler    *Handler
	drainGrace time.Duration
}

// NewServer creates a hardened net/http.Server wrapping handler.
// writeTimeout is clamped to at least DefaultWriteTimeout so long upstream
// timeouts are never prematurely cut off by the HTTP server.
func NewServer(addr string, handler *Handler, drainGrace, writeTimeout time.Duration) *Server {
	if writeTimeout < DefaultWriteTimeout {
		writeTimeout = DefaultWriteTimeout
	}
	return &Server{
		httpServer: &http.Server{
			Addr:              addr,
			Handler:           handler,
			ReadHeaderTimeout: 5 * time.Second,
			ReadTimeout:       30 * time.Second,
			WriteTimeout:      writeTimeout,
			IdleTimeout:       120 * time.Second,
			MaxHeaderBytes:    32 * 1024,
		},
		handler:    handler,
		drainGrace: drainGrace,
	}
}

// WriteTimeout returns the effective HTTP server write timeout.
func (s *Server) WriteTimeout() time.Duration {
	return s.httpServer.WriteTimeout
}

// Serve accepts incoming connections on ln until ctx is canceled, then flips
// /readyz to 503, waits DrainGrace, and gracefully shuts down active requests.
func (s *Server) Serve(ctx context.Context, ln net.Listener) error {
	errCh := make(chan error, 1)
	go func() {
		err := s.httpServer.Serve(ln)
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
			return
		}
		errCh <- nil
	}()

	select {
	case err := <-errCh:
		return err
	case <-ctx.Done():
		s.handler.SetDraining(true)
		if s.drainGrace > 0 {
			timer := time.NewTimer(s.drainGrace)
			select {
			case <-timer.C:
			case err := <-errCh:
				timer.Stop()
				return err
			}
		}
		shutCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = s.httpServer.Shutdown(shutCtx)
		return <-errCh
	}
}

// ListenAndServe binds s.httpServer.Addr and serves until ctx is canceled.
func (s *Server) ListenAndServe(ctx context.Context) error {
	ln, err := net.Listen("tcp", s.httpServer.Addr)
	if err != nil {
		return err
	}
	return s.Serve(ctx, ln)
}
