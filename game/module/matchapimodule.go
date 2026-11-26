package module

import (
	"context"
	"gobattle/common/api"
	"gobattle/common/protocol"
	"gobattle/framework/btrpc"
	"gobattle/game/service"
)

var _ api.MatchApi = (*MatchApiModule)(nil)

type MatchApiModule struct {
	matchService  *service.MatchService
	battleService *service.BattleService
}

func NewMatchApiModule(matchService *service.MatchService, battleService *service.BattleService) *MatchApiModule {
	return &MatchApiModule{matchService: matchService, battleService: battleService}
}

func (m *MatchApiModule) Start(ctx context.Context, req *api.MatchStartReq) (*protocol.MatchStartResp, error) {
	if err := m.matchService.Join(ctx, btrpc.UserId(ctx), req.SessionId, req.Version, req.GameMode, req.MapId); err != nil {
		return nil, err
	}
	return &protocol.MatchStartResp{GameMode: req.GameMode, MapId: req.MapId}, nil
}

func (m *MatchApiModule) Cancel(ctx context.Context, req *api.MatchSessionReq) (*protocol.MatchCancelResp, error) {
	if err := m.matchService.Cancel(btrpc.UserId(ctx), req.SessionId, req.Version); err != nil {
		return nil, err
	}
	return &protocol.MatchCancelResp{}, nil
}

func (m *MatchApiModule) QueryBattle(ctx context.Context, _ *protocol.BattleQueryReq) (*protocol.BattleQueryResp, error) {
	battle := m.battleService.GetUserBattle(btrpc.UserId(ctx))
	if battle == nil {
		return &protocol.BattleQueryResp{}, nil
	}
	return &protocol.BattleQueryResp{
		BattleId: battle.Id,
		GameMode: battle.GameMode,
		MapId:    battle.MapId,
		DsIP:     battle.Ds.IP,
		DsPort:   battle.Ds.Port,
		State:    battle.State,
	}, nil
}

func (m *MatchApiModule) Disconnect(ctx context.Context, req *api.MatchSessionReq) (*api.MatchDisconnectResp, error) {
	m.matchService.Disconnect(btrpc.UserId(ctx), req.SessionId, req.Version)
	return &api.MatchDisconnectResp{}, nil
}
