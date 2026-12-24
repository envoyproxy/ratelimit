// Adapted from test/redis/cache_impl_test.go, with most test cases being the same
// basic idea. TestMemcacheAdd() is unique to the memcache tests, since redis can create a new key
// simply by incrementing it but memcached cannot. In memcache new keys need to be explicitly
// added.
package memcached_test

import (
	"context"
	"math/rand"
	"strconv"
	"testing"
	"time"

	mockstats "github.com/envoyproxy/ratelimit/test/mocks/stats"

	"github.com/bradfitz/gomemcache/memcache"
	"github.com/coocood/freecache"

	pb "github.com/envoyproxy/go-control-plane/envoy/service/ratelimit/v3"
	stats "github.com/lyft/gostats"

	"github.com/envoyproxy/ratelimit/src/config"
	"github.com/envoyproxy/ratelimit/src/limiter"
	"github.com/envoyproxy/ratelimit/src/memcached"
	"github.com/envoyproxy/ratelimit/src/settings"
	"github.com/envoyproxy/ratelimit/src/trace"
	"github.com/envoyproxy/ratelimit/src/utils"

	"github.com/golang/mock/gomock"
	"github.com/stretchr/testify/assert"

	"github.com/envoyproxy/ratelimit/test/common"
	mock_memcached "github.com/envoyproxy/ratelimit/test/mocks/memcached"
	mock_utils "github.com/envoyproxy/ratelimit/test/mocks/utils"
)

var testSpanExporter = trace.GetTestSpanExporter()

func TestMemcached(t *testing.T) {
	assert := assert.New(t)
	controller := gomock.NewController(t)
	defer controller.Finish()

	timeSource := mock_utils.NewMockTimeSource(controller)
	client := mock_memcached.NewMockClient(controller)
	statsStore := stats.NewStore(stats.NewNullSink(), false)
	sm := mockstats.NewMockStatManager(statsStore)
	cache := memcached.NewRateLimitCacheImpl(client, timeSource, nil, 0, nil, sm, 0.8, "", false, time.Thursday, 0)

	timeSource.EXPECT().UnixNow().Return(int64(1234)).MaxTimes(3)
	client.EXPECT().GetMulti([]string{"domain_key_value_1234"}).Return(
		getMultiResult(map[string]int{"domain_key_value_1234": 4}), nil,
	)
	client.EXPECT().Increment("domain_key_value_1234", uint64(1)).Return(uint64(5), nil)

	request := common.NewRateLimitRequest("domain", [][][2]string{{{"key", "value"}}}, 1)
	limits := []*config.RateLimit{config.NewRateLimit(10, pb.RateLimitResponse_RateLimit_SECOND, sm.NewStats("key_value"), false, false, false, "", nil, false)}

	assert.Equal(
		[]*pb.RateLimitResponse_DescriptorStatus{{Code: pb.RateLimitResponse_OK, CurrentLimit: limits[0].Limit, LimitRemaining: 5, DurationUntilReset: utils.CalculateReset(&limits[0].Limit.Unit, timeSource, false, time.Thursday, 0)}},
		cache.DoLimit(context.Background(), request, limits),
	)
	assert.Equal(uint64(1), limits[0].Stats.TotalHits.Value())
	assert.Equal(uint64(0), limits[0].Stats.OverLimit.Value())
	assert.Equal(uint64(0), limits[0].Stats.NearLimit.Value())
	assert.Equal(uint64(1), limits[0].Stats.WithinLimit.Value())

	timeSource.EXPECT().UnixNow().Return(int64(1234)).MaxTimes(3)
	client.EXPECT().GetMulti([]string{"domain_key2_value2_subkey2_subvalue2_1200"}).Return(
		getMultiResult(map[string]int{"domain_key2_value2_subkey2_subvalue2_1200": 10}), nil,
	)
	client.EXPECT().Increment("domain_key2_value2_subkey2_subvalue2_1200", uint64(1)).Return(uint64(11), nil)

	request = common.NewRateLimitRequest(
		"domain",
		[][][2]string{
			{{"key2", "value2"}},
			{{"key2", "value2"}, {"subkey2", "subvalue2"}},
		}, 1,
	)
	limits = []*config.RateLimit{
		nil,
		config.NewRateLimit(10, pb.RateLimitResponse_RateLimit_MINUTE, sm.NewStats("key2_value2_subkey2_subvalue2"), false, false, false, "", nil, false),
	}
	assert.Equal(
		[]*pb.RateLimitResponse_DescriptorStatus{
			{Code: pb.RateLimitResponse_OK, CurrentLimit: nil, LimitRemaining: 0},
			{Code: pb.RateLimitResponse_OVER_LIMIT, CurrentLimit: limits[1].Limit, LimitRemaining: 0, DurationUntilReset: utils.CalculateReset(&limits[1].Limit.Unit, timeSource, false, time.Thursday, 0)},
		},
		cache.DoLimit(context.Background(), request, limits),
	)
	assert.Equal(uint64(1), limits[1].Stats.TotalHits.Value())
	assert.Equal(uint64(1), limits[1].Stats.OverLimit.Value())
	assert.Equal(uint64(0), limits[1].Stats.NearLimit.Value())
	assert.Equal(uint64(0), limits[1].Stats.WithinLimit.Value())

	timeSource.EXPECT().UnixNow().Return(int64(1000000)).MaxTimes(5)
	client.EXPECT().GetMulti([]string{
		"domain_key3_value3_997200",
		"domain_key3_value3_subkey3_subvalue3_950400",
	}).Return(
		getMultiResult(map[string]int{
			"domain_key3_value3_997200":                   10,
			"domain_key3_value3_subkey3_subvalue3_950400": 12,
		}),
		nil,
	)
	client.EXPECT().Increment("domain_key3_value3_997200", uint64(1)).Return(uint64(11), nil)
	client.EXPECT().Increment("domain_key3_value3_subkey3_subvalue3_950400", uint64(2)).Return(uint64(13), nil)

	request = common.NewRateLimitRequestWithPerDescriptorHitsAddend(
		"domain",
		[][][2]string{
			{{"key3", "value3"}},
			{{"key3", "value3"}, {"subkey3", "subvalue3"}},
		}, []uint64{1, 2},
	)
	limits = []*config.RateLimit{
		config.NewRateLimit(10, pb.RateLimitResponse_RateLimit_HOUR, sm.NewStats("key3_value3"), false, false, false, "", nil, false),
		config.NewRateLimit(10, pb.RateLimitResponse_RateLimit_DAY, sm.NewStats("key3_value3_subkey3_subvalue3"), false, false, false, "", nil, false),
	}
	assert.Equal(
		[]*pb.RateLimitResponse_DescriptorStatus{
			{Code: pb.RateLimitResponse_OVER_LIMIT, CurrentLimit: limits[0].Limit, LimitRemaining: 0, DurationUntilReset: utils.CalculateReset(&limits[0].Limit.Unit, timeSource, false, time.Thursday, 0)},
			{Code: pb.RateLimitResponse_OVER_LIMIT, CurrentLimit: limits[1].Limit, LimitRemaining: 0, DurationUntilReset: utils.CalculateReset(&limits[1].Limit.Unit, timeSource, false, time.Thursday, 0)},
		},
		cache.DoLimit(context.Background(), request, limits),
	)
	assert.Equal(uint64(1), limits[0].Stats.TotalHits.Value())
	assert.Equal(uint64(1), limits[0].Stats.OverLimit.Value())
	assert.Equal(uint64(0), limits[0].Stats.NearLimit.Value())
	assert.Equal(uint64(0), limits[0].Stats.WithinLimit.Value())
	assert.Equal(uint64(2), limits[1].Stats.TotalHits.Value())
	assert.Equal(uint64(2), limits[1].Stats.OverLimit.Value())
	assert.Equal(uint64(0), limits[1].Stats.NearLimit.Value())
	assert.Equal(uint64(0), limits[1].Stats.WithinLimit.Value())

	cache.Flush()
}

func TestMemcachedGetError(t *testing.T) {
	assert := assert.New(t)
	controller := gomock.NewController(t)
	defer controller.Finish()

	timeSource := mock_utils.NewMockTimeSource(controller)
	client := mock_memcached.NewMockClient(controller)
	statsStore := stats.NewStore(stats.NewNullSink(), false)
	sm := mockstats.NewMockStatManager(statsStore)
	cache := memcached.NewRateLimitCacheImpl(client, timeSource, nil, 0, nil, sm, 0.8, "", false, time.Thursday, 0)

	timeSource.EXPECT().UnixNow().Return(int64(1234)).MaxTimes(3)
	client.EXPECT().GetMulti([]string{"domain_key_value_1234"}).Return(
		nil, memcache.ErrNoServers,
	)
	client.EXPECT().Increment("domain_key_value_1234", uint64(1)).Return(uint64(5), nil)

	request := common.NewRateLimitRequest("domain", [][][2]string{{{"key", "value"}}}, 1)
	limits := []*config.RateLimit{config.NewRateLimit(10, pb.RateLimitResponse_RateLimit_SECOND, sm.NewStats("key_value"), false, false, false, "", nil, false)}

	assert.Equal(
		[]*pb.RateLimitResponse_DescriptorStatus{{Code: pb.RateLimitResponse_OK, CurrentLimit: limits[0].Limit, LimitRemaining: 9, DurationUntilReset: utils.CalculateReset(&limits[0].Limit.Unit, timeSource, false, time.Thursday, 0)}},
		cache.DoLimit(context.Background(), request, limits),
	)
	assert.Equal(uint64(1), limits[0].Stats.TotalHits.Value())
	assert.Equal(uint64(0), limits[0].Stats.OverLimit.Value())
	assert.Equal(uint64(0), limits[0].Stats.NearLimit.Value())
	assert.Equal(uint64(1), limits[0].Stats.WithinLimit.Value())

	// No error, but the key is missing
	timeSource.EXPECT().UnixNow().Return(int64(1234)).MaxTimes(3)
	client.EXPECT().GetMulti([]string{"domain_key_value1_1234"}).Return(
		nil, nil,
	)
	client.EXPECT().Increment("domain_key_value1_1234", uint64(1)).Return(uint64(5), nil)

	request = common.NewRateLimitRequest("domain", [][][2]string{{{"key", "value1"}}}, 1)
	limits = []*config.RateLimit{config.NewRateLimit(10, pb.RateLimitResponse_RateLimit_SECOND, sm.NewStats("key_value1"), false, false, false, "", nil, false)}

	assert.Equal(
		[]*pb.RateLimitResponse_DescriptorStatus{{Code: pb.RateLimitResponse_OK, CurrentLimit: limits[0].Limit, LimitRemaining: 9, DurationUntilReset: utils.CalculateReset(&limits[0].Limit.Unit, timeSource, false, time.Thursday, 0)}},
		cache.DoLimit(context.Background(), request, limits),
	)
	assert.Equal(uint64(1), limits[0].Stats.TotalHits.Value())
	assert.Equal(uint64(0), limits[0].Stats.OverLimit.Value())
	assert.Equal(uint64(0), limits[0].Stats.NearLimit.Value())
	assert.Equal(uint64(1), limits[0].Stats.WithinLimit.Value())

	cache.Flush()
}

func testLocalCacheStats(localCacheStats stats.StatGenerator, statsStore stats.Store, sink *common.TestStatSink,
	expectedHitCount int, expectedMissCount int, expectedLookUpCount int, expectedExpiredCount int,
	expectedEntryCount int,
) func(*testing.T) {
	return func(t *testing.T) {
		localCacheStats.GenerateStats()
		statsStore.Flush()

		// Check whether all local_cache related stats are available.
		_, ok := sink.Record["averageAccessTime"]
		assert.Equal(t, true, ok)
		hitCount, ok := sink.Record["hitCount"]
		assert.Equal(t, true, ok)
		missCount, ok := sink.Record["missCount"]
		assert.Equal(t, true, ok)
		lookupCount, ok := sink.Record["lookupCount"]
		assert.Equal(t, true, ok)
		_, ok = sink.Record["overwriteCount"]
		assert.Equal(t, true, ok)
		_, ok = sink.Record["evacuateCount"]
		assert.Equal(t, true, ok)
		expiredCount, ok := sink.Record["expiredCount"]
		assert.Equal(t, true, ok)
		entryCount, ok := sink.Record["entryCount"]
		assert.Equal(t, true, ok)

		// Check the correctness of hitCount, missCount, lookupCount, expiredCount and entryCount
		assert.Equal(t, expectedHitCount, hitCount.(int))
		assert.Equal(t, expectedMissCount, missCount.(int))
		assert.Equal(t, expectedLookUpCount, lookupCount.(int))
		assert.Equal(t, expectedExpiredCount, expiredCount.(int))
		assert.Equal(t, expectedEntryCount, entryCount.(int))

		sink.Clear()
	}
}

func TestOverLimitWithLocalCache(t *testing.T) {
	assert := assert.New(t)
	controller := gomock.NewController(t)
	defer controller.Finish()

	timeSource := mock_utils.NewMockTimeSource(controller)
	client := mock_memcached.NewMockClient(controller)
	localCache := freecache.NewCache(100)
	sink := &common.TestStatSink{}
	statsStore := stats.NewStore(sink, true)
	sm := mockstats.NewMockStatManager(statsStore)
	cache := memcached.NewRateLimitCacheImpl(client, timeSource, nil, 0, localCache, sm, 0.8, "", false, time.Thursday, 0)
	localCacheStats := limiter.NewLocalCacheStats(localCache, statsStore.Scope("localcache"))

	// Test Near Limit Stats. Under Near Limit Ratio
	timeSource.EXPECT().UnixNow().Return(int64(1000000)).MaxTimes(3)
	client.EXPECT().GetMulti([]string{"domain_key4_value4_997200"}).Return(
		getMultiResult(map[string]int{"domain_key4_value4_997200": 10}), nil,
	)
	client.EXPECT().Increment("domain_key4_value4_997200", uint64(1)).Return(uint64(5), nil)

	request := common.NewRateLimitRequest("domain", [][][2]string{{{"key4", "value4"}}}, 1)

	limits := []*config.RateLimit{
		config.NewRateLimit(15, pb.RateLimitResponse_RateLimit_HOUR, sm.NewStats("key4_value4"), false, false, false, "", nil, false),
	}

	assert.Equal(
		[]*pb.RateLimitResponse_DescriptorStatus{
			{Code: pb.RateLimitResponse_OK, CurrentLimit: limits[0].Limit, LimitRemaining: 4, DurationUntilReset: utils.CalculateReset(&limits[0].Limit.Unit, timeSource, false, time.Thursday, 0)},
		},
		cache.DoLimit(context.Background(), request, limits),
	)
	assert.Equal(uint64(1), limits[0].Stats.TotalHits.Value())
	assert.Equal(uint64(0), limits[0].Stats.OverLimit.Value())
	assert.Equal(uint64(0), limits[0].Stats.OverLimitWithLocalCache.Value())
	assert.Equal(uint64(0), limits[0].Stats.NearLimit.Value())
	assert.Equal(uint64(1), limits[0].Stats.WithinLimit.Value())

	// Check the local cache stats.
	testLocalCacheStats(localCacheStats, statsStore, sink, 0, 1, 1, 0, 0)

	// Test Near Limit Stats. At Near Limit Ratio, still OK
	timeSource.EXPECT().UnixNow().Return(int64(1000000)).MaxTimes(3)
	client.EXPECT().GetMulti([]string{"domain_key4_value4_997200"}).Return(
		getMultiResult(map[string]int{"domain_key4_value4_997200": 12}), nil,
	)
	client.EXPECT().Increment("domain_key4_value4_997200", uint64(1)).Return(uint64(13), nil)

	assert.Equal(
		[]*pb.RateLimitResponse_DescriptorStatus{
			{Code: pb.RateLimitResponse_OK, CurrentLimit: limits[0].Limit, LimitRemaining: 2, DurationUntilReset: utils.CalculateReset(&limits[0].Limit.Unit, timeSource, false, time.Thursday, 0)},
		},
		cache.DoLimit(context.Background(), request, limits),
	)
	assert.Equal(uint64(2), limits[0].Stats.TotalHits.Value())
	assert.Equal(uint64(0), limits[0].Stats.OverLimit.Value())
	assert.Equal(uint64(0), limits[0].Stats.OverLimitWithLocalCache.Value())
	assert.Equal(uint64(1), limits[0].Stats.NearLimit.Value())
	assert.Equal(uint64(2), limits[0].Stats.WithinLimit.Value())

	// Check the local cache stats.
	testLocalCacheStats(localCacheStats, statsStore, sink, 0, 2, 2, 0, 0)

	// Test Over limit stats
	timeSource.EXPECT().UnixNow().Return(int64(1000000)).MaxTimes(3)
	client.EXPECT().GetMulti([]string{"domain_key4_value4_997200"}).Return(
		getMultiResult(map[string]int{"domain_key4_value4_997200": 15}), nil,
	)
	client.EXPECT().Increment("domain_key4_value4_997200", uint64(1)).Return(uint64(16), nil)

	assert.Equal(
		[]*pb.RateLimitResponse_DescriptorStatus{
			{Code: pb.RateLimitResponse_OVER_LIMIT, CurrentLimit: limits[0].Limit, LimitRemaining: 0, DurationUntilReset: utils.CalculateReset(&limits[0].Limit.Unit, timeSource, false, time.Thursday, 0)},
		},
		cache.DoLimit(context.Background(), request, limits),
	)
	assert.Equal(uint64(3), limits[0].Stats.TotalHits.Value())
	assert.Equal(uint64(1), limits[0].Stats.OverLimit.Value())
	assert.Equal(uint64(0), limits[0].Stats.OverLimitWithLocalCache.Value())
	assert.Equal(uint64(1), limits[0].Stats.NearLimit.Value())
	assert.Equal(uint64(2), limits[0].Stats.WithinLimit.Value())

	// Check the local cache stats.
	testLocalCacheStats(localCacheStats, statsStore, sink, 0, 2, 3, 0, 1)

	// Test Over limit stats with local cache
	timeSource.EXPECT().UnixNow().Return(int64(1000000)).MaxTimes(3)
	client.EXPECT().GetMulti([]string{"domain_key4_value4_997200"}).Times(0)
	client.EXPECT().Increment("domain_key4_value4_997200", uint64(1)).Times(0)
	assert.Equal(
		[]*pb.RateLimitResponse_DescriptorStatus{
			{Code: pb.RateLimitResponse_OVER_LIMIT, CurrentLimit: limits[0].Limit, LimitRemaining: 0, DurationUntilReset: utils.CalculateReset(&limits[0].Limit.Unit, timeSource, false, time.Thursday, 0)},
		},
		cache.DoLimit(context.Background(), request, limits),
	)
	assert.Equal(uint64(4), limits[0].Stats.TotalHits.Value())
	assert.Equal(uint64(2), limits[0].Stats.OverLimit.Value())
	assert.Equal(uint64(1), limits[0].Stats.OverLimitWithLocalCache.Value())
	assert.Equal(uint64(1), limits[0].Stats.NearLimit.Value())
	assert.Equal(uint64(2), limits[0].Stats.WithinLimit.Value())

	// Check the local cache stats.
	testLocalCacheStats(localCacheStats, statsStore, sink, 1, 3, 4, 0, 1)

	cache.Flush()
}

func TestNearLimit(t *testing.T) {
	assert := assert.New(t)
	controller := gomock.NewController(t)
	defer controller.Finish()

	timeSource := mock_utils.NewMockTimeSource(controller)
	client := mock_memcached.NewMockClient(controller)
	statsStore := stats.NewStore(stats.NewNullSink(), false)
	sm := mockstats.NewMockStatManager(statsStore)
	cache := memcached.NewRateLimitCacheImpl(client, timeSource, nil, 0, nil, sm, 0.8, "", false, time.Thursday, 0)

	// Test Near Limit Stats. Under Near Limit Ratio
	timeSource.EXPECT().UnixNow().Return(int64(1000000)).MaxTimes(3)
	client.EXPECT().GetMulti([]string{"domain_key4_value4_997200"}).Return(
		getMultiResult(map[string]int{"domain_key4_value4_997200": 10}), nil,
	)
	client.EXPECT().Increment("domain_key4_value4_997200", uint64(1)).Return(uint64(11), nil)

	request := common.NewRateLimitRequest("domain", [][][2]string{{{"key4", "value4"}}}, 1)

	limits := []*config.RateLimit{
		config.NewRateLimit(15, pb.RateLimitResponse_RateLimit_HOUR, sm.NewStats("key4_value4"), false, false, false, "", nil, false),
	}

	assert.Equal(
		[]*pb.RateLimitResponse_DescriptorStatus{
			{Code: pb.RateLimitResponse_OK, CurrentLimit: limits[0].Limit, LimitRemaining: 4, DurationUntilReset: utils.CalculateReset(&limits[0].Limit.Unit, timeSource, false, time.Thursday, 0)},
		},
		cache.DoLimit(context.Background(), request, limits),
	)
	assert.Equal(uint64(1), limits[0].Stats.TotalHits.Value())
	assert.Equal(uint64(0), limits[0].Stats.OverLimit.Value())
	assert.Equal(uint64(0), limits[0].Stats.NearLimit.Value())
	assert.Equal(uint64(1), limits[0].Stats.WithinLimit.Value())

	// Test Near Limit Stats. At Near Limit Ratio, still OK
	timeSource.EXPECT().UnixNow().Return(int64(1000000)).MaxTimes(3)
	client.EXPECT().GetMulti([]string{"domain_key4_value4_997200"}).Return(
		getMultiResult(map[string]int{"domain_key4_value4_997200": 12}), nil,
	)
	client.EXPECT().Increment("domain_key4_value4_997200", uint64(1)).Return(uint64(13), nil)

	assert.Equal(
		[]*pb.RateLimitResponse_DescriptorStatus{
			{Code: pb.RateLimitResponse_OK, CurrentLimit: limits[0].Limit, LimitRemaining: 2, DurationUntilReset: utils.CalculateReset(&limits[0].Limit.Unit, timeSource, false, time.Thursday, 0)},
		},
		cache.DoLimit(context.Background(), request, limits),
	)
	assert.Equal(uint64(2), limits[0].Stats.TotalHits.Value())
	assert.Equal(uint64(0), limits[0].Stats.OverLimit.Value())
	assert.Equal(uint64(1), limits[0].Stats.NearLimit.Value())
	assert.Equal(uint64(2), limits[0].Stats.WithinLimit.Value())

	// Test Near Limit Stats. We went OVER_LIMIT, but the near_limit counter only increases
	// when we are near limit, not after we have passed the limit.
	timeSource.EXPECT().UnixNow().Return(int64(1000000)).MaxTimes(3)
	client.EXPECT().GetMulti([]string{"domain_key4_value4_997200"}).Return(
		getMultiResult(map[string]int{"domain_key4_value4_997200": 15}), nil,
	)
	client.EXPECT().Increment("domain_key4_value4_997200", uint64(1)).Return(uint64(16), nil)

	assert.Equal(
		[]*pb.RateLimitResponse_DescriptorStatus{
			{Code: pb.RateLimitResponse_OVER_LIMIT, CurrentLimit: limits[0].Limit, LimitRemaining: 0, DurationUntilReset: utils.CalculateReset(&limits[0].Limit.Unit, timeSource, false, time.Thursday, 0)},
		},
		cache.DoLimit(context.Background(), request, limits),
	)
	assert.Equal(uint64(3), limits[0].Stats.TotalHits.Value())
	assert.Equal(uint64(1), limits[0].Stats.OverLimit.Value())
	assert.Equal(uint64(1), limits[0].Stats.NearLimit.Value())
	assert.Equal(uint64(2), limits[0].Stats.WithinLimit.Value())

	// Now test hitsAddend that is greater than 1
	// All of it under limit, under near limit
	timeSource.EXPECT().UnixNow().Return(int64(1234)).MaxTimes(3)
	client.EXPECT().GetMulti([]string{"domain_key5_value5_1234"}).Return(
		getMultiResult(map[string]int{"domain_key5_value5_1234": 2}), nil,
	)
	client.EXPECT().Increment("domain_key5_value5_1234", uint64(3)).Return(uint64(5), nil)

	request = common.NewRateLimitRequest("domain", [][][2]string{{{"key5", "value5"}}}, 3)
	limits = []*config.RateLimit{config.NewRateLimit(20, pb.RateLimitResponse_RateLimit_SECOND, sm.NewStats("key5_value5"), false, false, false, "", nil, false)}

	assert.Equal(
		[]*pb.RateLimitResponse_DescriptorStatus{{Code: pb.RateLimitResponse_OK, CurrentLimit: limits[0].Limit, LimitRemaining: 15, DurationUntilReset: utils.CalculateReset(&limits[0].Limit.Unit, timeSource, false, time.Thursday, 0)}},
		cache.DoLimit(context.Background(), request, limits),
	)
	assert.Equal(uint64(3), limits[0].Stats.TotalHits.Value())
	assert.Equal(uint64(0), limits[0].Stats.OverLimit.Value())
	assert.Equal(uint64(0), limits[0].Stats.NearLimit.Value())
	assert.Equal(uint64(3), limits[0].Stats.WithinLimit.Value())

	// All of it under limit, some over near limit
	timeSource.EXPECT().UnixNow().Return(int64(1234)).MaxTimes(3)
	client.EXPECT().GetMulti([]string{"domain_key6_value6_1234"}).Return(
		getMultiResult(map[string]int{"domain_key6_value6_1234": 5}), nil,
	)
	client.EXPECT().Increment("domain_key6_value6_1234", uint64(2)).Return(uint64(7), nil)

	request = common.NewRateLimitRequest("domain", [][][2]string{{{"key6", "value6"}}}, 2)
	limits = []*config.RateLimit{config.NewRateLimit(8, pb.RateLimitResponse_RateLimit_SECOND, sm.NewStats("key6_value6"), false, false, false, "", nil, false)}

	assert.Equal(
		[]*pb.RateLimitResponse_DescriptorStatus{{Code: pb.RateLimitResponse_OK, CurrentLimit: limits[0].Limit, LimitRemaining: 1, DurationUntilReset: utils.CalculateReset(&limits[0].Limit.Unit, timeSource, false, time.Thursday, 0)}},
		cache.DoLimit(context.Background(), request, limits),
	)
	assert.Equal(uint64(2), limits[0].Stats.TotalHits.Value())
	assert.Equal(uint64(0), limits[0].Stats.OverLimit.Value())
	assert.Equal(uint64(1), limits[0].Stats.NearLimit.Value())
	assert.Equal(uint64(2), limits[0].Stats.WithinLimit.Value())

	// All of it under limit, all of it over near limit
	timeSource.EXPECT().UnixNow().Return(int64(1234)).MaxTimes(3)
	client.EXPECT().GetMulti([]string{"domain_key7_value7_1234"}).Return(
		getMultiResult(map[string]int{"domain_key7_value7_1234": 16}), nil,
	)
	client.EXPECT().Increment("domain_key7_value7_1234", uint64(3)).Return(uint64(19), nil)

	request = common.NewRateLimitRequest("domain", [][][2]string{{{"key7", "value7"}}}, 3)
	limits = []*config.RateLimit{config.NewRateLimit(20, pb.RateLimitResponse_RateLimit_SECOND, sm.NewStats("key7_value7"), false, false, false, "", nil, false)}

	assert.Equal(
		[]*pb.RateLimitResponse_DescriptorStatus{{Code: pb.RateLimitResponse_OK, CurrentLimit: limits[0].Limit, LimitRemaining: 1, DurationUntilReset: utils.CalculateReset(&limits[0].Limit.Unit, timeSource, false, time.Thursday, 0)}},
		cache.DoLimit(context.Background(), request, limits),
	)
	assert.Equal(uint64(3), limits[0].Stats.TotalHits.Value())
	assert.Equal(uint64(0), limits[0].Stats.OverLimit.Value())
	assert.Equal(uint64(3), limits[0].Stats.NearLimit.Value())
	assert.Equal(uint64(3), limits[0].Stats.WithinLimit.Value())

	// Some of it over limit, all of it over near limit
	timeSource.EXPECT().UnixNow().Return(int64(1234)).MaxTimes(3)
	client.EXPECT().GetMulti([]string{"domain_key8_value8_1234"}).Return(
		getMultiResult(map[string]int{"domain_key8_value8_1234": 19}), nil,
	)
	client.EXPECT().Increment("domain_key8_value8_1234", uint64(3)).Return(uint64(22), nil)

	request = common.NewRateLimitRequest("domain", [][][2]string{{{"key8", "value8"}}}, 3)
	limits = []*config.RateLimit{config.NewRateLimit(20, pb.RateLimitResponse_RateLimit_SECOND, sm.NewStats("key8_value8"), false, false, false, "", nil, false)}

	assert.Equal(
		[]*pb.RateLimitResponse_DescriptorStatus{{Code: pb.RateLimitResponse_OVER_LIMIT, CurrentLimit: limits[0].Limit, LimitRemaining: 0, DurationUntilReset: utils.CalculateReset(&limits[0].Limit.Unit, timeSource, false, time.Thursday, 0)}},
		cache.DoLimit(context.Background(), request, limits),
	)
	assert.Equal(uint64(3), limits[0].Stats.TotalHits.Value())
	assert.Equal(uint64(2), limits[0].Stats.OverLimit.Value())
	assert.Equal(uint64(1), limits[0].Stats.NearLimit.Value())
	assert.Equal(uint64(0), limits[0].Stats.WithinLimit.Value())

	// Some of it in all three places
	timeSource.EXPECT().UnixNow().Return(int64(1234)).MaxTimes(3)
	client.EXPECT().GetMulti([]string{"domain_key9_value9_1234"}).Return(
		getMultiResult(map[string]int{"domain_key9_value9_1234": 15}), nil,
	)
	client.EXPECT().Increment("domain_key9_value9_1234", uint64(7)).Return(uint64(22), nil)

	request = common.NewRateLimitRequest("domain", [][][2]string{{{"key9", "value9"}}}, 7)
	limits = []*config.RateLimit{config.NewRateLimit(20, pb.RateLimitResponse_RateLimit_SECOND, sm.NewStats("key9_value9"), false, false, false, "", nil, false)}

	assert.Equal(
		[]*pb.RateLimitResponse_DescriptorStatus{{Code: pb.RateLimitResponse_OVER_LIMIT, CurrentLimit: limits[0].Limit, LimitRemaining: 0, DurationUntilReset: utils.CalculateReset(&limits[0].Limit.Unit, timeSource, false, time.Thursday, 0)}},
		cache.DoLimit(context.Background(), request, limits),
	)
	assert.Equal(uint64(7), limits[0].Stats.TotalHits.Value())
	assert.Equal(uint64(2), limits[0].Stats.OverLimit.Value())
	assert.Equal(uint64(4), limits[0].Stats.NearLimit.Value())
	assert.Equal(uint64(0), limits[0].Stats.WithinLimit.Value())

	// all of it over limit
	timeSource.EXPECT().UnixNow().Return(int64(1234)).MaxTimes(3)
	client.EXPECT().GetMulti([]string{"domain_key10_value10_1234"}).Return(
		getMultiResult(map[string]int{"domain_key10_value10_1234": 27}), nil,
	)
	client.EXPECT().Increment("domain_key10_value10_1234", uint64(3)).Return(uint64(30), nil)

	request = common.NewRateLimitRequest("domain", [][][2]string{{{"key10", "value10"}}}, 3)
	limits = []*config.RateLimit{config.NewRateLimit(10, pb.RateLimitResponse_RateLimit_SECOND, sm.NewStats("key10_value10"), false, false, false, "", nil, false)}

	assert.Equal(
		[]*pb.RateLimitResponse_DescriptorStatus{{Code: pb.RateLimitResponse_OVER_LIMIT, CurrentLimit: limits[0].Limit, LimitRemaining: 0, DurationUntilReset: utils.CalculateReset(&limits[0].Limit.Unit, timeSource, false, time.Thursday, 0)}},
		cache.DoLimit(context.Background(), request, limits),
	)
	assert.Equal(uint64(3), limits[0].Stats.TotalHits.Value())
	assert.Equal(uint64(3), limits[0].Stats.OverLimit.Value())
	assert.Equal(uint64(0), limits[0].Stats.NearLimit.Value())
	assert.Equal(uint64(0), limits[0].Stats.WithinLimit.Value())

	cache.Flush()
}

func TestMemcacheWithJitter(t *testing.T) {
	assert := assert.New(t)
	controller := gomock.NewController(t)
	defer controller.Finish()

	timeSource := mock_utils.NewMockTimeSource(controller)
	client := mock_memcached.NewMockClient(controller)
	jitterSource := mock_utils.NewMockJitterRandSource(controller)
	statsStore := stats.NewStore(stats.NewNullSink(), false)
	sm := mockstats.NewMockStatManager(statsStore)
	cache := memcached.NewRateLimitCacheImpl(client, timeSource, rand.New(jitterSource), 3600, nil, sm, 0.8, "", false, time.Thursday, 0)

	timeSource.EXPECT().UnixNow().Return(int64(1234)).MaxTimes(3)
	jitterSource.EXPECT().Int63().Return(int64(100))

	// Key is not found in memcache
	client.EXPECT().GetMulti([]string{"domain_key_value_1234"}).Return(nil, nil)
	// First increment attempt will fail
	client.EXPECT().Increment("domain_key_value_1234", uint64(1)).Return(
		uint64(0), memcache.ErrCacheMiss,
	)
	// Add succeeds
	client.EXPECT().Add(
		&memcache.Item{
			Key:   "domain_key_value_1234",
			Value: []byte(strconv.FormatUint(1, 10)),
			// 1 second + 100 seconds of jitter
			Expiration: int32(101),
		},
	).Return(nil)

	request := common.NewRateLimitRequest("domain", [][][2]string{{{"key", "value"}}}, 1)
	limits := []*config.RateLimit{config.NewRateLimit(10, pb.RateLimitResponse_RateLimit_SECOND, sm.NewStats("key_value"), false, false, false, "", nil, false)}

	assert.Equal(
		[]*pb.RateLimitResponse_DescriptorStatus{{Code: pb.RateLimitResponse_OK, CurrentLimit: limits[0].Limit, LimitRemaining: 9, DurationUntilReset: utils.CalculateReset(&limits[0].Limit.Unit, timeSource, false, time.Thursday, 0)}},
		cache.DoLimit(context.Background(), request, limits),
	)
	assert.Equal(uint64(1), limits[0].Stats.TotalHits.Value())
	assert.Equal(uint64(0), limits[0].Stats.OverLimit.Value())
	assert.Equal(uint64(0), limits[0].Stats.NearLimit.Value())
	assert.Equal(uint64(1), limits[0].Stats.WithinLimit.Value())

	cache.Flush()
}

func TestMemcacheAdd(t *testing.T) {
	assert := assert.New(t)
	controller := gomock.NewController(t)
	defer controller.Finish()

	timeSource := mock_utils.NewMockTimeSource(controller)
	client := mock_memcached.NewMockClient(controller)
	statsStore := stats.NewStore(stats.NewNullSink(), false)
	sm := mockstats.NewMockStatManager(statsStore)
	cache := memcached.NewRateLimitCacheImpl(client, timeSource, nil, 0, nil, sm, 0.8, "", false, time.Thursday, 0)

	// Test a race condition with the initial add
	timeSource.EXPECT().UnixNow().Return(int64(1234)).MaxTimes(3)

	client.EXPECT().GetMulti([]string{"domain_key_value_1234"}).Return(nil, nil)
	client.EXPECT().Increment("domain_key_value_1234", uint64(1)).Return(
		uint64(0), memcache.ErrCacheMiss,
	)
	// Add fails, must have been a race condition
	client.EXPECT().Add(
		&memcache.Item{
			Key:        "domain_key_value_1234",
			Value:      []byte(strconv.FormatUint(1, 10)),
			Expiration: int32(1),
		},
	).Return(memcache.ErrNotStored)
	// Should work the second time, since some other client added the key.
	client.EXPECT().Increment("domain_key_value_1234", uint64(1)).Return(
		uint64(2), nil,
	)

	request := common.NewRateLimitRequest("domain", [][][2]string{{{"key", "value"}}}, 1)
	limits := []*config.RateLimit{config.NewRateLimit(10, pb.RateLimitResponse_RateLimit_SECOND, sm.NewStats("key_value"), false, false, false, "", nil, false)}

	assert.Equal(
		[]*pb.RateLimitResponse_DescriptorStatus{{Code: pb.RateLimitResponse_OK, CurrentLimit: limits[0].Limit, LimitRemaining: 9, DurationUntilReset: utils.CalculateReset(&limits[0].Limit.Unit, timeSource, false, time.Thursday, 0)}},
		cache.DoLimit(context.Background(), request, limits),
	)
	assert.Equal(uint64(1), limits[0].Stats.TotalHits.Value())
	assert.Equal(uint64(0), limits[0].Stats.OverLimit.Value())
	assert.Equal(uint64(0), limits[0].Stats.NearLimit.Value())
	assert.Equal(uint64(1), limits[0].Stats.WithinLimit.Value())

	// A rate limit with 1-minute window
	timeSource.EXPECT().UnixNow().Return(int64(1234)).MaxTimes(3)
	client.EXPECT().GetMulti([]string{"domain_key2_value2_1200"}).Return(nil, nil)
	client.EXPECT().Increment("domain_key2_value2_1200", uint64(1)).Return(
		uint64(0), memcache.ErrCacheMiss,
	)
	client.EXPECT().Add(
		&memcache.Item{
			Key:        "domain_key2_value2_1200",
			Value:      []byte(strconv.FormatUint(1, 10)),
			Expiration: int32(60),
		},
	).Return(nil)

	request = common.NewRateLimitRequest("domain", [][][2]string{{{"key2", "value2"}}}, 1)
	limits = []*config.RateLimit{config.NewRateLimit(10, pb.RateLimitResponse_RateLimit_MINUTE, sm.NewStats("key2_value2"), false, false, false, "", nil, false)}

	assert.Equal(
		[]*pb.RateLimitResponse_DescriptorStatus{{Code: pb.RateLimitResponse_OK, CurrentLimit: limits[0].Limit, LimitRemaining: 9, DurationUntilReset: utils.CalculateReset(&limits[0].Limit.Unit, timeSource, false, time.Thursday, 0)}},
		cache.DoLimit(context.Background(), request, limits),
	)
	assert.Equal(uint64(1), limits[0].Stats.TotalHits.Value())
	assert.Equal(uint64(0), limits[0].Stats.OverLimit.Value())
	assert.Equal(uint64(0), limits[0].Stats.NearLimit.Value())
	assert.Equal(uint64(1), limits[0].Stats.WithinLimit.Value())

	cache.Flush()
}

// Memcached interprets any expiration greater than 30 days (2,592,000 seconds) as an absolute
// Unix timestamp rather than a relative offset. A calendar-aligned MONTH limit falling in a
// 31-day month produces a relative expiration of 2,678,400 seconds, so it must be converted to
// an absolute Unix timestamp before being handed to the memcached client.
func TestMemcacheCalendarMonthExpirationAboveThirtyDaysIsAbsoluteTimestamp(t *testing.T) {
	assert := assert.New(t)
	controller := gomock.NewController(t)
	defer controller.Finish()

	timeSource := mock_utils.NewMockTimeSource(controller)
	client := mock_memcached.NewMockClient(controller)
	statsStore := stats.NewStore(stats.NewNullSink(), false)
	sm := mockstats.NewMockStatManager(statsStore)
	cache := memcached.NewRateLimitCacheImpl(client, timeSource, nil, 0, nil, sm, 0.8, "", true, time.Thursday, 0)

	// 2024-01-01T00:00:00Z: January has 31 days, so the relative expiration until the end of
	// the month is 31 * 86400 = 2,678,400 seconds, which is above memcached's 30-day threshold.
	nowUnix := int64(1704067200)
	timeSource.EXPECT().UnixNow().Return(nowUnix).AnyTimes()

	client.EXPECT().GetMulti([]string{"domain_key_value_1704067200"}).Return(nil, nil)
	client.EXPECT().Increment("domain_key_value_1704067200", uint64(1)).Return(
		uint64(0), memcache.ErrCacheMiss,
	)
	client.EXPECT().Add(
		&memcache.Item{
			Key:        "domain_key_value_1704067200",
			Value:      []byte(strconv.FormatUint(1, 10)),
			Expiration: int32(nowUnix + 2678400),
		},
	).Return(nil)

	request := common.NewRateLimitRequest("domain", [][][2]string{{{"key", "value"}}}, 1)
	limits := []*config.RateLimit{config.NewRateLimit(10, pb.RateLimitResponse_RateLimit_MONTH, sm.NewStats("key_value"), false, false, false, "", nil, false)}

	assert.Equal(
		[]*pb.RateLimitResponse_DescriptorStatus{{Code: pb.RateLimitResponse_OK, CurrentLimit: limits[0].Limit, LimitRemaining: 9, DurationUntilReset: utils.CalculateReset(&limits[0].Limit.Unit, timeSource, true, time.Thursday, 0)}},
		cache.DoLimit(context.Background(), request, limits),
	)

	cache.Flush()
}

func TestNewRateLimitCacheImplFromSettingsWhenSrvCannotBeResolved(t *testing.T) {
	assert := assert.New(t)
	controller := gomock.NewController(t)
	defer controller.Finish()

	timeSource := mock_utils.NewMockTimeSource(controller)
	statsStore := stats.NewStore(stats.NewNullSink(), false)

	var s settings.Settings
	s.NearLimitRatio = 0.8
	s.CacheKeyPrefix = ""
	s.ExpirationJitterMaxSeconds = 300
	s.MemcacheSrv = "_something._tcp.example.invalid"

	assert.Panics(func() {
		memcached.NewRateLimitCacheImplFromSettings(s, timeSource, nil, nil, statsStore, mockstats.NewMockStatManager(statsStore))
	})
}

func TestNewRateLimitCacheImplFromSettingsWhenHostAndPortAndSrvAreBothSet(t *testing.T) {
	assert := assert.New(t)
	controller := gomock.NewController(t)
	defer controller.Finish()

	timeSource := mock_utils.NewMockTimeSource(controller)
	statsStore := stats.NewStore(stats.NewNullSink(), false)

	var s settings.Settings
	s.NearLimitRatio = 0.8
	s.CacheKeyPrefix = ""
	s.ExpirationJitterMaxSeconds = 300
	s.MemcacheSrv = "_something._tcp.example.invalid"
	s.MemcacheHostPort = []string{"example.org:11211"}

	assert.Panics(func() {
		memcached.NewRateLimitCacheImplFromSettings(s, timeSource, nil, nil, statsStore, mockstats.NewMockStatManager(statsStore))
	})
}

func TestMemcachedTracer(t *testing.T) {
	assert := assert.New(t)
	controller := gomock.NewController(t)
	defer controller.Finish()

	testSpanExporter.Reset()

	timeSource := mock_utils.NewMockTimeSource(controller)
	client := mock_memcached.NewMockClient(controller)
	statsStore := stats.NewStore(stats.NewNullSink(), false)
	sm := mockstats.NewMockStatManager(statsStore)

	cache := memcached.NewRateLimitCacheImpl(client, timeSource, nil, 0, nil, sm, 0.8, "", false, time.Thursday, 0)

	timeSource.EXPECT().UnixNow().Return(int64(1234)).MaxTimes(3)
	client.EXPECT().GetMulti([]string{"domain_key_value_1234"}).Return(
		getMultiResult(map[string]int{"domain_key_value_1234": 4}), nil,
	)
	client.EXPECT().Increment("domain_key_value_1234", uint64(1)).Return(uint64(5), nil)

	request := common.NewRateLimitRequest("domain", [][][2]string{{{"key", "value"}}}, 1)
	limits := []*config.RateLimit{config.NewRateLimit(10, pb.RateLimitResponse_RateLimit_SECOND, sm.NewStats("key_value"), false, false, false, "", nil, false)}

	cache.DoLimit(context.Background(), request, limits)

	spanStubs := testSpanExporter.GetSpans()
	assert.NotNil(spanStubs)
	assert.Len(spanStubs, 1)
	assert.Equal(spanStubs[0].Name, "Memcached Fetch Execution")

	cache.Flush()
}

func getMultiResult(vals map[string]int) map[string]*memcache.Item {
	result := make(map[string]*memcache.Item, len(vals))
	for k, v := range vals {
		result[k] = &memcache.Item{
			Value: []byte(strconv.Itoa(v)),
		}
	}
	return result
}

func TestMemcachedNegativeHits(t *testing.T) {
	assert := assert.New(t)
	controller := gomock.NewController(t)
	defer controller.Finish()

	timeSource := mock_utils.NewMockTimeSource(controller)
	client := mock_memcached.NewMockClient(controller)
	statsStore := stats.NewStore(stats.NewNullSink(), false)
	sm := mockstats.NewMockStatManager(statsStore)
	cache := memcached.NewRateLimitCacheImpl(client, timeSource, nil, 0, nil, sm, 0.8, "", false, time.Thursday, 0)

	// Counter at 7, requesting -3. Memcached Decrement floors at 0 natively.
	timeSource.EXPECT().UnixNow().Return(int64(1234)).MaxTimes(3)
	client.EXPECT().GetMulti([]string{"domain_key_value_1234"}).Return(
		getMultiResult(map[string]int{"domain_key_value_1234": 7}), nil,
	)
	client.EXPECT().Decrement("domain_key_value_1234", uint64(3)).Return(uint64(4), nil)

	request := common.NewRateLimitRequestWithNegativeHits(
		"domain", [][][2]string{{{"key", "value"}}}, []uint64{3}, []bool{true})
	limits := []*config.RateLimit{config.NewRateLimit(10, pb.RateLimitResponse_RateLimit_SECOND, sm.NewStats("key_value"), false, false, false, "", nil, false)}

	result := cache.DoLimit(context.Background(), request, limits)
	cache.Flush()

	assert.Equal(pb.RateLimitResponse_OK, result[0].Code)
	assert.Equal(uint64(6), uint64(result[0].LimitRemaining))
	assert.Equal(limits[0].Limit, result[0].CurrentLimit)
	assert.Equal(uint64(0), limits[0].Stats.TotalHits.Value())
	assert.Equal(uint64(3), limits[0].Stats.TotalNegativeHits.Value())
	assert.Equal(uint64(0), limits[0].Stats.OverLimit.Value())
}

func TestMemcachedNegativeHitsFloorAtZero(t *testing.T) {
	assert := assert.New(t)
	controller := gomock.NewController(t)
	defer controller.Finish()

	timeSource := mock_utils.NewMockTimeSource(controller)
	client := mock_memcached.NewMockClient(controller)
	statsStore := stats.NewStore(stats.NewNullSink(), false)
	sm := mockstats.NewMockStatManager(statsStore)
	cache := memcached.NewRateLimitCacheImpl(client, timeSource, nil, 0, nil, sm, 0.8, "", false, time.Thursday, 0)

	// Counter at 2, requesting -5. Floor at 0.
	timeSource.EXPECT().UnixNow().Return(int64(1234)).MaxTimes(3)
	client.EXPECT().GetMulti([]string{"domain_key_value_1234"}).Return(
		getMultiResult(map[string]int{"domain_key_value_1234": 2}), nil,
	)
	client.EXPECT().Decrement("domain_key_value_1234", uint64(5)).Return(uint64(0), nil)

	request := common.NewRateLimitRequestWithNegativeHits(
		"domain", [][][2]string{{{"key", "value"}}}, []uint64{5}, []bool{true})
	limits := []*config.RateLimit{config.NewRateLimit(10, pb.RateLimitResponse_RateLimit_SECOND, sm.NewStats("key_value"), false, false, false, "", nil, false)}

	result := cache.DoLimit(context.Background(), request, limits)
	cache.Flush()

	assert.Equal(pb.RateLimitResponse_OK, result[0].Code)
	assert.Equal(uint64(10), uint64(result[0].LimitRemaining))
	assert.Equal(uint64(0), limits[0].Stats.TotalHits.Value())
	assert.Equal(uint64(5), limits[0].Stats.TotalNegativeHits.Value())
}

// TestMemcachedNegativeHitsStillOverLimitReturnsOK verifies that when the
// predicted post-decrement value is still above the limit, the refund still
// returns OK with LimitRemaining clamped at 0 and records no over-limit stats.
func TestMemcachedNegativeHitsStillOverLimitReturnsOK(t *testing.T) {
	assert := assert.New(t)
	controller := gomock.NewController(t)
	defer controller.Finish()

	timeSource := mock_utils.NewMockTimeSource(controller)
	client := mock_memcached.NewMockClient(controller)
	statsStore := stats.NewStore(stats.NewNullSink(), false)
	sm := mockstats.NewMockStatManager(statsStore)
	cache := memcached.NewRateLimitCacheImpl(client, timeSource, nil, 0, nil, sm, 0.8, "", false, time.Thursday, 0)

	// Counter at 15, requesting -3. Predicted post-decrement value is 12, still above the limit of 10.
	timeSource.EXPECT().UnixNow().Return(int64(1234)).MaxTimes(3)
	client.EXPECT().GetMulti([]string{"domain_key_value_1234"}).Return(
		getMultiResult(map[string]int{"domain_key_value_1234": 15}), nil,
	)
	client.EXPECT().Decrement("domain_key_value_1234", uint64(3)).Return(uint64(12), nil)

	request := common.NewRateLimitRequestWithNegativeHits(
		"domain", [][][2]string{{{"key", "value"}}}, []uint64{3}, []bool{true})
	limits := []*config.RateLimit{config.NewRateLimit(10, pb.RateLimitResponse_RateLimit_SECOND, sm.NewStats("key_value"), false, false, false, "", nil, false)}

	result := cache.DoLimit(context.Background(), request, limits)
	cache.Flush()

	assert.Equal(pb.RateLimitResponse_OK, result[0].Code)
	assert.Equal(uint64(0), uint64(result[0].LimitRemaining))
	assert.Equal(uint64(0), limits[0].Stats.OverLimit.Value())
	assert.Equal(uint64(3), limits[0].Stats.TotalNegativeHits.Value())
}

func TestMemcachedNegativeHitsSkipsOverLimitCheck(t *testing.T) {
	assert := assert.New(t)
	controller := gomock.NewController(t)
	defer controller.Finish()

	timeSource := mock_utils.NewMockTimeSource(controller)
	client := mock_memcached.NewMockClient(controller)
	statsStore := stats.NewStore(stats.NewNullSink(), false)
	sm := mockstats.NewMockStatManager(statsStore)
	localCache := freecache.NewCache(100)
	cache := memcached.NewRateLimitCacheImpl(client, timeSource, nil, 0, localCache, sm, 0.8, "", false, time.Thursday, 0)

	// Set the key as over-limit in local cache.
	localCache.Set([]byte("domain_key_value_1234"), []byte{}, 60)

	// Negative hits should still proceed despite key being in over-limit local cache.
	timeSource.EXPECT().UnixNow().Return(int64(1234)).MaxTimes(3)
	client.EXPECT().GetMulti([]string{"domain_key_value_1234"}).Return(
		getMultiResult(map[string]int{"domain_key_value_1234": 10}), nil,
	)
	client.EXPECT().Decrement("domain_key_value_1234", uint64(2)).Return(uint64(8), nil)

	request := common.NewRateLimitRequestWithNegativeHits(
		"domain", [][][2]string{{{"key", "value"}}}, []uint64{2}, []bool{true})
	limits := []*config.RateLimit{config.NewRateLimit(10, pb.RateLimitResponse_RateLimit_SECOND, sm.NewStats("key_value"), false, false, false, "", nil, false)}

	result := cache.DoLimit(context.Background(), request, limits)
	cache.Flush()

	assert.Equal(pb.RateLimitResponse_OK, result[0].Code)
	assert.Equal(uint64(0), limits[0].Stats.OverLimit.Value())
	assert.Equal(uint64(0), limits[0].Stats.OverLimitWithLocalCache.Value())
}

func TestMemcachedQuotaModeCheck(t *testing.T) {
	assert := assert.New(t)
	controller := gomock.NewController(t)
	defer controller.Finish()

	timeSource := mock_utils.NewMockTimeSource(controller)
	client := mock_memcached.NewMockClient(controller)
	statsStore := stats.NewStore(stats.NewNullSink(), false)
	sm := mockstats.NewMockStatManager(statsStore)
	localCache := freecache.NewCache(1024 * 1024)
	cache := memcached.NewRateLimitCacheImpl(client, timeSource, nil, 0, localCache, sm, 0.8, "", false, time.Thursday, 0)

	// Cached over-limit key should fast-path without calling GetMulti.
	assert.NoError(localCache.Set([]byte("domain_cached_val_1234"), []byte{}, 60))

	timeSource.EXPECT().UnixNow().Return(int64(1234)).MaxTimes(5)
	client.EXPECT().GetMulti([]string{
		"domain_key_value_1234",
		"domain_dup_val_1234",
		"domain_dup_val_1234",
	}).Return(getMultiResult(map[string]int{
		"domain_key_value_1234": 8,
		"domain_dup_val_1234":   6,
	}), nil)

	// No Increment, Add, or Decrement calls are expected.
	request := common.NewRateLimitRequestWithPerDescriptorHitsAddend(
		"domain",
		[][][2]string{
			{{"key", "value"}},
			{{"dup", "val"}},
			{{"dup", "val"}},
			{{"cached", "val"}},
		},
		[]uint64{5, 3, 3, 1},
	)
	request.QuotaMode = pb.QuotaMode_CHECK
	limits := []*config.RateLimit{
		config.NewRateLimit(10, pb.RateLimitResponse_RateLimit_SECOND, sm.NewStats("key_value"), false, false, false, "", nil, false),
		config.NewRateLimit(10, pb.RateLimitResponse_RateLimit_SECOND, sm.NewStats("dup_val"), false, false, false, "", nil, false),
		config.NewRateLimit(10, pb.RateLimitResponse_RateLimit_SECOND, sm.NewStats("dup_val"), false, false, false, "", nil, false),
		config.NewRateLimit(10, pb.RateLimitResponse_RateLimit_SECOND, sm.NewStats("cached_val"), false, false, false, "", nil, false),
	}

	result := cache.DoLimit(context.Background(), request, limits)
	cache.Flush()

	assert.Equal(pb.RateLimitResponse_OVER_LIMIT, result[0].Code)
	assert.Equal(uint32(2), result[0].LimitRemaining)
	// Duplicate keys are evaluated independently against the snapshot count (6 + 3 <= 10).
	assert.Equal(pb.RateLimitResponse_OK, result[1].Code)
	assert.Equal(uint32(4), result[1].LimitRemaining)
	assert.Equal(pb.RateLimitResponse_OK, result[2].Code)
	assert.Equal(uint32(4), result[2].LimitRemaining)
	assert.Equal(pb.RateLimitResponse_OVER_LIMIT, result[3].Code)
	assert.Equal(uint32(0), result[3].LimitRemaining)

	// CHECK must never populate localCache or mutate per-limit stats.
	_, err := localCache.Get([]byte("domain_key_value_1234"))
	assert.Error(err)
	for _, limit := range limits {
		assert.Equal(uint64(0), limit.Stats.TotalHits.Value())
		assert.Equal(uint64(0), limit.Stats.OverLimit.Value())
		assert.Equal(uint64(0), limit.Stats.OverLimitWithLocalCache.Value())
		assert.Equal(uint64(0), limit.Stats.NearLimit.Value())
		assert.Equal(uint64(0), limit.Stats.WithinLimit.Value())
	}
}

func TestMemcachedQuotaModeConsumeAndCheckAndConsume(t *testing.T) {
	assert := assert.New(t)
	controller := gomock.NewController(t)
	defer controller.Finish()

	timeSource := mock_utils.NewMockTimeSource(controller)
	client := mock_memcached.NewMockClient(controller)
	statsStore := stats.NewStore(stats.NewNullSink(), false)
	sm := mockstats.NewMockStatManager(statsStore)
	localCache := freecache.NewCache(1024 * 1024)
	cache := memcached.NewRateLimitCacheImpl(client, timeSource, nil, 0, localCache, sm, 0.8, "", false, time.Thursday, 0)

	// Pre-populate localCache for the first key; CONSUME must bypass it and still increment.
	assert.NoError(localCache.Set([]byte("domain_over_val_1234"), []byte{}, 60))

	timeSource.EXPECT().UnixNow().Return(int64(1234)).MaxTimes(10)
	client.EXPECT().GetMulti([]string{
		"domain_over_val_1234",
		"domain_zero_val_1234",
		"domain_neg_val_1234",
		"domain_negzero_val_1234",
		"domain_trip_val_1234",
	}).Return(getMultiResult(map[string]int{
		"domain_over_val_1234":    12,
		"domain_zero_val_1234":    4,
		"domain_neg_val_1234":     15,
		"domain_negzero_val_1234": 3,
		"domain_trip_val_1234":    8,
	}), nil)
	client.EXPECT().Increment("domain_over_val_1234", uint64(3)).Return(uint64(15), nil)
	client.EXPECT().Decrement("domain_neg_val_1234", uint64(2)).Return(uint64(13), nil)
	client.EXPECT().Increment("domain_trip_val_1234", uint64(4)).Return(uint64(12), nil)

	request := common.NewRateLimitRequestWithNegativeHits(
		"domain",
		[][][2]string{
			{{"over", "val"}},
			{{"zero", "val"}},
			{{"neg", "val"}},
			{{"negzero", "val"}},
			{{"trip", "val"}},
		},
		[]uint64{3, 0, 2, 0, 4},
		[]bool{false, false, true, true, false},
	)
	request.QuotaMode = pb.QuotaMode_CONSUME
	limits := []*config.RateLimit{
		config.NewRateLimit(10, pb.RateLimitResponse_RateLimit_SECOND, sm.NewStats("over_val"), false, false, false, "", nil, false),
		config.NewRateLimit(10, pb.RateLimitResponse_RateLimit_SECOND, sm.NewStats("zero_val"), false, false, false, "", nil, false),
		config.NewRateLimit(10, pb.RateLimitResponse_RateLimit_SECOND, sm.NewStats("neg_val"), false, false, false, "", nil, false),
		config.NewRateLimit(10, pb.RateLimitResponse_RateLimit_SECOND, sm.NewStats("negzero_val"), false, false, false, "", nil, false),
		config.NewRateLimit(10, pb.RateLimitResponse_RateLimit_SECOND, sm.NewStats("trip_val"), false, false, false, "", nil, false),
	}

	result := cache.DoLimit(context.Background(), request, limits)
	cache.Flush()

	assert.Equal(pb.RateLimitResponse_OVER_LIMIT, result[0].Code)
	assert.Equal(uint32(0), result[0].LimitRemaining)
	assert.Equal(pb.RateLimitResponse_OK, result[1].Code)
	assert.Equal(uint32(6), result[1].LimitRemaining)
	assert.Equal(pb.RateLimitResponse_OK, result[2].Code)
	assert.Equal(uint32(0), result[2].LimitRemaining)
	assert.Equal(pb.RateLimitResponse_OK, result[3].Code)
	assert.Equal(uint32(7), result[3].LimitRemaining)
	assert.Equal(pb.RateLimitResponse_OVER_LIMIT, result[4].Code)
	assert.Equal(uint32(0), result[4].LimitRemaining)

	_, err := localCache.Get([]byte("domain_trip_val_1234"))
	assert.NoError(err)
	assert.Equal(uint64(3), limits[0].Stats.TotalHits.Value())
	assert.Equal(uint64(3), limits[0].Stats.OverLimit.Value())
	assert.Equal(uint64(2), limits[2].Stats.TotalNegativeHits.Value())

	// Explicit CHECK_AND_CONSUME matches DEFAULT behavior (reads and honors localCache).
	timeSource.EXPECT().UnixNow().Return(int64(1234)).MaxTimes(3)
	cacRequest := common.NewRateLimitRequest("domain", [][][2]string{{{"trip", "val"}}}, 1)
	cacRequest.QuotaMode = pb.QuotaMode_CHECK_AND_CONSUME
	cacLimit := config.NewRateLimit(10, pb.RateLimitResponse_RateLimit_SECOND, sm.NewStats("trip_cac"), false, false, false, "", nil, false)
	cacResult := cache.DoLimit(context.Background(), cacRequest, []*config.RateLimit{cacLimit})
	cache.Flush()

	assert.Equal(pb.RateLimitResponse_OVER_LIMIT, cacResult[0].Code)
	assert.Equal(uint32(0), cacResult[0].LimitRemaining)
	assert.Equal(uint64(1), cacLimit.Stats.OverLimitWithLocalCache.Value())
}

// A refund that is predicted to bring the counter back under the limit must clear
// the over-limit entry in the local cache, so that a later CHECK reads the counter.
func TestMemcachedQuotaModeRefundEvictsLocalCache(t *testing.T) {
	assert := assert.New(t)
	controller := gomock.NewController(t)
	defer controller.Finish()

	timeSource := mock_utils.NewMockTimeSource(controller)
	client := mock_memcached.NewMockClient(controller)
	statsStore := stats.NewStore(stats.NewNullSink(), false)
	sm := mockstats.NewMockStatManager(statsStore)
	localCache := freecache.NewCache(1024 * 1024)
	cache := memcached.NewRateLimitCacheImpl(client, timeSource, nil, 0, localCache, sm, 0.8, "", false, time.Thursday, 0)

	// Both keys were marked over the limit by an earlier overshoot.
	assert.NoError(localCache.Set([]byte("domain_a_val_1234"), []byte{}, 60))
	assert.NoError(localCache.Set([]byte("domain_b_val_1234"), []byte{}, 60))

	descriptors := [][][2]string{{{"a", "val"}}, {{"b", "val"}}}
	limits := []*config.RateLimit{
		config.NewRateLimit(10, pb.RateLimitResponse_RateLimit_SECOND, sm.NewStats("a_val"), false, false, false, "", nil, false),
		config.NewRateLimit(10, pb.RateLimitResponse_RateLimit_SECOND, sm.NewStats("b_val"), false, false, false, "", nil, false),
	}

	// The refund brings key a to 8, under the limit, and leaves key b at 13.
	timeSource.EXPECT().UnixNow().Return(int64(1234)).AnyTimes()
	client.EXPECT().GetMulti([]string{"domain_a_val_1234", "domain_b_val_1234"}).Return(
		getMultiResult(map[string]int{"domain_a_val_1234": 13, "domain_b_val_1234": 15}), nil,
	)
	client.EXPECT().Decrement("domain_a_val_1234", uint64(5)).Return(uint64(8), nil)
	client.EXPECT().Decrement("domain_b_val_1234", uint64(2)).Return(uint64(13), nil)

	refund := common.NewRateLimitRequestWithNegativeHits("domain", descriptors, []uint64{5, 2}, []bool{true, true})
	refund.QuotaMode = pb.QuotaMode_CONSUME
	result := cache.DoLimit(context.Background(), refund, limits)
	cache.Flush()

	assert.Equal(pb.RateLimitResponse_OK, result[0].Code)
	assert.Equal(uint32(2), result[0].LimitRemaining)
	assert.Equal(pb.RateLimitResponse_OK, result[1].Code)
	assert.Equal(uint32(0), result[1].LimitRemaining)
	_, err := localCache.Get([]byte("domain_a_val_1234"))
	assert.Error(err)
	_, err = localCache.Get([]byte("domain_b_val_1234"))
	assert.NoError(err)

	// CHECK reads key a from memcached and answers key b from the local cache.
	client.EXPECT().GetMulti([]string{"domain_a_val_1234"}).Return(
		getMultiResult(map[string]int{"domain_a_val_1234": 8}), nil,
	)
	check := common.NewRateLimitRequestWithPerDescriptorHitsAddend("domain", descriptors, []uint64{1, 1})
	check.QuotaMode = pb.QuotaMode_CHECK
	result = cache.DoLimit(context.Background(), check, limits)
	cache.Flush()

	assert.Equal(pb.RateLimitResponse_OK, result[0].Code)
	assert.Equal(uint32(2), result[0].LimitRemaining)
	assert.Equal(pb.RateLimitResponse_OVER_LIMIT, result[1].Code)
	assert.Equal(uint32(0), result[1].LimitRemaining)
}

func TestMemcachedQuotaModeCheckEdgeCases(t *testing.T) {
	assert := assert.New(t)
	controller := gomock.NewController(t)
	defer controller.Finish()

	timeSource := mock_utils.NewMockTimeSource(controller)
	client := mock_memcached.NewMockClient(controller)
	statsStore := stats.NewStore(stats.NewNullSink(), false)
	sm := mockstats.NewMockStatManager(statsStore)
	localCache := freecache.NewCache(1024 * 1024)
	cache := memcached.NewRateLimitCacheImpl(client, timeSource, nil, 0, localCache, sm, 0.8, "", false, time.Thursday, 0)

	assert.NoError(localCache.Set([]byte("domain_shadow_val_1234"), []byte{}, 60))

	timeSource.EXPECT().UnixNow().Return(int64(1234)).AnyTimes()
	// The memcached backend fails open: a failed read counts as an empty counter.
	// CHECK follows the other modes here, and it still schedules no write.
	client.EXPECT().GetMulti([]string{"domain_key_value_1234"}).Return(nil, memcache.ErrNoServers)

	request := common.NewRateLimitRequestWithPerDescriptorHitsAddend(
		"domain",
		[][][2]string{
			{{"unmatched", "val"}},
			{{"shadow", "val"}},
			{{"key", "value"}},
		},
		[]uint64{1, 1, 2},
	)
	request.QuotaMode = pb.QuotaMode_CHECK
	limits := []*config.RateLimit{
		nil,
		config.NewRateLimit(10, pb.RateLimitResponse_RateLimit_SECOND, sm.NewStats("shadow_val"), false, true, false, "", nil, false),
		config.NewRateLimit(10, pb.RateLimitResponse_RateLimit_SECOND, sm.NewStats("key_value"), false, false, false, "", nil, false),
	}

	result := cache.DoLimit(context.Background(), request, limits)
	cache.Flush()

	// A descriptor without a limit is OK and carries no limit.
	assert.Equal(pb.RateLimitResponse_OK, result[0].Code)
	assert.Nil(result[0].CurrentLimit)
	// Shadow mode rewrites the local cache hit to OK without counting it.
	assert.Equal(pb.RateLimitResponse_OK, result[1].Code)
	assert.Equal(uint32(0), result[1].LimitRemaining)
	assert.Equal(uint64(0), limits[1].Stats.ShadowMode.Value())
	assert.Equal(uint64(0), limits[1].Stats.OverLimitWithLocalCache.Value())
	assert.Equal(pb.RateLimitResponse_OK, result[2].Code)
	assert.Equal(uint32(10), result[2].LimitRemaining)
}

func TestMemcachedZeroLimitSkipsBackend(t *testing.T) {
	assert := assert.New(t)
	controller := gomock.NewController(t)
	defer controller.Finish()

	// No calls to memcached are expected.
	timeSource := mock_utils.NewMockTimeSource(controller)
	client := mock_memcached.NewMockClient(controller)
	statsStore := stats.NewStore(stats.NewNullSink(), false)
	sm := mockstats.NewMockStatManager(statsStore)
	localCache := freecache.NewCache(100)
	cache := memcached.NewRateLimitCacheImpl(client, timeSource, nil, 0, localCache, sm, 0.8, "", false, time.Thursday, 0)

	timeSource.EXPECT().UnixNow().Return(int64(1000000)).AnyTimes()
	request := common.NewRateLimitRequest("domain", [][][2]string{{{"key", "value"}}}, 1)
	limits := []*config.RateLimit{
		config.NewRateLimit(0, pb.RateLimitResponse_RateLimit_HOUR, sm.NewStats("key_value"), false, false, false, "", nil, false),
	}

	assert.Equal(
		[]*pb.RateLimitResponse_DescriptorStatus{
			{Code: pb.RateLimitResponse_OVER_LIMIT, CurrentLimit: limits[0].Limit, LimitRemaining: 0, DurationUntilReset: utils.CalculateReset(&limits[0].Limit.Unit, timeSource, false, time.Thursday, 0)},
		},
		cache.DoLimit(context.Background(), request, limits),
	)
	cache.Flush()

	assert.Equal(uint64(1), limits[0].Stats.TotalHits.Value())
	assert.Equal(uint64(1), limits[0].Stats.OverLimit.Value())
	assert.Equal(uint64(0), limits[0].Stats.OverLimitWithLocalCache.Value())
	assert.Equal(int64(0), localCache.EntryCount())
}

func TestMemcachedZeroLimitWithOtherDescriptor(t *testing.T) {
	assert := assert.New(t)
	controller := gomock.NewController(t)
	defer controller.Finish()

	timeSource := mock_utils.NewMockTimeSource(controller)
	client := mock_memcached.NewMockClient(controller)
	statsStore := stats.NewStore(stats.NewNullSink(), false)
	sm := mockstats.NewMockStatManager(statsStore)
	cache := memcached.NewRateLimitCacheImpl(client, timeSource, nil, 0, nil, sm, 0.8, "", false, time.Thursday, 0)

	// Only the key with a non-zero limit is fetched and incremented.
	timeSource.EXPECT().UnixNow().Return(int64(1000000)).AnyTimes()
	client.EXPECT().GetMulti([]string{"domain_key4_value4_997200"}).Return(
		getMultiResult(map[string]int{"domain_key4_value4_997200": 4}), nil,
	)
	client.EXPECT().Increment("domain_key4_value4_997200", uint64(1)).Return(uint64(5), nil)

	request := common.NewRateLimitRequest("domain", [][][2]string{{{"key4", "value4"}}, {{"key5", "value5"}}}, 1)
	limits := []*config.RateLimit{
		config.NewRateLimit(15, pb.RateLimitResponse_RateLimit_HOUR, sm.NewStats("key4_value4"), false, false, false, "", nil, false),
		config.NewRateLimit(0, pb.RateLimitResponse_RateLimit_HOUR, sm.NewStats("key5_value5"), false, false, false, "", nil, false),
	}

	assert.Equal(
		[]*pb.RateLimitResponse_DescriptorStatus{
			{Code: pb.RateLimitResponse_OK, CurrentLimit: limits[0].Limit, LimitRemaining: 10, DurationUntilReset: utils.CalculateReset(&limits[0].Limit.Unit, timeSource, false, time.Thursday, 0)},
			{Code: pb.RateLimitResponse_OVER_LIMIT, CurrentLimit: limits[1].Limit, LimitRemaining: 0, DurationUntilReset: utils.CalculateReset(&limits[1].Limit.Unit, timeSource, false, time.Thursday, 0)},
		},
		cache.DoLimit(context.Background(), request, limits),
	)
	cache.Flush()

	assert.Equal(uint64(1), limits[1].Stats.OverLimit.Value())
}

func TestMemcachedZeroLimitCheckOnlyAndShadowMode(t *testing.T) {
	assert := assert.New(t)
	controller := gomock.NewController(t)
	defer controller.Finish()

	// No calls to memcached are expected.
	timeSource := mock_utils.NewMockTimeSource(controller)
	client := mock_memcached.NewMockClient(controller)
	statsStore := stats.NewStore(stats.NewNullSink(), false)
	sm := mockstats.NewMockStatManager(statsStore)
	cache := memcached.NewRateLimitCacheImpl(client, timeSource, nil, 0, nil, sm, 0.8, "", false, time.Thursday, 0)

	timeSource.EXPECT().UnixNow().Return(int64(1000000)).AnyTimes()
	request := common.NewRateLimitRequestWithPerDescriptorHitsAddend("domain", [][][2]string{{{"key4", "value4"}}, {{"key5", "value5"}}}, []uint64{0, 2})
	limits := []*config.RateLimit{
		config.NewRateLimit(0, pb.RateLimitResponse_RateLimit_HOUR, sm.NewStats("key4_value4"), false, false, false, "", nil, false),
		config.NewRateLimit(0, pb.RateLimitResponse_RateLimit_HOUR, sm.NewStats("key5_value5"), false, true, false, "", nil, false),
	}

	result := cache.DoLimit(context.Background(), request, limits)
	cache.Flush()

	assert.Equal(pb.RateLimitResponse_OVER_LIMIT, result[0].Code)
	assert.Equal(uint64(0), limits[0].Stats.OverLimit.Value())
	assert.Equal(pb.RateLimitResponse_OK, result[1].Code)
	assert.Equal(uint64(2), limits[1].Stats.OverLimit.Value())
	assert.Equal(uint64(2), limits[1].Stats.ShadowMode.Value())
}

func TestMemcachedZeroLimitNegativeHitsStillGoToBackend(t *testing.T) {
	assert := assert.New(t)
	controller := gomock.NewController(t)
	defer controller.Finish()

	timeSource := mock_utils.NewMockTimeSource(controller)
	client := mock_memcached.NewMockClient(controller)
	statsStore := stats.NewStore(stats.NewNullSink(), false)
	sm := mockstats.NewMockStatManager(statsStore)
	cache := memcached.NewRateLimitCacheImpl(client, timeSource, nil, 0, nil, sm, 0.8, "", false, time.Thursday, 0)

	timeSource.EXPECT().UnixNow().Return(int64(1234)).AnyTimes()
	client.EXPECT().GetMulti([]string{"domain_key_value_1234"}).Return(
		getMultiResult(map[string]int{"domain_key_value_1234": 2}), nil,
	)
	client.EXPECT().Decrement("domain_key_value_1234", uint64(2)).Return(uint64(0), nil)

	request := common.NewRateLimitRequestWithNegativeHits(
		"domain", [][][2]string{{{"key", "value"}}}, []uint64{2}, []bool{true})
	limits := []*config.RateLimit{config.NewRateLimit(0, pb.RateLimitResponse_RateLimit_SECOND, sm.NewStats("key_value"), false, false, false, "", nil, false)}

	result := cache.DoLimit(context.Background(), request, limits)
	cache.Flush()

	assert.Equal(pb.RateLimitResponse_OK, result[0].Code)
	assert.Equal(uint64(2), limits[0].Stats.TotalNegativeHits.Value())
	assert.Equal(uint64(0), limits[0].Stats.OverLimit.Value())
}

func TestMemcachedZeroLimitQuotaModeCheckSkipsBackend(t *testing.T) {
	assert := assert.New(t)
	controller := gomock.NewController(t)
	defer controller.Finish()

	// No calls to memcached are expected.
	timeSource := mock_utils.NewMockTimeSource(controller)
	client := mock_memcached.NewMockClient(controller)
	statsStore := stats.NewStore(stats.NewNullSink(), false)
	sm := mockstats.NewMockStatManager(statsStore)
	cache := memcached.NewRateLimitCacheImpl(client, timeSource, nil, 0, nil, sm, 0.8, "", false, time.Thursday, 0)

	timeSource.EXPECT().UnixNow().Return(int64(1000000)).AnyTimes()
	request := common.NewRateLimitRequestWithPerDescriptorHitsAddend("domain", [][][2]string{{{"key", "value"}}, {{"zero", "hits"}}, {{"shadow", "value"}}}, []uint64{1, 0, 1})
	request.QuotaMode = pb.QuotaMode_CHECK
	limits := []*config.RateLimit{
		config.NewRateLimit(0, pb.RateLimitResponse_RateLimit_HOUR, sm.NewStats("key_value"), false, false, false, "", nil, false),
		config.NewRateLimit(0, pb.RateLimitResponse_RateLimit_HOUR, sm.NewStats("zero_hits"), false, false, false, "", nil, false),
		config.NewRateLimit(0, pb.RateLimitResponse_RateLimit_HOUR, sm.NewStats("shadow_value"), false, true, false, "", nil, false),
	}

	result := cache.DoLimit(context.Background(), request, limits)
	cache.Flush()

	assert.Equal(pb.RateLimitResponse_OVER_LIMIT, result[0].Code)
	assert.Equal(pb.RateLimitResponse_OVER_LIMIT, result[1].Code)
	assert.Equal(pb.RateLimitResponse_OK, result[2].Code)
	// CHECK does not change the stats.
	for i, limit := range limits {
		assert.Equal(limit.Limit, result[i].CurrentLimit)
		assert.Equal(uint32(0), result[i].LimitRemaining)
		assert.Equal(uint64(0), limit.Stats.TotalHits.Value())
		assert.Equal(uint64(0), limit.Stats.OverLimit.Value())
		assert.Equal(uint64(0), limit.Stats.ShadowMode.Value())
	}
}

func TestMemcachedZeroLimitQuotaModeConsumeSkipsBackend(t *testing.T) {
	assert := assert.New(t)
	controller := gomock.NewController(t)
	defer controller.Finish()

	timeSource := mock_utils.NewMockTimeSource(controller)
	client := mock_memcached.NewMockClient(controller)
	statsStore := stats.NewStore(stats.NewNullSink(), false)
	sm := mockstats.NewMockStatManager(statsStore)
	cache := memcached.NewRateLimitCacheImpl(client, timeSource, nil, 0, nil, sm, 0.8, "", false, time.Thursday, 0)

	// Only the key with a non-zero limit is sent to memcached.
	timeSource.EXPECT().UnixNow().Return(int64(1000000)).AnyTimes()
	client.EXPECT().GetMulti([]string{"domain_other_value_997200"}).Return(
		getMultiResult(map[string]int{"domain_other_value_997200": 2}), nil,
	)
	client.EXPECT().Increment("domain_other_value_997200", uint64(3)).Return(uint64(5), nil)

	request := common.NewRateLimitRequestWithPerDescriptorHitsAddend("domain", [][][2]string{{{"key", "value"}}, {{"zero", "hits"}}, {{"other", "value"}}}, []uint64{2, 0, 3})
	request.QuotaMode = pb.QuotaMode_CONSUME
	limits := []*config.RateLimit{
		config.NewRateLimit(0, pb.RateLimitResponse_RateLimit_HOUR, sm.NewStats("key_value"), false, false, false, "", nil, false),
		config.NewRateLimit(0, pb.RateLimitResponse_RateLimit_HOUR, sm.NewStats("zero_hits"), false, false, false, "", nil, false),
		config.NewRateLimit(10, pb.RateLimitResponse_RateLimit_HOUR, sm.NewStats("other_value"), false, false, false, "", nil, false),
	}

	result := cache.DoLimit(context.Background(), request, limits)
	cache.Flush()

	assert.Equal(pb.RateLimitResponse_OVER_LIMIT, result[0].Code)
	assert.Equal(uint64(2), limits[0].Stats.TotalHits.Value())
	assert.Equal(uint64(2), limits[0].Stats.OverLimit.Value())
	assert.Equal(pb.RateLimitResponse_OVER_LIMIT, result[1].Code)
	assert.Equal(uint64(0), limits[1].Stats.OverLimit.Value())
	assert.Equal(pb.RateLimitResponse_OK, result[2].Code)
	assert.Equal(uint32(5), result[2].LimitRemaining)
}
