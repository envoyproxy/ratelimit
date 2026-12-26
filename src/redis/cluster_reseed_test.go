package redis

import (
	"context"
	"errors"
	"io"
	"net"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mediocregopher/radix/v4"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type fakeSyncClient struct {
	id      int
	syncErr atomic.Pointer[error]
	syncs   atomic.Int32
	closed  atomic.Bool
}

func (f *fakeSyncClient) Do(context.Context, radix.Action) error { return nil }

func (f *fakeSyncClient) Close() error {
	f.closed.Store(true)
	return nil
}

func (f *fakeSyncClient) Sync(context.Context) error {
	f.syncs.Add(1)
	if err := f.syncErr.Load(); err != nil {
		return *err
	}
	return nil
}

func (f *fakeSyncClient) failSyncs(err error) { f.syncErr.Store(&err) }

func TestReseedingClusterKeepsClusterWhileSyncsSucceed(t *testing.T) {
	initial := &fakeSyncClient{}
	var reseeds atomic.Int32
	r := newReseedingCluster(initial, func(context.Context) (syncClient, error) {
		reseeds.Add(1)
		return &fakeSyncClient{}, nil
	}, 5*time.Millisecond, time.Second, 2, "test")

	require.Eventually(t, func() bool { return initial.syncs.Load() >= 5 }, time.Second, time.Millisecond)
	assert.Zero(t, reseeds.Load())
	assert.Same(t, initial, r.client())

	require.NoError(t, r.Close())
	assert.True(t, initial.closed.Load())
}

func TestReseedingClusterReseedsAfterConsecutiveFailures(t *testing.T) {
	initial := &fakeSyncClient{id: 0}
	initial.failSyncs(errors.New("dial tcp: no route to host"))

	var mu sync.Mutex
	var created []*fakeSyncClient
	r := newReseedingCluster(initial, func(context.Context) (syncClient, error) {
		mu.Lock()
		defer mu.Unlock()
		c := &fakeSyncClient{id: len(created) + 1}
		created = append(created, c)
		return c, nil
	}, 5*time.Millisecond, time.Second, 3, "test")

	require.Eventually(t, func() bool { return r.client() != syncClient(initial) }, time.Second, time.Millisecond)
	assert.GreaterOrEqual(t, initial.syncs.Load(), int32(3), "re-seeded before 3 failed syncs")
	// The replaced cluster is closed one interval later.
	require.Eventually(t, initial.closed.Load, time.Second, time.Millisecond)

	next := r.client().(*fakeSyncClient)
	require.Eventually(t, func() bool { return next.syncs.Load() >= 3 }, time.Second, time.Millisecond)
	mu.Lock()
	assert.Len(t, created, 1, "re-seeded although the new cluster syncs fine")
	mu.Unlock()

	require.NoError(t, r.Close())
	assert.True(t, next.closed.Load())
}

func TestReseedingClusterKeepsClusterWhenReseedFails(t *testing.T) {
	initial := &fakeSyncClient{}
	initial.failSyncs(errors.New("i/o timeout"))
	var attempts atomic.Int32
	r := newReseedingCluster(initial, func(context.Context) (syncClient, error) {
		attempts.Add(1)
		return nil, errors.New("could not connect to any redis instances")
	}, 5*time.Millisecond, time.Second, 2, "test")

	// Retries on every failed sync once over the threshold.
	require.Eventually(t, func() bool { return attempts.Load() >= 3 }, time.Second, time.Millisecond)
	assert.Same(t, initial, r.client())
	assert.False(t, initial.closed.Load())

	require.NoError(t, r.Close())
	assert.True(t, initial.closed.Load())
}

func TestReseedingClusterCloseStopsSyncing(t *testing.T) {
	initial := &fakeSyncClient{}
	r := newReseedingCluster(initial, nil, time.Millisecond, time.Second, 1, "test")
	require.Eventually(t, func() bool { return initial.syncs.Load() >= 1 }, time.Second, time.Millisecond)
	require.NoError(t, r.Close())
	n := initial.syncs.Load()
	time.Sleep(20 * time.Millisecond)
	assert.Equal(t, n, initial.syncs.Load())
}

// tcpForwarder forwards connections to a backend that can be switched, like a
// Kubernetes Service whose Pods were replaced.
type tcpForwarder struct {
	ln      net.Listener
	backend atomic.Pointer[string]
}

func newTCPForwarder(t *testing.T, backend string) *tcpForwarder {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	f := &tcpForwarder{ln: ln}
	f.setBackend(backend)
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go f.forward(c)
		}
	}()
	t.Cleanup(func() { ln.Close() })
	return f
}

func (f *tcpForwarder) addr() string { return f.ln.Addr().String() }

func (f *tcpForwarder) setBackend(addr string) { f.backend.Store(&addr) }

func (f *tcpForwarder) forward(c net.Conn) {
	defer c.Close()
	b, err := net.Dial("tcp", *f.backend.Load())
	if err != nil {
		return
	}
	defer b.Close()
	go io.Copy(b, c)
	io.Copy(c, b)
}

// Every node of the cluster is replaced at once by nodes with new addresses,
// while the seed address now leads to the new nodes.
func TestClusterClientRecoversWhenAllNodesAreReplaced(t *testing.T) {
	oldNode := newFakeRedis(t, nil)
	seed := newTCPForwarder(t, oldNode.addr())
	c := newFakeRedisClusterClient(t, seed.addr(), 1, clientOptions{
		ioTimeout:                  200 * time.Millisecond,
		clusterReseedAfterFailures: 2,
		clusterSyncInterval:        50 * time.Millisecond,
	})

	rcvs := make([]uint64, 2)
	require.NoError(t, c.PipeDo(context.Background(), multiKeyPipeline(c, rcvs)))

	newNode := newFakeRedis(t, nil)
	seed.setBackend(newNode.addr())
	oldNode.close()

	require.Eventually(t, func() bool {
		ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
		defer cancel()
		return c.PipeDo(ctx, multiKeyPipeline(c, rcvs)) == nil
	}, 10*time.Second, 50*time.Millisecond)
}

// Without re-seeding the client stays stuck on the old node, as radix forgets
// the seed address.
func TestClusterClientWithoutReseedStaysOnReplacedNodes(t *testing.T) {
	oldNode := newFakeRedis(t, nil)
	seed := newTCPForwarder(t, oldNode.addr())
	c := newFakeRedisClusterClient(t, seed.addr(), 1, clientOptions{ioTimeout: 200 * time.Millisecond})

	rcvs := make([]uint64, 2)
	require.NoError(t, c.PipeDo(context.Background(), multiKeyPipeline(c, rcvs)))

	newNode := newFakeRedis(t, nil)
	seed.setBackend(newNode.addr())
	oldNode.close()

	time.Sleep(time.Second)
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	assert.Error(t, c.PipeDo(ctx, multiKeyPipeline(c, rcvs)))
}
