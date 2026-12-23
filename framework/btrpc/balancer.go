package btrpc

import (
	"context"
	"hash/fnv"
	"sort"
	"strconv"
	"sync/atomic"
)

type Node struct {
	NodeId int64  `json:"nodeId"`
	Addr   string `json:"addr"`
}

type Balancer interface {
	Update(nodes []Node)
	Pick(ctx context.Context, excluded map[int64]struct{}) (Node, bool)
	All(ctx context.Context) []Node
	AllowFailover() bool
}

// ==================轮训
type roundRobin struct {
	nodes atomic.Pointer[[]Node]
	next  atomic.Uint64
}

func RoundRobin() Balancer { return &roundRobin{} }

func (b *roundRobin) Update(nodes []Node) {
	b.nodes.Store(&nodes)
}

func (b *roundRobin) Pick(ctx context.Context, excluded map[int64]struct{}) (Node, bool) {
	nodes := b.nodes.Load()
	if nodes == nil || len(*nodes) == 0 {
		return Node{}, false
	}
	n := *nodes
	start := b.next.Add(1) % uint64(len(n))
	for i := range n {
		node := n[(start+uint64(i))%uint64(len(n))]
		if _, exists := excluded[node.NodeId]; !exists {
			return node, true
		}
	}
	return Node{}, false
}

func (b *roundRobin) All(ctx context.Context) []Node {
	load := b.nodes.Load()
	if load == nil {
		return nil
	}
	return *load
}
func (b *roundRobin) AllowFailover() bool {
	return true
}

// ==================一致性hash

const consistentHashReplicas = 128

type hashNode struct {
	hash   uint64
	nodeId int64
}
type hashSnapshot struct {
	nodes []Node
	ring  []hashNode
}
type consistentHash struct {
	snapshot atomic.Pointer[hashSnapshot]
}

func ConsistentHash() Balancer {
	return &consistentHash{}
}

func hashString(value string) uint64 {
	h := fnv.New64()
	h.Write([]byte(value))
	return h.Sum64()
}

func (c *consistentHash) Update(nodes []Node) {
	latest := append([]Node(nil), nodes...)
	ring := make([]hashNode, 0, len(latest)*consistentHashReplicas)
	for _, node := range latest {
		for replica := 0; replica < consistentHashReplicas; replica++ {
			key := strconv.FormatInt(node.NodeId, 10) + "#" + strconv.Itoa(replica)
			ring = append(ring, hashNode{
				hash:   hashString(key),
				nodeId: node.NodeId,
			})
		}
	}
	sort.Slice(ring, func(i, j int) bool {
		if ring[i].hash != ring[j].hash {
			return ring[i].hash < ring[j].hash
		}
		return ring[i].nodeId < ring[j].nodeId
	})
	c.snapshot.Store(&hashSnapshot{
		nodes: latest,
		ring:  ring,
	})
}

func (c *consistentHash) Pick(ctx context.Context, excluded map[int64]struct{}) (Node, bool) {
	snapshot := c.snapshot.Load()
	if snapshot == nil || len(snapshot.nodes) == 0 || len(snapshot.ring) == 0 {
		return Node{}, false
	}
	keyHash := hashString(HashKey(ctx))
	index := sort.Search(len(snapshot.ring), func(i int) bool {
		return snapshot.ring[i].hash >= keyHash
	})
	if index == len(snapshot.ring) {
		index = 0
	}
	nodeId := snapshot.ring[index].nodeId
	if _, exists := excluded[nodeId]; exists {
		return Node{}, false
	}
	for _, node := range snapshot.nodes {
		if node.NodeId == nodeId {
			return node, true
		}
	}
	return Node{}, false
}

func (c *consistentHash) All(ctx context.Context) []Node {
	snapshot := c.snapshot.Load()
	if snapshot == nil {
		return nil
	}
	return append([]Node(nil), snapshot.nodes...)
}

func (c *consistentHash) AllowFailover() bool {
	return false
}
