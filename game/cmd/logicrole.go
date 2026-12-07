package main

import (
	"context"
	"gobattle/common/api"
	"gobattle/common/redis"
	"gobattle/common/redis/sessionstore"
	"gobattle/framework/btlog"
	"gobattle/framework/btrpc"
	"gobattle/game/config"
	"gobattle/game/module"
	"gobattle/game/repository"
	"gobattle/game/service"
	"os"
	"time"
)

func setupLogic(a *app) {
	cfg := a.cfg
	db := openDB(cfg.DB)
	a.onStop(func(ctx context.Context) {
		if err := db.Close(); err != nil {
			btlog.Ins().Error("dbCloseError", "err", err)
		}
	})

	queryTimeout := cfg.DB.QueryTimeout.Duration()
	redisClient := redis.NewClient(cfg.Redis)
	pingCtx, pingCancel := context.WithTimeout(context.Background(), 2*time.Second)
	if err := redisClient.Ping(pingCtx).Err(); err != nil {
		pingCancel()
		redisClient.Close()
		panic(err)
	}
	pingCancel()
	a.onStop(func(ctx context.Context) { redisClient.Close() })
	var faultService *service.FaultService
	b := os.Getenv("GOBATTLE_FAULT_ENABLE") == "1"
	b = true //todo 测试
	if b {
		faultService = service.NewFaultService()
		a.onStop(func(ctx context.Context) {
			if err := faultService.Stop(ctx, 0); err != nil {
				btlog.Ins().Error("faultStopFailed", "err", err)
			}
		})
	}
	pushService := service.NewPushService(nil, sessionstore.NewOnlineReader(redisClient))
	userService := service.NewUserService(db, a.idNode, queryTimeout)
	itemService := service.NewItemService(db, pushService, a.idNode, queryTimeout, a.tplMgr, faultService)
	shopService := service.NewShopService(db, a.tplMgr, itemService, a.idNode, queryTimeout)

	btrpc.Register[api.UserApi](a.rpcServer, module.NewUserApiModule(userService))
	btrpc.Register[api.ItemApi](a.rpcServer, module.NewItemApiModule(itemService))
	btrpc.Register[api.ShopApi](a.rpcServer, module.NewShopApiModule(shopService))
	btrpc.Register[api.GmApi](a.rpcServer, module.NewGmApiModule(itemService, faultService))

	btlog.Ins().Info("logicSetup", "queryTimeout", queryTimeout.String())
}

func openDB(c config.DBConfig) *repository.DB {
	openCtx, openCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer openCancel()
	db, err := repository.OpenDB(openCtx, repository.DBOptions{
		Host: c.Host, Port: c.Port, User: c.User, Password: c.Password, Database: c.Database,
		MaxOpenConns: c.MaxOpenConns, MaxIdleConns: c.MaxIdleConns,
		ConnMaxLifetime: c.ConnMaxLifetime.Duration(), ConnMaxIdleTime: c.ConnMaxIdleTime.Duration(),
	})
	if err != nil {
		panic(err)
	}
	return db
}
