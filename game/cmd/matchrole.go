package main

import (
	"context"
	"gobattle/common/api"
	"gobattle/common/redis"
	"gobattle/common/redis/sessionstore"
	"gobattle/framework/btconfig"
	"gobattle/framework/btlog"
	"gobattle/framework/btnet"
	"gobattle/framework/btrouter"
	"gobattle/framework/btrpc"
	"gobattle/game/module"
	"gobattle/game/service"
	"time"
)

func setupMatch(a *app) {
	cfg := a.cfg
	redisClient := redis.NewClient(cfg.Redis)
	pingCtx, pingCancel := context.WithTimeout(context.Background(), 2*time.Second)
	if err := redisClient.Ping(pingCtx).Err(); err != nil {
		pingCancel()
		redisClient.Close()
		panic(err)
	}
	pingCancel()
	a.onStop(func(ctx context.Context) { redisClient.Close() })

	dsRouter := btrouter.NewRouterHandler(btrouter.JSONCodec{})
	onlineReader := sessionstore.NewOnlineReader(redisClient)
	pushService := service.NewPushService(dsRouter, onlineReader)
	dsService := service.NewDsService()
	battleService := service.NewBattleService(dsService, pushService)
	matchService := service.NewMatchService(battleService, pushService, onlineReader, a.tplMgr)
	btrpc.Register[api.MatchApi](a.rpcServer, module.NewMatchApiModule(matchService, battleService))
	dsServer := newDsServer(cfg.DsServer, dsRouter, dsService, battleService)
	if err := dsServer.Server.Start(); err != nil {
		panic(err)
	}
	a.onStop(func(ctx context.Context) { dsServer.Shutdown(ctx) })
	battleService.Run()
	matchService.Run()
	a.onStop(func(ctx context.Context) { matchService.Stop(); battleService.Stop() })
	btlog.Ins().Info("matchSetup")
}

func newDsServer(c btconfig.ServerConfig, router *btrouter.RouterHandler, dsService *service.DsService, battleService *service.BattleService) *btnet.ServerGroup {
	router.AddInterceptor(btrouter.SlowLog(50 * time.Millisecond))
	router.RegisterModules(module.NewDsModule(dsService), module.NewDsBattleModule(battleService))

	worker := btnet.NewEventLoopGroup("ds-worker", c.IOLoops())
	biz := btnet.NewEventLoopGroup("ds-biz", c.BizLoops())
	s := btnet.NewServer(c.Options(), worker)
	connHandler := module.NewDsConnHandler(dsService)
	s.SetPipelineInitializer(func(p *btnet.Pipeline) {
		p.AddLast(btrouter.NewEnvelopeCodec())
		p.AddLastGroup(biz, connHandler)
		p.AddLastGroup(biz, router)
	})
	return &btnet.ServerGroup{Name: "ds", Server: s, Groups: []*btnet.EventLoopGroup{worker, biz}}
}
