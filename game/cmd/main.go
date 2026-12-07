package main

import (
	"github.com/google/gops/agent"
	"gobattle/common/api"
	"gobattle/game/config"
	"log"
	"net/http"
	_ "net/http/pprof"
)

var roleSetups = map[string]func(a *app){
	api.GroupLogic: setupLogic,
	api.GroupMatch: setupMatch,
}

func main() {

	config.Load()
	cfg := config.Game

	startGops()
	startPprof(cfg.Role)

	setup, ok := roleSetups[cfg.Role]
	if !ok {
		panic("unknown role: " + cfg.Role)
	}
	app := newApp(cfg)
	setup(app)
	app.run()
}

func startGops() {
	if err := agent.Listen(agent.Options{}); err != nil {
		log.Fatal(err)
	}
}

func startPprof(role string) {
	if role != api.GroupLogic {
		return
	}
	go func() {
		err := http.ListenAndServe("127.0.0.1:6060", nil)
		if err != nil {
			panic(err)
		}
	}()
}
