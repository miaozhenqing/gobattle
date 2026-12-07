package btconfig

import (
	"os"
	"runtime"
	"time"

	"go.yaml.in/yaml/v3"

	"gobattle/framework/btnet"
)

type Duration time.Duration

func (d Duration) Duration() time.Duration { return time.Duration(d) }

func (d *Duration) UnmarshalYAML(value *yaml.Node) error {
	var s string
	if err := value.Decode(&s); err != nil {
		return err
	}
	v, err := time.ParseDuration(s)
	if err != nil {
		return err
	}
	*d = Duration(v)
	return nil
}

func LoadYAML(path string, v any) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	dec := yaml.NewDecoder(f)
	dec.KnownFields(true)
	return dec.Decode(v)
}

type ServerConfig struct {
	Name          string    `yaml:"name"`
	Host          string    `yaml:"host"`
	TcpPort       int       `yaml:"tcpPort"`
	MaxPacketSize int       `yaml:"maxPacketSize"`
	MaxConn       int       `yaml:"maxConn"`
	WriteTimeout  Duration  `yaml:"writeTimeout"`
	SendQueueSize int       `yaml:"sendQueueSize"`
	IdleTimeout   *Duration `yaml:"idleTimeout"`
	IOLoopSize    int       `yaml:"ioLoopSize"`
	BizLoopSize   int       `yaml:"bizLoopSize"`
}

func (c *ServerConfig) Options() btnet.Options {
	o := btnet.DefaultOptions()
	if c.Name != "" {
		o.Name = c.Name
	}
	if c.Host != "" {
		o.Host = c.Host
	}
	if c.TcpPort > 0 {
		o.TcpPort = c.TcpPort
	}
	if c.MaxPacketSize > 0 {
		o.MaxPacketSize = c.MaxPacketSize
	}
	if c.MaxConn > 0 {
		o.MaxConn = c.MaxConn
	}
	if c.WriteTimeout > 0 {
		o.WriteTimeout = c.WriteTimeout.Duration()
	}
	if c.SendQueueSize > 0 {
		o.SendQueueSize = c.SendQueueSize
	}
	if c.IdleTimeout != nil {
		o.IdleTimeout = c.IdleTimeout.Duration()
	}
	return o
}

func (c *ServerConfig) IOLoops() int {
	if c.IOLoopSize <= 0 {
		return runtime.NumCPU()
	}
	return c.IOLoopSize
}

func (c *ServerConfig) BizLoops() int {
	if c.BizLoopSize <= 0 {
		return 1
	}
	return c.BizLoopSize
}

type ZkConfig struct {
	Addrs          []string `yaml:"addrs"`
	Root           string   `yaml:"root"`
	SessionTimeout Duration `yaml:"sessionTimeout"`
}
