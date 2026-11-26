package module

import (
	"gobattle/common/protocol"
	"gobattle/framework/btrouter"
	"gobattle/game/service"
)

type DsBattleModule struct {
	battleService *service.BattleService
}

func NewDsBattleModule(battleService *service.BattleService) *DsBattleModule {
	return &DsBattleModule{battleService: battleService}
}

func (m *DsBattleModule) RegisterRoutes(r *btrouter.RouterHandler) {
	btrouter.Handle(r, protocol.MsgDsBattleStart, m.Start)
	btrouter.Handle(r, protocol.MsgDsBattleEnd, m.End)
}

func (m *DsBattleModule) Start(ctx *btrouter.RequestContext, req *protocol.DsBattleStartReq) (*protocol.DsBattleStartResp, error) {
	ds, ok := service.GetDs(ctx.Conn())
	if !ok {
		return nil, protocol.CodeDsNotRegistered
	}
	battle, err := m.battleService.Start(ds, req.BattleId)
	if err != nil {
		return nil, err
	}
	return &protocol.DsBattleStartResp{BattleId: battle.Id}, nil
}

func (m *DsBattleModule) End(ctx *btrouter.RequestContext, req *protocol.DsBattleEndReq) (*protocol.DsBattleEndResp, error) {
	ds, ok := service.GetDs(ctx.Conn())
	if !ok {
		return nil, protocol.CodeDsNotRegistered
	}
	battle, err := m.battleService.End(ds, req.BattleId, req.Statistics)
	if err != nil {
		return nil, err
	}
	return &protocol.DsBattleEndResp{BattleId: battle.Id}, nil
}
