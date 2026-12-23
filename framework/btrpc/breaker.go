package btrpc

import (
	"errors"
	"gobattle/framework/btconfig"
	"gobattle/framework/btlog"
	"sync"
	"time"
)

type BreakerConfig struct {
	Enable              bool              `yaml:"enable"`
	Window              btconfig.Duration `yaml:"window"`              // 统计窗口，按 1 秒分桶
	MinRequests         int               `yaml:"minRequests"`         // 窗口内请求数达到这个值才按失败率判定，避免样本少时误判
	FailureRate         float64           `yaml:"failureRate"`         // 失败率阈值 (0,1]
	ConsecutiveFailures int               `yaml:"consecutiveFailures"` // 连续失败阈值，<=0 表示不启用
	CooldownDuration    btconfig.Duration `yaml:"cooldownDuration"`    // open 状态冷却多久后允许探测
}

func DefaultBreakerConfig() BreakerConfig {
	return BreakerConfig{
		Enable:              false,
		Window:              btconfig.Duration(10 * time.Second),
		MinRequests:         20,
		FailureRate:         0.5,
		ConsecutiveFailures: 5,
		CooldownDuration:    btconfig.Duration(5 * time.Second),
	}
}
func (c BreakerConfig) Validate() error {
	if !c.Enable {
		return nil
	}
	if c.Window.Duration() < time.Second || c.CooldownDuration <= 0 || c.MinRequests <= 0 ||
		c.FailureRate <= 0 || c.FailureRate > 1 {
		return errors.New("invalid breakers config")
	}
	return nil
}

type breakerState uint8

const (
	stateClosed breakerState = iota
	stateOpen
	stateHalfOpen
)

func (s breakerState) String() string {
	arr := [...]string{"closed", "open", "halfOpen"}
	return arr[s]
}

// callResult 一次调用的结果
type callResult uint8

const (
	callResultSuccess callResult = iota // 拿到了对端响应
	callResultFailure                   // 传输层失败
	callResultIgnore                    // 调用方主动取消，不计入统计
)

// 一秒的统计数据
type bucket struct {
	sec   int64 //当前桶对应的秒，和当前秒不一致说明是旧数据
	total int
	fail  int
}

type breaker struct {
	cfg    BreakerConfig
	group  string
	nodeId int64

	mu         sync.Mutex
	state      breakerState
	buckets    []bucket
	consecFail int       //连续失败次数，成功一次就清零
	openedTime time.Time //进入open的时间
	probing    bool      //halfOpen下已放出探测请求且结果未回
}

func newBreaker(cfg BreakerConfig, group string, nodeId int64) *breaker {
	n := int(cfg.Window.Duration() / time.Second) //计算桶的数量
	return &breaker{cfg: cfg, group: group, nodeId: nodeId, buckets: make([]bucket, max(n, 1))}
}

// 判定该次请求能否发往节点
// 熔断状态：1.关闭，否；2.开启，检验冷却是否到期；3.半开，只有探测
func (b *breaker) Allow(now time.Time) (allowed bool, probe bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	switch b.state {
	case stateClosed:
		return true, false
	case stateOpen:
		if now.Sub(b.openedTime) < b.cfg.CooldownDuration.Duration() {
			//冷却中
			return false, false
		}
		b.setState(stateHalfOpen, now)
		fallthrough
	case stateHalfOpen:
		if b.probing {
			return false, false //已有探测
		}
		b.probing = true
		return true, true
	}
	return false, false
}

func (b *breaker) setState(s breakerState, now time.Time) {
	if b.state == s {
		return
	}
	from := b.state
	b.state = s
	switch s {
	case stateOpen:
		b.openedTime = now
	case stateClosed:
		clear(b.buckets)
		b.consecFail = 0
	}
	btlog.Ins().Warn("rpcBreakerState", "group", b.group, "nodeId", b.nodeId, "from", from.String(), "to", s.String())
}
func (b *breaker) State() breakerState {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.state
}

func (b *breaker) Done(probe bool, result callResult, now time.Time) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if probe {
		b.probing = false //结束探测
		if result == callResultSuccess {
			b.setState(stateClosed, now) //探测成功，关闭熔断
		}
		if result == callResultFailure {
			b.setState(stateOpen, now) //探测失败，重新即使冷却
		}
		//ignore，probing清除，下一次请求会重新探测
		return
	}
	//只在claosed状态计数
	if b.state != stateClosed || result == callResultIgnore {
		return
	}
	bk := b.getBucket(now)
	bk.total++
	if result == callResultFailure {
		bk.fail++
		b.consecFail++
	} else {
		b.consecFail = 0
	}
	open, total, fail := b.shouldOpen(now)
	if open {
		btlog.Ins().Warn("rpcBreakerOpen", "group", b.group, "nodeId", b.nodeId,
			"total", total, "fail", fail, "consecFail", b.consecFail)
		b.setState(stateOpen, now)
	}
}

// 取当前秒的桶
func (b *breaker) getBucket(now time.Time) *bucket {
	second := now.Unix()
	i := second % int64(len(b.buckets))
	bk := &b.buckets[i]
	if bk.sec != second {
		*bk = bucket{sec: second}
	}
	return bk
}

func (b *breaker) shouldOpen(now time.Time) (open bool, total int, fail int) {
	total, fail = b.sum(now)

	if b.cfg.ConsecutiveFailures > 0 && b.consecFail >= b.cfg.ConsecutiveFailures {
		return true, total, fail
	}
	return total >= b.cfg.MinRequests &&
		float64(fail) >= b.cfg.FailureRate*float64(total), total, fail
}

// 统计两段时间内的数量
func (b *breaker) sum(now time.Time) (total int, fail int) {
	minSecond := now.Unix() - int64(len(b.buckets)) + 1
	for _, bk := range b.buckets {
		if bk.sec >= minSecond {
			total += bk.total
			fail += bk.fail
		}
	}
	return
}
