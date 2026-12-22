package config

import (
	"flag"
	"fmt"
	commonredis "gobattle/common/redis"
	"gobattle/framework/btconfig"
	"gobattle/framework/btrpc"
	"os"
	"strconv"
	"strings"
	"time"
)

var Gateway *GatewayConfig

type GatewayConfig struct {
	NodeIdBase        int64                 `yaml:"nodeIdBase"`
	NodeIdRangeSize   int                   `yaml:"nodeIdRangeSize"`
	NodeId            int64                 `yaml:"nodeId"`
	Server            btconfig.ServerConfig `yaml:"server"`
	Zk                btconfig.ZkConfig     `yaml:"zk"`
	Redis             commonredis.Config    `yaml:"-"`
	SessionTTL        btconfig.Duration     `yaml:"sessionTTL"`
	ReconcileInterval btconfig.Duration     `yaml:"reconcileInterval"`
	CallTimeout       btconfig.Duration     `yaml:"callTimeout"`
	RpcMaxPacketSize  int                   `yaml:"rpcMaxPacketSize"`
	HealthEnable      bool                  `yaml:"healthEnable"`
	RpcBreaker        btrpc.BreakerConfig   `yaml:"rpcBreaker"`
}

func Load() {
	path := flag.String("config", "gateway/gateway.yml", "config file")
	redisPath := flag.String("redisConfig", "common/redis/redis.yml", "redis config file")
	nodeId := flag.Int64("nodeId", 0, "override nodeId")
	port := flag.Int("port", 0, "override server.tcpPort")
	flag.Parse()

	cfg := &GatewayConfig{
		CallTimeout:       btconfig.Duration(3 * time.Second),
		RpcMaxPacketSize:  65536,
		SessionTTL:        btconfig.Duration(90 * time.Second),
		ReconcileInterval: btconfig.Duration(20 * time.Second),
		RpcBreaker:        btrpc.DefaultBreakerConfig(),
	}
	if err := btconfig.LoadYAML(*path, cfg); err != nil {
		panic(fmt.Sprintf("load config %s: %v", *path, err))
	}
	if err := cfg.RpcBreaker.Validate(); err != nil {
		panic(fmt.Sprintf("invalid rpcBreaker config: %v", err))
	}
	if err := btconfig.LoadYAML(*redisPath, &cfg.Redis); err != nil {
		panic(fmt.Sprintf("load redis config %s: %v", *redisPath, err))
	}
	if password, ok := os.LookupEnv("REDIS_PASSWORD"); ok {
		cfg.Redis.Password = password
	}
	if *nodeId > 0 {
		cfg.NodeId = *nodeId
	}
	if podName := os.Getenv("POD_NAME"); podName != "" {
		if !strings.HasPrefix(podName, "gateway-") {
			panic("invalid POD_NAME for gateway: " + podName)
		}
		ordinal, err := strconv.Atoi(strings.TrimPrefix(podName, "gateway-"))
		if err != nil || ordinal < 0 || cfg.NodeIdRangeSize <= 0 || ordinal >= cfg.NodeIdRangeSize || cfg.NodeIdBase <= 0 {
			panic("invalid POD_NAME or nodeIdBase for gateway: " + podName)
		}
		cfg.NodeId = cfg.NodeIdBase + int64(ordinal)
	}
	if *port > 0 {
		cfg.Server.TcpPort = *port
	}
	if cfg.NodeId <= 0 {
		panic("nodeId is required")
	}
	if cfg.Redis.Addr == "" || cfg.SessionTTL <= 2*cfg.ReconcileInterval || cfg.ReconcileInterval <= 0 {
		panic("invalid redis/sessionTTL/reconcileInterval")
	}
	Gateway = cfg
}
