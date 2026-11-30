package redis_test

import (
	"context"
	"math/rand"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/coocood/freecache"
	pb "github.com/envoyproxy/go-control-plane/envoy/service/ratelimit/v3"
	gostats "github.com/lyft/gostats"
	"github.com/stretchr/testify/assert"

	"github.com/envoyproxy/ratelimit/src/config"
	"github.com/envoyproxy/ratelimit/src/limiter"
	"github.com/envoyproxy/ratelimit/src/redis"
	"github.com/envoyproxy/ratelimit/test/common"
	"github.com/envoyproxy/ratelimit/test/mocks/stats"
)

type fakeTimeSource struct{ now int64 }

func (this *fakeTimeSource) UnixNow() int64 { return this.now }

// slidingWindowTest runs a cache against a real Redis protocol server, with a
// clock the test controls. Windows of a MINUTE limit start at multiples of 60.
type slidingWindowTest struct {
	t          *testing.T
	srv        *miniredis.Miniredis
	timeSource *fakeTimeSource
	cache      limiter.RateLimitCache
	limit      *config.RateLimit
}

func newSlidingWindowTest(t *testing.T, localCache *freecache.Cache, stopCacheKeyIncrementWhenOverlimit bool, opts ...limiter.Option) *slidingWindowTest {
	srv := mustNewRedisServer()
	t.Cleanup(srv.Close)
	statsStore := gostats.NewStore(gostats.NewNullSink(), false)
	sm := stats.NewMockStatManager(statsStore)
	client := redis.NewClientImpl(context.Background(), statsStore, false, "", "tcp", "single", srv.Addr(), 1, 0, 0, nil, false, nil, 10*time.Second, "", "", time.Second, 30*time.Second, 0, false)
	t.Cleanup(func() { client.Close() })
	timeSource := &fakeTimeSource{now: 1200}
	limit := config.NewRateLimit(10, pb.RateLimitResponse_RateLimit_MINUTE, sm.NewStats("key_value"), false, false, false, "", nil, false)
	limit.Algorithm = config.AlgorithmSlidingWindow
	return &slidingWindowTest{
		t: t, srv: srv, timeSource: timeSource, limit: limit,
		cache: redis.NewFixedRateLimitCacheImpl(client, nil, timeSource, rand.New(rand.NewSource(1)), 0, localCache, 0.8, "", sm,
			stopCacheKeyIncrementWhenOverlimit, false, time.Thursday, 0, opts...),
	}
}

func (this *slidingWindowTest) hit(hitsAddend uint32) *pb.RateLimitResponse_DescriptorStatus {
	request := common.NewRateLimitRequest("domain", [][][2]string{{{"key", "value"}}}, hitsAddend)
	return this.cache.DoLimit(context.Background(), request, []*config.RateLimit{this.limit})[0]
}

// admitted sends n single hits and returns how many were let through.
func (this *slidingWindowTest) admitted(n int) int {
	admitted := 0
	for i := 0; i < n; i++ {
		if this.hit(1).Code == pb.RateLimitResponse_OK {
			admitted++
		}
	}
	return admitted
}

func (this *slidingWindowTest) counter(key string) string {
	if !this.srv.Exists(key) {
		return ""
	}
	value, err := this.srv.Get(key)
	assert.NoError(this.t, err)
	return value
}

func TestSlidingWindowPreventsBoundaryBurst(t *testing.T) {
	assert := assert.New(t)
	test := newSlidingWindowTest(t, nil, false)

	// The whole limit is used in the last second of a window.
	test.timeSource.now = 1259
	assert.Equal(10, test.admitted(15))

	// A fixed window would let 10 more through a second later.
	test.timeSource.now = 1260
	assert.Equal(0, test.admitted(5))

	// Room frees up as the previous window slides out.
	test.timeSource.now = 1290
	assert.Equal(5, test.admitted(15))
	test.timeSource.now = 1319
	assert.Equal(5, test.admitted(15))

	// The same holds across the next boundary.
	test.timeSource.now = 1320
	assert.Equal(0, test.admitted(5))
	test.timeSource.now = 1350
	assert.Equal(5, test.admitted(15))

	// Windows before the previous one do not count.
	test.timeSource.now = 1440
	assert.Equal(10, test.admitted(15))
}

func TestSlidingWindowFixedWindowLimitIsUnchanged(t *testing.T) {
	assert := assert.New(t)
	test := newSlidingWindowTest(t, nil, false)
	test.limit.Algorithm = config.AlgorithmFixedWindow

	test.timeSource.now = 1259
	assert.Equal(10, test.admitted(15))
	// Rejected hits are counted and the key expires with its window, as before.
	assert.Equal("15", test.counter("domain_key_value_1200"))
	assert.Equal(60*time.Second, test.srv.TTL("domain_key_value_1200"))

	test.timeSource.now = 1260
	assert.Equal(10, test.admitted(15))
}

func TestSlidingWindowDefaultAlgorithm(t *testing.T) {
	assert := assert.New(t)
	test := newSlidingWindowTest(t, nil, false, limiter.WithDefaultAlgorithm(config.AlgorithmSlidingWindow))
	test.limit.Algorithm = config.AlgorithmDefault

	test.timeSource.now = 1259
	assert.Equal(10, test.admitted(15))
	test.timeSource.now = 1260
	assert.Equal(0, test.admitted(5))

	// SECOND limits keep a fixed window.
	test.limit.Limit.Unit = pb.RateLimitResponse_RateLimit_SECOND
	test.timeSource.now = 1300
	assert.Equal(10, test.admitted(15))
	test.timeSource.now = 1301
	assert.Equal(10, test.admitted(15))
}

func TestSlidingWindowRejectedHitsAreNotCounted(t *testing.T) {
	assert := assert.New(t)
	test := newSlidingWindowTest(t, nil, false)

	test.timeSource.now = 1230
	assert.Equal(10, test.admitted(100))
	assert.Equal("10", test.counter("domain_key_value_1200"))
	// The key has to stay readable until the end of the next window.
	assert.Equal(90*time.Second, test.srv.TTL("domain_key_value_1200"))

	// A client that never stops is let through at the rate of the limit, not starved.
	admitted := 0
	for test.timeSource.now = 1260; test.timeSource.now < 1320; test.timeSource.now++ {
		admitted += test.admitted(3)
	}
	assert.Equal(10, admitted)
	assert.Equal("10", test.counter("domain_key_value_1260"))

	// A rejected hit with a larger addend is taken back in full.
	test.timeSource.now = 1350
	assert.Equal(pb.RateLimitResponse_OVER_LIMIT, test.hit(6).Code)
	assert.Equal("0", test.counter("domain_key_value_1320"))
	assert.Equal(pb.RateLimitResponse_OK, test.hit(5).Code)
	assert.Equal("5", test.counter("domain_key_value_1320"))
}

func TestSlidingWindowResponse(t *testing.T) {
	assert := assert.New(t)
	test := newSlidingWindowTest(t, nil, false)
	test.srv.Set("domain_key_value_1140", "10")

	// Half of the previous window's 10 hits are carried.
	test.timeSource.now = 1230
	status := test.hit(3)
	assert.Equal(pb.RateLimitResponse_OK, status.Code)
	assert.Equal(uint32(2), status.LimitRemaining)
	assert.Equal(int64(30), status.DurationUntilReset.Seconds)
	assert.Equal(uint64(3), test.limit.Stats.WithinLimit.Value())
	assert.Equal(uint64(0), test.limit.Stats.NearLimit.Value())

	status = test.hit(2)
	assert.Equal(pb.RateLimitResponse_OK, status.Code)
	assert.Equal(uint32(0), status.LimitRemaining)
	assert.Equal(uint64(2), test.limit.Stats.NearLimit.Value())

	// Over the limit until one more of the carried hits has slid out.
	status = test.hit(1)
	assert.Equal(pb.RateLimitResponse_OVER_LIMIT, status.Code)
	assert.Equal(uint32(0), status.LimitRemaining)
	assert.Equal(int64(1), status.DurationUntilReset.Seconds)
	assert.Equal(uint64(1), test.limit.Stats.OverLimit.Value())

	test.timeSource.now = 1231
	assert.Equal(pb.RateLimitResponse_OK, test.hit(1).Code)
	status = test.hit(1)
	assert.Equal(pb.RateLimitResponse_OVER_LIMIT, status.Code)
	assert.Equal(int64(6), status.DurationUntilReset.Seconds)

	test.timeSource.now = 1236
	assert.Equal(pb.RateLimitResponse_OVER_LIMIT, test.hit(1).Code)
	test.timeSource.now = 1237
	assert.Equal(pb.RateLimitResponse_OK, test.hit(1).Code)
}

func TestSlidingWindowLocalCache(t *testing.T) {
	assert := assert.New(t)
	localCache := freecache.NewCache(100)
	test := newSlidingWindowTest(t, localCache, false)
	test.srv.Set("domain_key_value_1140", "10")
	test.srv.Set("domain_key_value_1200", "7")

	test.timeSource.now = 1230
	status := test.hit(1)
	assert.Equal(pb.RateLimitResponse_OVER_LIMIT, status.Code)
	assert.Equal(int64(13), status.DurationUntilReset.Seconds)

	// The key is over the limit in the local cache only until the limit has room again.
	ttl, err := localCache.TTL([]byte("domain_key_value_1200"))
	assert.NoError(err)
	assert.Equal(uint32(13), ttl)

	// While it is, Redis is not asked.
	test.srv.Set("domain_key_value_1140", "0")
	status = test.hit(1)
	assert.Equal(pb.RateLimitResponse_OVER_LIMIT, status.Code)
	assert.Equal(int64(13), status.DurationUntilReset.Seconds)
	assert.Equal(uint64(1), test.limit.Stats.OverLimitWithLocalCache.Value())
	assert.Equal("7", test.counter("domain_key_value_1200"))
}

func TestSlidingWindowShadowMode(t *testing.T) {
	assert := assert.New(t)
	test := newSlidingWindowTest(t, nil, false)
	test.limit.ShadowMode = true
	test.srv.Set("domain_key_value_1140", "10")

	// Shadow mode lets the hit through, and counts it as enforcement would have.
	test.timeSource.now = 1200
	assert.Equal(pb.RateLimitResponse_OK, test.hit(1).Code)
	assert.Equal(uint64(1), test.limit.Stats.ShadowMode.Value())
	assert.Equal("0", test.counter("domain_key_value_1200"))
}

func TestSlidingWindowNegativeHits(t *testing.T) {
	assert := assert.New(t)
	test := newSlidingWindowTest(t, nil, false)
	test.srv.Set("domain_key_value_1140", "10")
	test.srv.Set("domain_key_value_1200", "5")

	// 5 carried + 5 - 2 leaves 2.
	test.timeSource.now = 1230
	request := common.NewRateLimitRequestWithNegativeHits("domain", [][][2]string{{{"key", "value"}}}, []uint64{2}, []bool{true})
	status := test.cache.DoLimit(context.Background(), request, []*config.RateLimit{test.limit})[0]
	assert.Equal(pb.RateLimitResponse_OK, status.Code)
	assert.Equal(uint32(2), status.LimitRemaining)
	assert.Equal("3", test.counter("domain_key_value_1200"))
	assert.Equal(90*time.Second, test.srv.TTL("domain_key_value_1200"))
}

func TestSlidingWindowStopCacheKeyIncrementWhenOverlimit(t *testing.T) {
	assert := assert.New(t)
	test := newSlidingWindowTest(t, nil, true)
	other := config.NewRateLimit(100, pb.RateLimitResponse_RateLimit_MINUTE, test.limit.Stats, false, false, false, "", nil, false)
	other.Algorithm = config.AlgorithmSlidingWindow
	test.srv.Set("domain_key_value_1140", "10")
	test.srv.Set("domain_key_value_1200", "5")

	// The carried hits put the first limit over, so the other limit is not charged.
	test.timeSource.now = 1230
	request := common.NewRateLimitRequest("domain", [][][2]string{{{"key", "value"}}, {{"other", "value"}}}, 1)
	statuses := test.cache.DoLimit(context.Background(), request, []*config.RateLimit{test.limit, other})
	assert.Equal(pb.RateLimitResponse_OVER_LIMIT, statuses[0].Code)
	assert.Equal(pb.RateLimitResponse_OK, statuses[1].Code)
	assert.Equal("5", test.counter("domain_key_value_1200"))
	assert.Equal("0", test.counter("domain_other_value_1200"))

	// With room for both, both are charged.
	test.timeSource.now = 1250
	statuses = test.cache.DoLimit(context.Background(), request, []*config.RateLimit{test.limit, other})
	assert.Equal(pb.RateLimitResponse_OK, statuses[0].Code)
	assert.Equal(pb.RateLimitResponse_OK, statuses[1].Code)
	assert.Equal("6", test.counter("domain_key_value_1200"))
	assert.Equal("1", test.counter("domain_other_value_1200"))
}
