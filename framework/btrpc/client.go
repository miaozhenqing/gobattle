package btrpc

import (
	"context"
	"gobattle/framework/btlog"
	"gobattle/framework/btnet"
	"gobattle/framework/btrouter"
	"gobattle/framework/bttrace"
	"net"
	"sync"
	"sync/atomic"
	"time"
)

const clientReadBufSize = 64 * 1024

// 单个远端节点的 TCP 连接管理器
type Client struct {
	node    Node
	conn    net.Conn
	decoder *btnet.FrameDecoder
	codec   btrouter.Codec
	onPush  func(p *Packet)

	seq     atomic.Uint32
	writeMu sync.Mutex

	mu      sync.Mutex
	pending map[uint32]chan *Packet

	closeOnce sync.Once
	done      chan struct{}
}

// 建立连接，开启数据监听
func dialNodeClient(node Node, maxFrameSize int, codec btrouter.Codec, onPush func(*Packet)) (*Client, error) {
	conn, err := net.DialTimeout("tcp", node.Addr, 3*time.Second)
	if err != nil {
		return nil, err
	}
	c := &Client{
		node:    node,
		conn:    conn,
		codec:   codec,
		onPush:  onPush,
		decoder: btnet.NewFrameDecoder(maxFrameSize, clientReadBufSize),
		pending: make(map[uint32]chan *Packet),
		done:    make(chan struct{}),
	}
	go c.readPackets()
	return c, nil
}

func (c *Client) Invoke(ctx context.Context, method string, payload []byte) ([]byte, error) {
	return c.sendRequestAndWait(ctx, method, payload)
}

func (c *Client) Codec() btrouter.Codec { return c.codec }

// 发送请求，等待响应
func (c *Client) sendRequestAndWait(ctx context.Context, method string, payload []byte) ([]byte, error) {
	resp, err := c.roundTrip(ctx, method, payload)
	if err != nil {
		return nil, err
	}
	return respResult(resp)
}

func respResult(resp *Packet) ([]byte, error) {
	if code := btrouter.Code(resp.Code); code != btrouter.CodeOK {
		return resp.Payload, code
	}
	return resp.Payload, nil
}

func (c *Client) roundTrip(ctx context.Context, method string, payload []byte) (*Packet, error) {
	seq := c.nextRequestSeq()
	ch := make(chan *Packet, 1)
	c.mu.Lock()
	c.pending[seq] = ch
	c.mu.Unlock()

	defer func() {
		c.mu.Lock()
		delete(c.pending, seq)
		c.mu.Unlock()
	}()

	m := GetRequestMeta(ctx)
	traceId := bttrace.Id(ctx)
	if traceId == 0 {
		traceId = bttrace.New()
		ctx = bttrace.With(ctx, traceId)
	}
	p := &Packet{
		Type:    btnet.MessageRequest,
		Seq:     seq,
		Method:  method,
		UserId:  m.UserId,
		TraceId: traceId,
		Payload: payload,
	}
	startAt := time.Now()
	//向对端写数据
	if err := c.writePacket(p); err != nil {
		btlog.Ctx(ctx).Error("rpcClientWriteError", "nodeId", c.node.NodeId, "addr", c.node.Addr, "rpcMethod", method, "seq", seq,
			"userId", m.UserId, "err", err)
		return nil, btrouter.CodeUnavailable
	}

	select {
	//阻塞等待对端回包（readPackets）
	case resp := <-ch:
		btlog.Ctx(ctx).Debug("rpcCall", "nodeId", c.node.NodeId, "rpcMethod", method, "seq", seq, "userId", m.UserId,
			"code", resp.Code, "req", string(payload), "resp", string(resp.Payload), "durationMs", time.Since(startAt).Milliseconds())
		return resp, nil
	case <-ctx.Done():
		btlog.Ctx(ctx).Warn("rpcCallCtxDone", "nodeId", c.node.NodeId, "addr", c.node.Addr, "rpcMethod", method, "seq", seq,
			"userId", m.UserId, "err", ctx.Err(), "durationMs", time.Since(startAt).Milliseconds())
		return nil, btrouter.CodeDeadlineExceeded
	case <-c.done:
		btlog.Ctx(ctx).Warn("rpcCallClientClosed", "nodeId", c.node.NodeId, "addr", c.node.Addr, "rpcMethod", method, "seq", seq,
			"userId", m.UserId, "durationMs", time.Since(startAt).Milliseconds())
		return nil, btrouter.CodeUnavailable
	}
}

func (c *Client) nextRequestSeq() uint32 {
	for {
		if add := c.seq.Add(1); add != 0 {
			return add
		}
	}
}

func (c *Client) writePacket(p *Packet) error {
	select {
	case <-c.Done():
		return btrouter.CodeUnavailable
	default:
	}
	data := encodePacket(p)
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	_, err := c.conn.Write(data)
	return err
}

// 从网络中读取数据，解包，交付给业务入口
func (c *Client) readPackets() {
	defer c.Close()
	buf := make([]byte, clientReadBufSize)
	for {
		n, err := c.conn.Read(buf)
		if err != nil {
			select {
			case <-c.done:
				btlog.Ins().Info("rpcClientClosed", "nodeId", c.node.NodeId, "addr", c.node.Addr)
			default:
				btlog.Ins().Error("rpcClientReadError", "nodeId", c.node.NodeId, "addr", c.node.Addr, "err", err)
			}
			return
		}
		frames, err := c.decoder.Decode(buf[:n])
		if err != nil {
			btlog.Ins().Error("rpcClientDecodeError", "nodeId", c.node.NodeId, "addr", c.node.Addr, "err", err)
			return
		}
		for _, frame := range frames {
			p, err := decodePacket(frame.Body)
			if err != nil {
				btlog.Ins().Error("rpcClientPacketDecodeError", "nodeId", c.node.NodeId, "addr", c.node.Addr, "err", err)
				return
			}
			c.handleResponseOrPush(p)
		}
	}
}

func (c *Client) handleResponseOrPush(p *Packet) {
	switch p.Type {
	case btnet.MessageResponse:
		c.mu.Lock()
		ch := c.pending[p.Seq]
		c.mu.Unlock()
		if ch != nil {
			ch <- p
		} else {
			btlog.Ins().Warn("rpcClientLateResponse", "traceId", bttrace.Hex(p.TraceId), "nodeId", c.node.NodeId, "seq", p.Seq, "code", p.Code)
		}
	case btnet.MessagePush:
		btlog.Ins().Debug("rpcClientPushRecv", "nodeId", c.node.NodeId, "userId", p.UserId, "msgId", p.MsgId, "payload", string(p.Payload))
		if c.onPush != nil {
			c.onPush(p)
		}
	}
}

func (c *Client) Close() error {
	err := c.conn.Close()
	c.markClosed()
	return err
}

func (c *Client) markClosed() {
	c.closeOnce.Do(func() {
		close(c.done)
	})
}

func (c *Client) Done() <-chan struct{} {
	return c.done
}
