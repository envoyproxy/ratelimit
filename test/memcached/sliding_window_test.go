package memcached_test

import (
	"context"
	"testing"
	"time"

	"github.com/bradfitz/gomemcache/memcache"
	pb "github.com/envoyproxy/go-control-plane/envoy/service/ratelimit/v3"
	"github.com/golang/mock/gomock"
	stats "github.com/lyft/gostats"
	"github.com/stretchr/testify/assert"

	"github.com/envoyproxy/ratelimit/src/config"
	"github.com/envoyproxy/ratelimit/src/limiter"
	"github.com/envoyproxy/ratelimit/src/memcached"
	"github.com/envoyproxy/ratelimit/test/common"
	mock_memcached "github.com/envoyproxy/ratelimit/test/mocks/memcached"
	mockstats "github.com/envoyproxy/ratelimit/test/mocks/stats"
	mock_utils "github.com/envoyproxy/ratelimit/test/mocks/utils"
)

func TestMemcachedSlidingWindow(t *testing.T) {
	assert := assert.New(t)
	controller := gomock.NewController(t)
	defer controller.Finish()

	timeSource := mock_utils.NewMockTimeSource(controller)
	client := mock_memcached.NewMockClient(controller)
	sm := mockstats.NewMockStatManager(stats.NewStore(stats.NewNullSink(), false))
	cache := memcached.NewRateLimitCacheImpl(client, timeSource, nil, 0, nil, sm, 0.8, "", false, time.Thursday, 0,
		limiter.WithDefaultAlgorithm(config.AlgorithmSlidingWindow))
	request := common.NewRateLimitRequest("domain", [][][2]string{{{"key", "value"}}}, 1)
	limits := []*config.RateLimit{config.NewRateLimit(10, pb.RateLimitResponse_RateLimit_MINUTE, sm.NewStats("key_value"), false, false, false, "", nil, false)}
	keys := []string{"domain_key_value_1200", "domain_key_value_1140"}

	// Half of the previous window's 10 hits are carried: 5 + 3 + 1 leaves 1.
	timeSource.EXPECT().UnixNow().Return(int64(1230)).AnyTimes()
	client.EXPECT().GetMulti(keys).Return(getMultiResult(map[string]int{keys[0]: 3, keys[1]: 10}), nil)
	client.EXPECT().Increment(keys[0], uint64(1)).Return(uint64(4), nil)
	status := cache.DoLimit(context.Background(), request, limits)[0]
	cache.Flush()
	assert.Equal(pb.RateLimitResponse_OK, status.Code)
	assert.Equal(uint32(1), status.LimitRemaining)

	// 5 + 5 + 1 is over the limit. The rejected hit is not counted.
	client.EXPECT().GetMulti(keys).Return(getMultiResult(map[string]int{keys[0]: 5, keys[1]: 10}), nil)
	status = cache.DoLimit(context.Background(), request, limits)[0]
	cache.Flush()
	assert.Equal(pb.RateLimitResponse_OVER_LIMIT, status.Code)
	assert.Equal(int64(1), status.DurationUntilReset.Seconds)
	assert.Equal(uint64(1), limits[0].Stats.OverLimit.Value())

	// A new counter has to stay readable until the end of the next window.
	client.EXPECT().GetMulti(keys).Return(getMultiResult(map[string]int{}), nil)
	client.EXPECT().Increment(keys[0], uint64(1)).Return(uint64(0), memcache.ErrCacheMiss)
	client.EXPECT().Add(&memcache.Item{Key: keys[0], Value: []byte("1"), Expiration: 90}).Return(nil)
	status = cache.DoLimit(context.Background(), request, limits)[0]
	cache.Flush()
	assert.Equal(pb.RateLimitResponse_OK, status.Code)
	assert.Equal(uint32(9), status.LimitRemaining)

	// A fixed window limit reads its own key only, and keeps counting rejected hits.
	limits[0].Algorithm = config.AlgorithmFixedWindow
	client.EXPECT().GetMulti(keys[:1]).Return(getMultiResult(map[string]int{keys[0]: 10}), nil)
	client.EXPECT().Increment(keys[0], uint64(1)).Return(uint64(11), nil)
	status = cache.DoLimit(context.Background(), request, limits)[0]
	cache.Flush()
	assert.Equal(pb.RateLimitResponse_OVER_LIMIT, status.Code)
}

func TestMemcachedSlidingWindowNegativeHits(t *testing.T) {
	assert := assert.New(t)
	controller := gomock.NewController(t)
	defer controller.Finish()

	timeSource := mock_utils.NewMockTimeSource(controller)
	client := mock_memcached.NewMockClient(controller)
	sm := mockstats.NewMockStatManager(stats.NewStore(stats.NewNullSink(), false))
	cache := memcached.NewRateLimitCacheImpl(client, timeSource, nil, 0, nil, sm, 0.8, "", false, time.Thursday, 0)
	request := common.NewRateLimitRequestWithNegativeHits("domain", [][][2]string{{{"key", "value"}}}, []uint64{2}, []bool{true})
	limits := []*config.RateLimit{config.NewRateLimit(10, pb.RateLimitResponse_RateLimit_MINUTE, sm.NewStats("key_value"), false, false, false, "", nil, false)}
	limits[0].Algorithm = config.AlgorithmSlidingWindow
	keys := []string{"domain_key_value_1200", "domain_key_value_1140"}

	// 5 carried + 5 - 2 leaves 2.
	timeSource.EXPECT().UnixNow().Return(int64(1230)).AnyTimes()
	client.EXPECT().GetMulti(keys).Return(getMultiResult(map[string]int{keys[0]: 5, keys[1]: 10}), nil)
	client.EXPECT().Decrement(keys[0], uint64(2)).Return(uint64(3), nil)
	status := cache.DoLimit(context.Background(), request, limits)[0]
	cache.Flush()
	assert.Equal(pb.RateLimitResponse_OK, status.Code)
	assert.Equal(uint32(2), status.LimitRemaining)
}

func TestMemcachedSlidingWindowQuotaModes(t *testing.T) {
	assert := assert.New(t)
	controller := gomock.NewController(t)
	defer controller.Finish()

	timeSource := mock_utils.NewMockTimeSource(controller)
	client := mock_memcached.NewMockClient(controller)
	sm := mockstats.NewMockStatManager(stats.NewStore(stats.NewNullSink(), false))
	cache := memcached.NewRateLimitCacheImpl(client, timeSource, nil, 0, nil, sm, 0.8, "", false, time.Thursday, 0)
	request := common.NewRateLimitRequest("domain", [][][2]string{{{"key", "value"}}}, 3)
	limits := []*config.RateLimit{config.NewRateLimit(10, pb.RateLimitResponse_RateLimit_MINUTE, sm.NewStats("key_value"), false, false, false, "", nil, false)}
	limits[0].Algorithm = config.AlgorithmSlidingWindow
	keys := []string{"domain_key_value_1200", "domain_key_value_1140"}
	timeSource.EXPECT().UnixNow().Return(int64(1230)).AnyTimes()

	// CHECK counts the 5 carried hits and changes nothing: 5 + 3 leaves 2, 3 do not fit.
	request.QuotaMode = pb.QuotaMode_CHECK
	client.EXPECT().GetMulti(keys).Return(getMultiResult(map[string]int{keys[0]: 3, keys[1]: 10}), nil)
	status := cache.DoLimit(context.Background(), request, limits)[0]
	cache.Flush()
	assert.Equal(pb.RateLimitResponse_OVER_LIMIT, status.Code)
	assert.Equal(uint32(2), status.LimitRemaining)

	// CONSUME counts its hits even over the limit.
	request.QuotaMode = pb.QuotaMode_CONSUME
	client.EXPECT().GetMulti(keys).Return(getMultiResult(map[string]int{keys[0]: 3, keys[1]: 10}), nil)
	client.EXPECT().Increment(keys[0], uint64(3)).Return(uint64(6), nil)
	status = cache.DoLimit(context.Background(), request, limits)[0]
	cache.Flush()
	assert.Equal(pb.RateLimitResponse_OVER_LIMIT, status.Code)
}
