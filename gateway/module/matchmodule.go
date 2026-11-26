package module

import (
	"gobattle/common/api"
	"gobattle/common/protocol"
	"gobattle/framework/btrouter"
	"gobattle/framework/btsession"
)

type MatchModule struct {
	matchApi api.MatchApi
}

func NewMatchModule(matchApi api.MatchApi) *MatchModule {
	return &MatchModule{matchApi: matchApi}
}

func (m *MatchModule) RegisterRoutes(r *btrouter.RouterHandler) {
	btrouter.Handle(r, protocol.MsgMatchStart, m.Start)
	btrouter.Handle(r, protocol.MsgMatchCancel, m.Cancel)
	btrouter.Handle(r, protocol.MsgBattleQuery, m.QueryBattle)
}

func (m *MatchModule) Start(ctx *btrouter.RequestContext, req *protocol.MatchStartReq) (*protocol.MatchStartResp, error) {
	s, _ := btsession.GetSession(ctx.Conn())
	return m.matchApi.Start(rpcCtx(ctx), &api.MatchStartReq{MatchStartReq: *req, SessionId: s.SessionId(), Version: s.Version()})
}

func (m *MatchModule) Cancel(ctx *btrouter.RequestContext, _ *protocol.MatchCancelReq) (*protocol.MatchCancelResp, error) {
	s, _ := btsession.GetSession(ctx.Conn())
	return m.matchApi.Cancel(rpcCtx(ctx), &api.MatchSessionReq{SessionId: s.SessionId(), Version: s.Version()})
}

func (m *MatchModule) QueryBattle(ctx *btrouter.RequestContext, req *protocol.BattleQueryReq) (*protocol.BattleQueryResp, error) {
	return m.matchApi.QueryBattle(rpcCtx(ctx), req)
}
