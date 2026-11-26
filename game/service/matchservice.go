package service

import (
	"cmp"
	"context"
	"errors"
	"gobattle/common/protocol"
	"gobattle/common/redis/sessionstore"
	"gobattle/framework/btlog"
	"gobattle/framework/btrpc"
	"gobattle/game/tpl"
	"gobattle/game/util/timeutil"
	"maps"
	"net"
	"slices"
	"strconv"
	"sync"
	"time"
)

const (
	defaultMatchScore = 1000
	matchTickInterval = time.Second
)

type matchPoolKey struct {
	gameMode int
	mapId    int
}

type matchPlayer struct {
	userId     int64
	matchScore int
	poolKey    matchPoolKey
	joinTime   time.Time
	sessionId  string
	version    int64
}

type matchGroup struct {
	poolKey matchPoolKey
	players []*matchPlayer
}

type MatchService struct {
	battleService *BattleService
	pushService   *PushService
	onlineReader  *sessionstore.OnlineReader
	tplMgr        *tpl.TplManager

	mu                  sync.Mutex
	matchPools          map[matchPoolKey]map[int64]*matchPlayer
	matchPlayerByUserId map[int64]*matchPlayer

	tick *tickLoop
}

func NewMatchService(battleService *BattleService, pushService *PushService, onlineReader *sessionstore.OnlineReader, tplMgr *tpl.TplManager) *MatchService {
	s := &MatchService{
		battleService:       battleService,
		pushService:         pushService,
		onlineReader:        onlineReader,
		tplMgr:              tplMgr,
		matchPools:          make(map[matchPoolKey]map[int64]*matchPlayer),
		matchPlayerByUserId: make(map[int64]*matchPlayer),
	}
	s.tick = newTickLoop("match", matchTickInterval, s.matchTick)
	return s
}

func (s *MatchService) Run() {
	s.tick.run()
}

func (s *MatchService) Stop() {
	s.tick.stop()
}

func (s *MatchService) Join(ctx context.Context, userId int64, sessionId string, version int64, gameMode, mapId int) error {
	if modeTpl, ok := s.tplMgr.GetMatchModeTpl(gameMode); !ok || !modeTpl.HasMap(mapId) {
		return protocol.CodeMatchInvalidParam
	}
	if userId <= 0 || sessionId == "" || version <= 0 || btrpc.GetRequestMeta(ctx).PeerType != "gateway" {
		return protocol.CodeNotLogin
	}
	checkCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	current, exists, err := s.onlineReader.GetOnline(checkCtx, userId)
	cancel()
	if err != nil {
		return protocol.CodeLoginUnavailable
	}
	if !exists || current.SessionId != sessionId || current.Version != version || current.GatewayId != btrpc.GetRequestMeta(ctx).PeerId {
		return protocol.CodeNotLogin
	}
	if s.battleService.GetUserBattle(userId) != nil {
		return protocol.CodeBattleAlreadyIn
	}
	p := &matchPlayer{
		userId:     userId,
		matchScore: defaultMatchScore,
		poolKey:    matchPoolKey{gameMode: gameMode, mapId: mapId},
		joinTime:   timeutil.Now(),
		sessionId:  sessionId,
		version:    version,
	}

	s.mu.Lock()
	if old := s.matchPlayerByUserId[userId]; old != nil {
		if old.version >= version {
			s.mu.Unlock()
			return protocol.CodeMatchAlreadyIn
		}
		s.removeFromPoolLocked(old)
	}
	s.addToPoolLocked(p)
	s.mu.Unlock()

	btlog.Ins().Info("matchStart", "userId", p.userId, "gameMode", gameMode, "mapId", mapId, "matchScore", p.matchScore)
	return nil
}

func (s *MatchService) Cancel(userId int64, sessionId string, version int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	p := s.matchPlayerByUserId[userId]
	if p == nil || p.sessionId != sessionId || p.version != version {
		return protocol.CodeMatchNotIn
	}
	s.removeFromPoolLocked(p)
	btlog.Ins().Info("matchCancel", "userId", p.userId)
	return nil
}

func (s *MatchService) Disconnect(userId int64, sessionId string, version int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p := s.matchPlayerByUserId[userId]
	if p == nil || p.sessionId != sessionId || p.version != version {
		return
	}
	s.removeFromPoolLocked(p)
	btlog.Ins().Info("matchRemoveOnDisconnect", "userId", p.userId)
}

// 按入池先后为每人挑分数最近的人，凑够开局；等待超时的有多少人就带多少人开局
func (s *MatchService) matchTick() {
	s.mu.Lock()
	userIds := make([]int64, 0, len(s.matchPlayerByUserId))
	players := make(map[int64]*matchPlayer, len(s.matchPlayerByUserId))
	for userId, p := range s.matchPlayerByUserId {
		userIds = append(userIds, userId)
		players[userId] = p
	}
	s.mu.Unlock()
	checkCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	onlineByUser, err := s.onlineReader.GetOnlineBatch(checkCtx, userIds)
	cancel()
	if err != nil {
		btlog.Ins().Warn("matchOnlineCheckError", "err", err)
		return
	}
	if len(userIds) == 0 {
		return
	}

	now := timeutil.Now()
	s.mu.Lock()
	for userId, p := range players {
		if s.matchPlayerByUserId[userId] != p {
			continue
		}
		online, ok := onlineByUser[userId]
		if !ok || online.SessionId != p.sessionId || online.Version != p.version {
			s.removeFromPoolLocked(p)
		}
	}
	var matchedGroups []*matchGroup
	for poolKey, pool := range s.matchPools {
		modeTpl, _ := s.tplMgr.GetMatchModeTpl(poolKey.gameMode)
		// 先入池的先匹配，以他为基准挑分数最近的人
		sortedPlayers := slices.SortedFunc(maps.Values(pool), func(a, b *matchPlayer) int { return a.joinTime.Compare(b.joinTime) })
		for _, p := range sortedPlayers {
			// 可能已被前面的人挑走
			if s.matchPlayerByUserId[p.userId] != p {
				continue
			}
			timeout := now.Sub(p.joinTime) >= modeTpl.MatchTimeout()
			opponents := s.pickOpponentsLocked(p, modeTpl.PlayerCount-1, timeout)
			if opponents == nil {
				continue
			}
			s.removeFromPoolLocked(p)
			matchedGroups = append(matchedGroups, &matchGroup{poolKey: poolKey, players: append([]*matchPlayer{p}, opponents...)})
		}
	}
	s.mu.Unlock()

	for _, group := range matchedGroups {
		s.startBattle(group)
	}
}

func (s *MatchService) pickOpponentsLocked(p *matchPlayer, need int, force bool) []*matchPlayer {
	candidates := make([]*matchPlayer, 0, len(s.matchPools[p.poolKey]))
	for _, c := range s.matchPools[p.poolKey] {
		if c.userId != p.userId {
			candidates = append(candidates, c)
		}
	}
	//人数不足（不超时的情况）直接返回nil
	if len(candidates) < need && !force {
		return nil
	}
	//做个简单的按分差升序排序
	slices.SortFunc(candidates, func(a *matchPlayer, b *matchPlayer) int {
		return cmp.Compare(abs(a.matchScore-p.matchScore), abs(b.matchScore-p.matchScore))
	})
	picked := candidates[:min(need, len(candidates))]
	for _, c := range picked {
		s.removeFromPoolLocked(c)
	}
	return picked
}

func (s *MatchService) addToPoolLocked(p *matchPlayer) {
	pool := s.matchPools[p.poolKey]
	if pool == nil {
		pool = make(map[int64]*matchPlayer)
		s.matchPools[p.poolKey] = pool
	}
	pool[p.userId] = p
	s.matchPlayerByUserId[p.userId] = p
}

func (s *MatchService) removeFromPoolLocked(p *matchPlayer) {
	if pool := s.matchPools[p.poolKey]; pool[p.userId] == p {
		delete(pool, p.userId)
		if len(pool) == 0 {
			delete(s.matchPools, p.poolKey)
		}
	}
	if s.matchPlayerByUserId[p.userId] == p {
		delete(s.matchPlayerByUserId, p.userId)
	}
}

func (s *MatchService) startBattle(group *matchGroup) {
	players := make([]*BattlePlayer, 0, len(group.players))
	for i, p := range group.players {
		players = append(players, &BattlePlayer{UserId: p.userId, MatchScore: p.matchScore, Team: i % 2})
	}

	battle, err := s.battleService.Create(group.poolKey.gameMode, group.poolKey.mapId, players)
	if err != nil {
		s.pushMatchFail(group, err)
		return
	}

	ds := battle.Ds
	push := &protocol.MatchSuccessPush{
		BattleId: battle.Id,
		GameMode: battle.GameMode,
		MapId:    battle.MapId,
		DsIP:     ds.IP,
		DsPort:   ds.Port,
		Players:  toPlayerInfos(battle.Players),
	}
	log := btlog.Ins().With("battleId", battle.Id, "dsId", ds.Id)
	// 第一个玩家是最早入池的基准玩家
	log.Info("matchSuccess", "gameMode", battle.GameMode, "mapId", battle.MapId,
		"dsAddr", net.JoinHostPort(ds.IP, strconv.Itoa(ds.Port)), "playerIds", playerIdsOf(battle.Players),
		"waitMs", time.Since(group.players[0].joinTime).Milliseconds())
	userIds := make([]int64, 0, len(group.players))
	for _, p := range group.players {
		userIds = append(userIds, p.userId)
	}
	if err := s.pushService.PushUsers(userIds, protocol.PushMatchSuccess, push); err != nil {
		log.Warn("pushMatchSuccessError", "err", err)
	}
}

// 通知客户端重新发起匹配
func (s *MatchService) pushMatchFail(group *matchGroup, err error) {
	code := protocol.CodeMatchNoDs
	errors.As(err, &code)
	push := &protocol.MatchFailPush{Code: uint32(code)}
	userIds := make([]int64, 0, len(group.players))
	for _, p := range group.players {
		userIds = append(userIds, p.userId)
	}
	if err := s.pushService.PushUsers(userIds, protocol.PushMatchFail, push); err != nil {
		btlog.Ins().Warn("pushMatchFailError", "err", err)
	}
}

func abs(x int) int {
	if x < 0 {
		return -x
	}
	return x
}
