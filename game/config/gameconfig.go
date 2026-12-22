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

var Game *GameConfig

type RpcConfig struct {
	btconfig.ServerConfig `yaml:",inline"`
	ExposeHost            string `yaml:"exposeHost"`
}

type GameConfig struct {
	NodeId           int64                 `yaml:"nodeId"`
	NodeIdBases      map[string]int64      `yaml:"nodeIdBases"`
	NodeIdRangeSize  int                   `yaml:"nodeIdRangeSize"`
	Role             string                `yaml:"role"`
	Rpc              RpcConfig             `yaml:"rpc"`
	CallTimeout      btconfig.Duration     `yaml:"callTimeout"`
	RpcMaxPacketSize int                   `yaml:"rpcMaxPacketSize"`
	HealthEnable     bool                  `yaml:"healthEnable"`
	RpcBreaker       btrpc.BreakerConfig   `yaml:"rpcBreaker"`
	DsEnable         bool                  `yaml:"dsEnable"`
	DsServer         btconfig.ServerConfig `yaml:"dsServer"`
	Zk               btconfig.ZkConfig     `yaml:"zk"`
	Redis            commonredis.Config    `yaml:"-"`
	DB               DBConfig              `yaml:"db"`
}

type DBConfig struct {
	Host            string            `yaml:"host"`
	Port            int               `yaml:"port"`
	User            string            `yaml:"user"`
	Password        string            `yaml:"password"`
	Database        string            `yaml:"database"`
	MaxOpenConns    int               `yaml:"maxOpenConns"`
	MaxIdleConns    int               `yaml:"maxIdleConns"`
	ConnMaxLifetime btconfig.Duration `yaml:"connMaxLifetime"`
	ConnMaxIdleTime btconfig.Duration `yaml:"connMaxIdleTime"`
	QueryTimeout    btconfig.Duration `yaml:"queryTimeout"`
}

func Load() {
	path := flag.String("config", "game/game.yml", "config file")
	redisPath := flag.String("redisConfig", "common/redis/redis.yml", "redis config file")
	role := flag.String("role", "", "override role")
	nodeId := flag.Int64("nodeId", 0, "override nodeId")
	port := flag.Int("port", 0, "override rpc.tcpPort")
	flag.Parse()

	cfg := &GameConfig{
		CallTimeout:      btconfig.Duration(3 * time.Second),
		RpcMaxPacketSize: 65536,
		RpcBreaker:       btrpc.DefaultBreakerConfig(),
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
	if password, ok := os.LookupEnv("MYSQL_PASSWORD"); ok {
		cfg.DB.Password = password
	}
	if password, ok := os.LookupEnv("REDIS_PASSWORD"); ok {
		cfg.Redis.Password = password
	}
	if *role != "" {
		cfg.Role = *role
	}
	if *nodeId > 0 {
		cfg.NodeId = *nodeId
	}
	if podName := os.Getenv("POD_NAME"); podName != "" {
		prefix := cfg.Role + "-"
		if !strings.HasPrefix(podName, prefix) {
			panic("invalid POD_NAME for role: " + podName)
		}
		nodeIdBase, exists := cfg.NodeIdBases[cfg.Role]
		ordinal, err := strconv.Atoi(strings.TrimPrefix(podName, prefix))
		if err != nil || ordinal < 0 || cfg.NodeIdRangeSize <= 0 || ordinal >= cfg.NodeIdRangeSize || !exists || nodeIdBase <= 0 {
			panic("invalid POD_NAME or nodeIdBases: " + podName)
		}
		cfg.NodeId = nodeIdBase + int64(ordinal)
	}
	if *port > 0 {
		cfg.Rpc.TcpPort = *port
	}

	if podIP := os.Getenv("POD_IP"); podIP != "" {
		cfg.Rpc.ExposeHost = podIP
	}
	if cfg.Rpc.ExposeHost == "" {
		cfg.Rpc.ExposeHost = "127.0.0.1"
	}
	cfg.Rpc.Host = cfg.Rpc.ExposeHost

	if cfg.NodeId <= 0 || cfg.Role == "" {
		panic("nodeId and role are required")
	}
	if cfg.Redis.Addr == "" {
		panic("redis addr is required")
	}
	Game = cfg
}

func (c *GameConfig) RpcAddr() string {
	return c.Rpc.ExposeHost + ":" + strconv.Itoa(c.Rpc.TcpPort)
}
