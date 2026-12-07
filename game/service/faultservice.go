package service

import (
	"context"
	"fmt"
	"gobattle/framework/btlog"
	"gobattle/game/domain"
	"gobattle/game/repository"
	"runtime"
	"sync"
	"time"
)

type faultRun struct {
	params    domain.Fault
	userId    int64
	ctx       context.Context
	cancel    context.CancelFunc
	done      chan struct{}
	startedAt time.Time
	gate      sync.Mutex
	requests  sync.WaitGroup
}

type FaultService struct {
	mu  sync.Mutex
	run *faultRun
}

func NewFaultService() *FaultService {
	return &FaultService{}
}

func (s *FaultService) Start(userId int64, params domain.Fault) error {
	if params.DurationSeconds == 0 {
		params.DurationSeconds = 60
	}
	if params.DurationSeconds < 1 || params.DurationSeconds > 300 {
		return fmt.Errorf("durationSeconds must be between 1 and 300")
	}
	switch params.Type {
	case "cpu":
		if params.Workers == 0 {
			params.Workers = 1
		}
		if params.Workers < 1 || params.Workers > min(runtime.GOMAXPROCS(0), 8) {
			return fmt.Errorf("workers must be between 1 and %d", min(runtime.GOMAXPROCS(0), 8))
		}
	case "memory":
		if params.MemoryMB == 0 {
			params.MemoryMB = 64
		}
		if params.MemoryMB < 1 || params.MemoryMB > 256 {
			return fmt.Errorf("memoryMB must be between 1 and 256")
		}
	case "goroutine":
		if params.Goroutines == 0 {
			params.Goroutines = 1000
		}
		if params.Goroutines < 1 || params.Goroutines > 10000 {
			return fmt.Errorf("goroutines must be between 1 and 10000")
		}
	case "mutex", "dbSlow":
		if params.DelayMs == 0 {
			params.DelayMs = 500
		}
		if params.DelayMs < 1 || params.DelayMs > 2000 {
			return fmt.Errorf("delayMs must be between 1 and 2000")
		}
	default:
		return fmt.Errorf("type must be cpu, memory, goroutine, mutex or dbSlow")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.run != nil {
		return fmt.Errorf("fault already running or stopping")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(params.DurationSeconds)*time.Second)
	run := &faultRun{params: params, userId: userId, ctx: ctx, cancel: cancel, done: make(chan struct{}), startedAt: time.Now()}
	s.run = run
	btlog.Ins().Info("faultStarted", "type", params.Type, "durationSeconds", params.DurationSeconds)
	go s.execute(run)
	return nil
}

func (s *FaultService) Stop(ctx context.Context, userId int64) error {
	s.mu.Lock()
	run := s.run
	if run == nil && userId == 0 {
		s.mu.Unlock()
		return nil
	}
	if run == nil || (userId != 0 && run.userId != userId) {
		s.mu.Unlock()
		return fmt.Errorf("no fault owned by this user on this node")
	}
	run.cancel()
	s.mu.Unlock()
	select {
	case <-run.done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (s *FaultService) Status() domain.FaultStatus {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.run == nil {
		return domain.FaultStatus{}
	}
	run := s.run
	params := run.params
	deadline, _ := run.ctx.Deadline()
	return domain.FaultStatus{Running: true, Stopping: run.ctx.Err() != nil, Fault: &params,
		StartedAt: run.startedAt.UnixMilli(), EndsAt: deadline.UnixMilli()}
}

func (s *FaultService) execute(run *faultRun) {
	defer func() {
		s.mu.Lock()
		run.cancel()
		s.mu.Unlock()
		run.requests.Wait()
		s.mu.Lock()
		s.run = nil
		close(run.done)
		s.mu.Unlock()
		btlog.Ins().Info("faultStopped", "type", run.params.Type)
	}()
	switch run.params.Type {
	case "cpu":
		var workers sync.WaitGroup
		for i := 0; i < run.params.Workers; i++ {
			workers.Add(1)
			go func() {
				defer workers.Done()
				for {
					select {
					case <-run.ctx.Done():
						return
					default:
					}
				}
			}()
		}
		workers.Wait()
	case "memory":
		blocks := make([][]byte, 0, run.params.MemoryMB)
		for i := 0; i < run.params.MemoryMB; i++ {
			if !waitFault(run.ctx, 100*time.Millisecond) {
				break
			}
			block := make([]byte, 1024*1024)
			for j := range block {
				block[j] = 1
			}
			blocks = append(blocks, block)
		}
		<-run.ctx.Done()
		runtime.KeepAlive(blocks)
	case "goroutine":
		var workers sync.WaitGroup
		for created := 0; created < run.params.Goroutines; {
			if !waitFault(run.ctx, 100*time.Millisecond) {
				break
			}
			batch := min(100, run.params.Goroutines-created)
			for i := 0; i < batch; i++ {
				workers.Add(1)
				go func() {
					defer workers.Done()
					<-run.ctx.Done()
				}()
			}
			created += batch
		}
		workers.Wait()
	case "mutex":
		previous := runtime.SetMutexProfileFraction(1)
		defer runtime.SetMutexProfileFraction(previous)
		<-run.ctx.Done()
	default:
		<-run.ctx.Done()
	}
}

func (s *FaultService) BeforeItemList(ctx context.Context, store *repository.TxStore) error {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	run := s.run
	if run == nil || run.ctx.Err() != nil || (run.params.Type != "mutex" && run.params.Type != "dbSlow") {
		s.mu.Unlock()
		return nil
	}
	run.requests.Add(1)
	s.mu.Unlock()
	defer run.requests.Done()

	ctx, cancel := context.WithCancel(ctx)
	stop := context.AfterFunc(run.ctx, cancel)
	defer stop()
	defer cancel()
	delay := time.Duration(run.params.DelayMs) * time.Millisecond
	if run.params.Type == "mutex" {
		run.gate.Lock()
		defer run.gate.Unlock()
		waitFault(ctx, delay)
		if run.ctx.Err() != nil {
			return nil
		}
		return ctx.Err()
	}
	if ctx.Err() != nil {
		return nil
	}
	return store.FaultRepository.SlowQuery(ctx, delay)
}

func waitFault(ctx context.Context, delay time.Duration) bool {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}
