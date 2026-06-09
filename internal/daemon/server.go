package daemon

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"

	"github.com/blingmoon/agentflow/internal/api"
	"github.com/blingmoon/agentflow/internal/store"
)

type Config struct {
	DBPath     string
	Addr       string
	UnixSocket string
}

type Server struct {
	store     *store.Store
	scheduler *Scheduler
	http      *http.Server
	listener  net.Listener
	socket    net.Listener
	socketSrv *http.Server
	shutdown  chan struct{}
	cancel    context.CancelFunc
}

func New(ctx context.Context, cfg Config) (*Server, error) {
	if cfg.Addr == "" {
		cfg.Addr = "127.0.0.1:8947"
	}
	st, err := store.Open(ctx, cfg.DBPath)
	if err != nil {
		return nil, err
	}
	scheduler := NewScheduler(st)
	shutdown := make(chan struct{})
	handler := api.NewHandlerWithShutdown(st, scheduler.Wake, func() {
		select {
		case <-shutdown:
		default:
			close(shutdown)
		}
	})
	httpSrv := &http.Server{Handler: handler}
	listener, err := net.Listen("tcp", cfg.Addr)
	if err != nil {
		_ = st.Close()
		return nil, err
	}
	server := &Server{store: st, scheduler: scheduler, http: httpSrv, listener: listener, shutdown: shutdown}
	if cfg.UnixSocket != "" {
		_ = os.Remove(cfg.UnixSocket)
		socket, err := net.Listen("unix", cfg.UnixSocket)
		if err != nil {
			_ = listener.Close()
			_ = st.Close()
			return nil, err
		}
		server.socket = socket
		server.socketSrv = &http.Server{Handler: handler}
	}
	return server, nil
}

func (s *Server) Serve(ctx context.Context) error {
	runCtx, cancel := context.WithCancel(ctx)
	s.cancel = cancel
	if err := s.scheduler.Start(runCtx); err != nil {
		cancel()
		return err
	}
	errc := make(chan error, 2)
	go func() {
		errc <- s.http.Serve(s.listener)
	}()
	if s.socketSrv != nil {
		go func() {
			errc <- s.socketSrv.Serve(s.socket)
		}()
	}
	select {
	case <-ctx.Done():
		return s.Shutdown(context.Background())
	case <-s.shutdown:
		return s.Shutdown(context.Background())
	case err := <-errc:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	}
}

func (s *Server) Shutdown(ctx context.Context) error {
	var err error
	if s.cancel != nil {
		s.cancel()
	}
	if s.http != nil {
		err = errors.Join(err, s.http.Shutdown(ctx))
	}
	if s.socketSrv != nil {
		err = errors.Join(err, s.socketSrv.Shutdown(ctx))
	}
	s.scheduler.Wait()
	if s.store != nil {
		err = errors.Join(err, s.store.Close())
	}
	return err
}

func DefaultDBPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("resolve home dir: %w", err)
	}
	return home + "/.agentflow/agentflow.db", nil
}
