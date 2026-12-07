package module

import (
	"context"
	"encoding/json"
	"fmt"
	"gobattle/common/api"
	"gobattle/common/protocol"
	"gobattle/framework/btrouter"
	"gobattle/framework/btrpc"
	"gobattle/game/domain"
	"gobattle/game/service"
	"strconv"
	"strings"
)

var _ api.GmApi = (*GmApiModule)(nil)

type GmApiModule struct {
	itemService  *service.ItemService
	faultService *service.FaultService
	gmMap        map[string]gmFunc
}
type gmFunc func(ctx context.Context, args string) string

func NewGmApiModule(itemService *service.ItemService, faultService *service.FaultService) *GmApiModule {
	m := &GmApiModule{
		itemService:  itemService,
		faultService: faultService,
		gmMap:        make(map[string]gmFunc),
	}
	m.gmMap["GMItemAdd"] = m.gmItemAdd
	if faultService != nil {
		m.gmMap["GMFaultStart"] = m.gmFaultStart
		m.gmMap["GMFaultStop"] = m.gmFaultStop
		m.gmMap["GMFaultStatus"] = m.gmFaultStatus
	}
	return m
}

func (m *GmApiModule) gmFaultStart(ctx context.Context, args string) string {
	var params domain.Fault
	if err := json.Unmarshal([]byte(args), &params); err != nil {
		return "invalid fault JSON"
	}
	if err := m.faultService.Start(btrpc.UserId(ctx), params); err != nil {
		return err.Error()
	}
	return "ok"
}

func (m *GmApiModule) gmFaultStop(ctx context.Context, args string) string {
	if err := m.faultService.Stop(ctx, btrpc.UserId(ctx)); err != nil {
		return err.Error()
	}
	return "ok"
}

func (m *GmApiModule) gmFaultStatus(ctx context.Context, args string) string {
	data, _ := json.Marshal(m.faultService.Status())
	return string(data)
}

func (m *GmApiModule) gmItemAdd(ctx context.Context, args string) string {
	split := strings.Split(args, "|")
	userId, _ := strconv.ParseInt(split[0], 10, 64)
	category, _ := strconv.Atoi(split[1])
	itemId, _ := strconv.Atoi(split[2])
	num, _ := strconv.ParseInt(split[3], 10, 64)

	_, err := m.itemService.Add(ctx, userId, []domain.ItemAmount{
		{ItemKey: domain.ItemKey{Category: domain.ItemCategory(category), ItemId: itemId}, Count: num},
	}, 0)
	if err != nil {
		return err.Error()
	}
	return "ok"
}

func GMRespFail(args ...any) (*protocol.GMResp, error) {
	var parts []string

	for _, arg := range args {
		parts = append(parts, fmt.Sprint(arg))
	}

	join := strings.Join(parts, " ")
	return &protocol.GMResp{Msg: join}, btrouter.CodeInvalidArgument
}
func GMRespSucc(args ...any) (*protocol.GMResp, error) {
	var parts []string

	for _, arg := range args {
		parts = append(parts, fmt.Sprint(arg))
	}

	join := strings.Join(parts, " ")
	return &protocol.GMResp{Msg: join}, nil
}

func (m *GmApiModule) Exec(ctx context.Context, req *protocol.GMReq) (*protocol.GMResp, error) {
	fn, ok := m.gmMap[req.Name]
	if !ok {
		return GMRespFail("no gm:", req.Name)
	}
	return GMRespSucc(fn(ctx, req.Args))
}
