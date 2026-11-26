package api

import (
	"context"
	"gobattle/common/protocol"
	"gobattle/framework/btrpc"
)

type MatchApi interface {
	Start(ctx context.Context, req *MatchStartReq) (*protocol.MatchStartResp, error)
	Cancel(ctx context.Context, req *MatchSessionReq) (*protocol.MatchCancelResp, error)
	QueryBattle(ctx context.Context, req *protocol.BattleQueryReq) (*protocol.BattleQueryResp, error)
	Disconnect(ctx context.Context, req *MatchSessionReq) (*MatchDisconnectResp, error)
}

type MatchStartReq struct {
	protocol.MatchStartReq
	SessionId string `json:"sessionId"`
	Version   int64  `json:"version"`
}

type MatchSessionReq struct {
	SessionId string `json:"sessionId"`
	Version   int64  `json:"version"`
}

type MatchDisconnectResp struct{}

var _ MatchApi = (*MatchApiClient)(nil)

type MatchApiClient struct {
	inv btrpc.Invoker
}

func NewMatchApiClient(inv btrpc.Invoker) *MatchApiClient {
	return &MatchApiClient{inv: inv}
}

func (c *MatchApiClient) Start(ctx context.Context, req *MatchStartReq) (*protocol.MatchStartResp, error) {
	return btrpc.Invoke[protocol.MatchStartResp](ctx, c.inv, "MatchApi.Start", req)
}

func (c *MatchApiClient) Cancel(ctx context.Context, req *MatchSessionReq) (*protocol.MatchCancelResp, error) {
	return btrpc.Invoke[protocol.MatchCancelResp](ctx, c.inv, "MatchApi.Cancel", req)
}

func (c *MatchApiClient) QueryBattle(ctx context.Context, req *protocol.BattleQueryReq) (*protocol.BattleQueryResp, error) {
	return btrpc.Invoke[protocol.BattleQueryResp](ctx, c.inv, "MatchApi.QueryBattle", req)
}

func (c *MatchApiClient) Disconnect(ctx context.Context, req *MatchSessionReq) (*MatchDisconnectResp, error) {
	return btrpc.Invoke[MatchDisconnectResp](ctx, c.inv, "MatchApi.Disconnect", req)
}
