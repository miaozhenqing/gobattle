package module

import (
	"context"
	"gobattle/common/api"
	"gobattle/framework/btlog"
	"gobattle/framework/btrpc"
	"gobattle/framework/btsession"
	"time"
)

type MatchDisconnectHandler struct {
	matchApi api.MatchApi
}

func NewMatchDisconnectHandler(matchApi api.MatchApi) *MatchDisconnectHandler {
	return &MatchDisconnectHandler{matchApi: matchApi}
}

func (h *MatchDisconnectHandler) OnUnbind(s *btsession.Session) {
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		ctx = btrpc.WithRequestMeta(ctx, btrpc.RequestMeta{UserId: s.UserId()})
		_, err := h.matchApi.Disconnect(ctx, &api.MatchSessionReq{SessionId: s.SessionId(), Version: s.Version()})
		if err != nil {
			btlog.Ins().Warn("matchDisconnectError", "userId", s.UserId(), "err", err)
		}
	}()
}
