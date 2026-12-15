package bthealth

import (
	"errors"
	"net"
	"net/http"
	"strconv"
	"sync/atomic"
	"time"

	"gobattle/framework/btlog"
)

const Port = 18081

type Server struct {
	server  *http.Server
	healthy atomic.Bool
}

func Start() (*Server, error) {
	listener, err := net.Listen("tcp", ":"+strconv.Itoa(Port))
	if err != nil {
		return nil, err
	}
	health := &Server{}
	mux := http.NewServeMux()
	mux.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) {
		if !health.healthy.Load() {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusOK)
	})
	health.server = &http.Server{Handler: mux, ReadHeaderTimeout: 2 * time.Second}
	go func() {
		if err := health.server.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
			health.healthy.Store(false)
			btlog.Ins().Error("healthServerError", "err", err)
		}
	}()
	return health, nil
}

func (s *Server) MarkHealthy() {
	s.healthy.Store(true)
}

func (s *Server) MarkUnhealthy() {
	s.healthy.Store(false)
}

func (s *Server) Close() {
	s.healthy.Store(false)
	_ = s.server.Close()
}
