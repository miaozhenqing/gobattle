package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"gobattle/common/protocol"
	"gobattle/framework/btlog"
	"gobattle/framework/btrouter"
	"math/rand"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"time"
)

const (
	heartbeatInterval = 10 * time.Second
	requestTimeout    = 10 * time.Second
	shopId            = 1
	costItemId        = 10001
	rewardItemId      = 10002
	shopPrice         = 10
	rewardCount       = 1
	replenishCount    = 100
	gameMode          = 1
	mapId             = 1
)

var matchMu sync.Mutex

type startRequest struct {
	ClientCount       int             `json:"clientCount"`
	RequestIntervalMs int             `json:"requestIntervalMs"`
	Fault             json.RawMessage `json:"fault,omitempty"`
}

type testRunner struct {
	mu       sync.Mutex
	cancel   context.CancelFunc
	addr     string
	username string
}

func main() {
	addrTest := "127.0.0.1:9528"
	//addrTest := "127.0.0.1:30528"
	addr := flag.String("addr", addrTest, "gateway addr")
	username := flag.String("username", "test", "login username prefix")
	httpAddr := flag.String("httpAddr", "127.0.0.1:18080", "test control HTTP addr")
	flag.Parse()

	runner := &testRunner{addr: *addr, username: *username}
	mux := http.NewServeMux()
	mux.HandleFunc("/start", runner.start)
	mux.HandleFunc("/stop", runner.stop)
	server := &http.Server{Addr: *httpAddr, Handler: mux}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	go func() {
		<-ctx.Done()
		runner.cancelRun()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = server.Shutdown(shutdownCtx)
	}()
	btlog.Ins().Info("testClientHTTPReady", "addr", *httpAddr)
	if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		btlog.Ins().Error("testClientHTTPFailed", "err", err)
	}
}

func (r *testRunner) start(w http.ResponseWriter, req *http.Request) {
	if req.Method != http.MethodPost {
		http.Error(w, "POST required", http.StatusMethodNotAllowed)
		return
	}
	var params startRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, req.Body, 4096)).Decode(&params); err != nil {
		http.Error(w, "invalid JSON", http.StatusBadRequest)
		return
	}
	if params.ClientCount <= 0 || params.RequestIntervalMs <= 0 {
		http.Error(w, "clientCount and requestIntervalMs must be positive", http.StatusBadRequest)
		return
	}
	interval := time.Duration(params.RequestIntervalMs) * time.Millisecond
	if interval/time.Millisecond != time.Duration(params.RequestIntervalMs) {
		http.Error(w, "requestIntervalMs too large", http.StatusBadRequest)
		return
	}
	r.mu.Lock()
	if r.cancel != nil {
		r.mu.Unlock()
		http.Error(w, "test already running or stopping", http.StatusConflict)
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	r.cancel = cancel
	r.mu.Unlock()
	go r.run(ctx, params.ClientCount, interval, params.Fault)
	w.WriteHeader(http.StatusAccepted)
	_, _ = fmt.Fprintln(w, "started")
}

func (r *testRunner) stop(w http.ResponseWriter, req *http.Request) {
	if req.Method != http.MethodPost {
		http.Error(w, "POST required", http.StatusMethodNotAllowed)
		return
	}
	if !r.cancelRun() {
		http.Error(w, "no test running", http.StatusConflict)
		return
	}
	w.WriteHeader(http.StatusAccepted)
	_, _ = fmt.Fprintln(w, "stopping")
}

func (r *testRunner) cancelRun() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.cancel == nil {
		return false
	}
	r.cancel()
	return true
}

func (r *testRunner) run(ctx context.Context, count int, interval time.Duration, fault json.RawMessage) {
	var wg sync.WaitGroup
	var faultOnce sync.Once
	var faultClient *btrouter.Client
	triggerFault := func(client *btrouter.Client) {
		if len(fault) == 0 || string(fault) == "null" {
			return
		}
		faultOnce.Do(func() {
			if err := execGM(ctx, client, "GMFaultStart", string(fault)); err != nil {
				btlog.Ins().Error("faultStartFailed", "err", err)
				return
			}
			faultClient = client
			btlog.Ins().Info("faultStartSuccess", "fault", string(fault))
		})
	}
	stopDone := make(chan struct{})
	go func() {
		defer close(stopDone)
		<-ctx.Done()
		faultOnce.Do(func() {})
		client := faultClient
		if client != nil {
			stopCtx, cancel := context.WithTimeout(context.Background(), requestTimeout)
			defer cancel()
			if err := execGM(stopCtx, client, "GMFaultStop", ""); err != nil {
				btlog.Ins().Error("faultStopFailed", "err", err)
			}
		}
	}()
	for i := 0; i < count; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			name := fmt.Sprintf("%s%d", r.username, i+1)
			if err := pause(ctx, time.Duration(rand.Int63n(int64(interval)))); err != nil {
				return
			}
			for ctx.Err() == nil {
				if err := runClient(ctx, r.addr, name, interval, triggerFault, stopDone); err != nil && ctx.Err() == nil {
					btlog.Ins().Error("clientFailed", "username", name, "err", err)
				}
				if err := wait(ctx, interval); err != nil {
					return
				}
			}
		}(i)
	}
	wg.Wait()
	<-stopDone
	r.mu.Lock()
	r.cancel = nil
	r.mu.Unlock()
	btlog.Ins().Info("testClientStopped")
}

func runClient(ctx context.Context, addr, username string, interval time.Duration, triggerFault func(*btrouter.Client), stopDone <-chan struct{}) error {
	client, err := btrouter.Dial(addr, 4096, btrouter.JSONCodec{}, func(msgId uint32, data []byte) {
		btlog.Ins().Info("clientPush", "username", username, "msgId", msgId, "data", string(data))
	})
	if err != nil {
		return fmt.Errorf("dial: %w", err)
	}
	defer func() {
		if ctx.Err() != nil {
			<-stopDone
		}
		client.Close()
	}()
	login, err := call[protocol.LoginResp](ctx, client, protocol.MsgLogin, &protocol.LoginReq{Username: username})
	if err != nil {
		return fmt.Errorf("login: %w", err)
	}
	btlog.Ins().Info("clientLogin", "username", username, "userId", login.UserId)
	go heartbeats(ctx, client, login.UserId)
	triggerFault(client)
	for ctx.Err() == nil {
		if err := simulateCycle(ctx, client, login.UserId, interval); err != nil {
			return err
		}
		btlog.Ins().Info("clientCycleSuccess", "username", username, "userId", login.UserId)
	}
	return ctx.Err()
}

func heartbeats(ctx context.Context, client *btrouter.Client, userId int64) {
	ticker := time.NewTicker(heartbeatInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-client.Done():
			return
		case <-ticker.C:
			if _, err := call[protocol.HeartBeatResp](ctx, client, protocol.MsgHeartBeat, &protocol.HeartBeatReq{UserId: userId}); err != nil {
				if ctx.Err() == nil {
					btlog.Ins().Error("clientHeartbeatFailed", "userId", userId, "err", err)
					client.Close()
				}
				return
			}
		}
	}
}

func simulateCycle(ctx context.Context, client *btrouter.Client, userId int64, interval time.Duration) error {
	gold, tokens, err := itemCounts(ctx, client)
	if err != nil {
		return fmt.Errorf("item list before buy: %w", err)
	}
	if gold < shopPrice {
		if err := wait(ctx, interval); err != nil {
			return err
		}
		resp, err := call[protocol.GMResp](ctx, client, protocol.MsgGM, &protocol.GMReq{
			Name: "GMItemAdd",
			Args: fmt.Sprintf("%d|1|%d|%d", userId, costItemId, replenishCount),
		})
		if err != nil {
			return fmt.Errorf("replenish: %w", err)
		}
		if resp.Msg != "ok" {
			return fmt.Errorf("replenish: %s", resp.Msg)
		}
		if err := wait(ctx, interval); err != nil {
			return err
		}
		gold, tokens, err = itemCounts(ctx, client)
		if err != nil {
			return fmt.Errorf("item list after replenish: %w", err)
		}
		if gold < shopPrice {
			return fmt.Errorf("replenish not applied: gold %d", gold)
		}
	}
	if err := wait(ctx, interval); err != nil {
		return err
	}
	purchase, err := call[protocol.ShopBuyResp](ctx, client, protocol.MsgShopBuy, &protocol.ShopBuyReq{ShopId: shopId})
	if err != nil {
		return fmt.Errorf("buy: %w", err)
	}
	if purchase.ShopId != shopId {
		return fmt.Errorf("buy: unexpected shopId %d", purchase.ShopId)
	}
	if err := wait(ctx, interval); err != nil {
		return err
	}
	newGold, newTokens, err := itemCounts(ctx, client)
	if err != nil {
		return fmt.Errorf("item list after buy: %w", err)
	}
	if newGold != gold-shopPrice || newTokens != tokens+rewardCount {
		return fmt.Errorf("buy not applied: gold %d/%d tokens %d/%d", newGold, gold-shopPrice, newTokens, tokens+rewardCount)
	}
	if err := wait(ctx, interval); err != nil {
		return err
	}
	matchMu.Lock()
	defer matchMu.Unlock()
	battle, err := call[protocol.BattleQueryResp](ctx, client, protocol.MsgBattleQuery, &protocol.BattleQueryReq{})
	if err != nil {
		return fmt.Errorf("battle query: %w", err)
	}
	if battle.BattleId != 0 {
		return fmt.Errorf("player already in battle: %d", battle.BattleId)
	}
	if err := wait(ctx, interval); err != nil {
		return err
	}
	_, err = call[protocol.MatchStartResp](ctx, client, protocol.MsgMatchStart, &protocol.MatchStartReq{GameMode: gameMode, MapId: mapId})
	if err != nil {
		return fmt.Errorf("match start: %w", err)
	}
	if err := wait(ctx, interval); err != nil {
		return err
	}
	_, err = call[protocol.MatchCancelResp](ctx, client, protocol.MsgMatchCancel, &protocol.MatchCancelReq{})
	if err != nil {
		return fmt.Errorf("match cancel: %w", err)
	}
	return nil
}

func itemCounts(ctx context.Context, client *btrouter.Client) (gold, tokens int64, err error) {
	resp, err := call[protocol.ItemListResp](ctx, client, protocol.MsgItemList, &protocol.ItemListReq{})
	if err != nil {
		return 0, 0, err
	}
	for _, item := range resp.Items {
		switch item.ItemId {
		case costItemId:
			gold = item.Count
		case rewardItemId:
			tokens = item.Count
		}
	}
	return gold, tokens, nil
}

func wait(ctx context.Context, interval time.Duration) error {
	return pause(ctx, interval/2+time.Duration(rand.Int63n(int64(interval))))
}

func pause(ctx context.Context, duration time.Duration) error {
	timer := time.NewTimer(duration)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func execGM(ctx context.Context, client *btrouter.Client, name, args string) error {
	resp, err := call[protocol.GMResp](ctx, client, protocol.MsgGM, &protocol.GMReq{Name: name, Args: args})
	if err != nil {
		return err
	}
	if resp.Msg != "ok" {
		return fmt.Errorf("%s: %s", name, resp.Msg)
	}
	return nil
}

func call[Resp any](ctx context.Context, client *btrouter.Client, msgId uint32, req any) (*Resp, error) {
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	return btrouter.Call[Resp](ctx, client, msgId, req)
}
