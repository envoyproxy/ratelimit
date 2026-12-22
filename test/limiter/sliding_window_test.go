package limiter

import (
	"strconv"
	"testing"
	"time"

	"github.com/coocood/freecache"
	pb "github.com/envoyproxy/go-control-plane/envoy/service/ratelimit/v3"
	"github.com/golang/mock/gomock"
	stats "github.com/lyft/gostats"
	"github.com/stretchr/testify/assert"

	"github.com/envoyproxy/ratelimit/src/config"
	"github.com/envoyproxy/ratelimit/src/limiter"
	ratelimitstats "github.com/envoyproxy/ratelimit/src/stats"
	"github.com/envoyproxy/ratelimit/src/utils"
	"github.com/envoyproxy/ratelimit/test/common"
	mockstats "github.com/envoyproxy/ratelimit/test/mocks/stats"
	mock_utils "github.com/envoyproxy/ratelimit/test/mocks/utils"
)

func slidingWindow(elapsed int64, previousHits uint64) *limiter.SlidingWindow {
	return &limiter.SlidingWindow{Limit: 10, PreviousHits: previousHits, Elapsed: elapsed, Length: 60}
}

func TestSlidingWindowCarried(t *testing.T) {
	assert := assert.New(t)

	// The previous window counts in full at the start and not at all at the end.
	assert.Equal(uint64(10), slidingWindow(0, 10).Carried())
	assert.Equal(uint64(5), slidingWindow(30, 10).Carried())
	assert.Equal(uint64(0), slidingWindow(60, 10).Carried())
	// Fractions round down.
	assert.Equal(uint64(2), slidingWindow(45, 10).Carried())
	// A previous counter above the limit is capped at the limit.
	assert.Equal(uint64(5), slidingWindow(30, 1000).Carried())
	assert.Equal(uint64(0), slidingWindow(30, 0).Carried())
	// A fixed window has no sliding window and carries nothing.
	assert.Equal(uint64(0), (*limiter.SlidingWindow)(nil).Carried())
}

func TestSlidingWindowSecondsUntilRoom(t *testing.T) {
	assert := assert.New(t)

	// 10 carried at the start: one of them has to slide out.
	assert.Equal(int64(1), slidingWindow(0, 10).SecondsUntilRoom(0))
	// 5 hits in the current window leave room once only 4 are carried.
	assert.Equal(int64(31), slidingWindow(0, 10).SecondsUntilRoom(5))
	assert.Equal(int64(11), slidingWindow(20, 10).SecondsUntilRoom(5))
	// The current window alone is at the limit: no room before it ends, nor at the start of the
	// next window, which carries the whole limit.
	assert.Equal(int64(61), slidingWindow(0, 10).SecondsUntilRoom(10))
	assert.Equal(int64(16), slidingWindow(45, 0).SecondsUntilRoom(12))
	// Never less than a second.
	assert.Equal(int64(1), slidingWindow(60, 0).SecondsUntilRoom(10))

	// The result is the first second at which one more hit fits.
	for elapsed := int64(0); elapsed < 60; elapsed++ {
		for current := uint64(0); current < 10; current++ {
			if current+slidingWindow(elapsed, 10).Carried() < 10 {
				continue
			}
			untilRoom := slidingWindow(elapsed, 10).SecondsUntilRoom(current)
			assert.LessOrEqual(current+slidingWindow(elapsed+untilRoom, 10).Carried()+1, uint64(10))
			assert.Greater(current+slidingWindow(elapsed+untilRoom-1, 10).Carried()+1, uint64(10))
		}
	}

	// The same holds across the boundary, when the current window becomes the previous one.
	for elapsed := int64(0); elapsed < 60; elapsed++ {
		untilRoom := slidingWindow(elapsed, 0).SecondsUntilRoom(10)
		assert.LessOrEqual(slidingWindow(elapsed+untilRoom-60, 10).Carried()+1, uint64(10))
		assert.Greater(slidingWindow(elapsed+untilRoom-61, 10).Carried()+1, uint64(10))
	}
}

func newSlidingLimit(sm ratelimitstats.Manager, requestsPerUnit uint32, unit pb.RateLimitResponse_RateLimit_Unit) *config.RateLimit {
	limit := config.NewRateLimit(requestsPerUnit, unit, sm.NewStats("key_value"), false, false, false, "", nil, false)
	limit.Algorithm = config.AlgorithmSlidingWindow
	return limit
}

func TestGenerateCacheKeysSlidingWindow(t *testing.T) {
	assert := assert.New(t)
	controller := gomock.NewController(t)
	defer controller.Finish()
	timeSource := mock_utils.NewMockTimeSource(controller)
	timeSource.EXPECT().UnixNow().Return(int64(1234)).AnyTimes()
	sm := mockstats.NewMockStatManager(stats.NewStore(stats.NewNullSink(), false))
	baseRateLimit := limiter.NewBaseRateLimit(timeSource, nil, 0, nil, 0.8, "", sm, false, time.Thursday, 0)
	request := common.NewRateLimitRequest("domain", [][][2]string{{{"key", "value"}}}, 1)

	limits := []*config.RateLimit{newSlidingLimit(sm, 10, pb.RateLimitResponse_RateLimit_MINUTE)}
	cacheKeys := baseRateLimit.GenerateCacheKeys(request, limits, []utils.HitsAddend{{Value: 1}})
	// The current window's key is the fixed window key.
	assert.Equal("domain_key_value_1200", cacheKeys[0].Key)
	assert.Equal(&limiter.SlidingWindow{
		Limit:       10,
		PreviousKey: "domain_key_value_1140",
		Elapsed:     34,
		Length:      60,
		// Until the end of the next window.
		ExpirationSeconds: 86,
	}, cacheKeys[0].Sliding)

	// Fixed window limits are unchanged.
	limits[0].Algorithm = config.AlgorithmFixedWindow
	cacheKeys = baseRateLimit.GenerateCacheKeys(request, limits, []utils.HitsAddend{{Value: 1}})
	assert.Equal(limiter.CacheKey{Key: "domain_key_value_1200"}, cacheKeys[0])
	limits[0].Algorithm = config.AlgorithmDefault
	cacheKeys = baseRateLimit.GenerateCacheKeys(request, limits, []utils.HitsAddend{{Value: 1}})
	assert.Equal(limiter.CacheKey{Key: "domain_key_value_1200"}, cacheKeys[0])
}

func TestGenerateCacheKeysSlidingWindowDefaultAlgorithm(t *testing.T) {
	assert := assert.New(t)
	controller := gomock.NewController(t)
	defer controller.Finish()
	timeSource := mock_utils.NewMockTimeSource(controller)
	timeSource.EXPECT().UnixNow().Return(int64(1234)).AnyTimes()
	sm := mockstats.NewMockStatManager(stats.NewStore(stats.NewNullSink(), false))
	baseRateLimit := limiter.NewBaseRateLimit(timeSource, nil, 0, nil, 0.8, "", sm, false, time.Thursday, 0,
		limiter.WithDefaultAlgorithm(config.AlgorithmSlidingWindow))
	request := common.NewRateLimitRequest("domain", [][][2]string{{{"key", "value"}}}, 1)
	generate := func(algorithm config.Algorithm, unit pb.RateLimitResponse_RateLimit_Unit) limiter.CacheKey {
		limit := config.NewRateLimit(10, unit, sm.NewStats("key_value"), false, false, false, "", nil, false)
		limit.Algorithm = algorithm
		return baseRateLimit.GenerateCacheKeys(request, []*config.RateLimit{limit}, []utils.HitsAddend{{Value: 1}})[0]
	}

	// The default applies to limits that do not configure an algorithm.
	assert.NotNil(generate(config.AlgorithmDefault, pb.RateLimitResponse_RateLimit_MINUTE).Sliding)
	assert.Equal("domain_key_value_0", generate(config.AlgorithmDefault, pb.RateLimitResponse_RateLimit_HOUR).Sliding.PreviousKey)
	// A limit can still opt out.
	assert.Nil(generate(config.AlgorithmFixedWindow, pb.RateLimitResponse_RateLimit_MINUTE).Sliding)
	// SECOND limits always use a fixed window.
	assert.Nil(generate(config.AlgorithmDefault, pb.RateLimitResponse_RateLimit_SECOND).Sliding)
	assert.Nil(generate(config.AlgorithmSlidingWindow, pb.RateLimitResponse_RateLimit_SECOND).Sliding)
}

func TestGenerateCacheKeysSlidingWindowCalendarMonth(t *testing.T) {
	assert := assert.New(t)
	controller := gomock.NewController(t)
	defer controller.Finish()
	now := time.Date(2024, time.March, 15, 12, 0, 0, 0, time.UTC)
	timeSource := mock_utils.NewMockTimeSource(controller)
	timeSource.EXPECT().UnixNow().Return(now.Unix()).AnyTimes()
	sm := mockstats.NewMockStatManager(stats.NewStore(stats.NewNullSink(), false))
	baseRateLimit := limiter.NewBaseRateLimit(timeSource, nil, 0, nil, 0.8, "", sm, true, time.Thursday, 0)
	request := common.NewRateLimitRequest("domain", [][][2]string{{{"key", "value"}}}, 1)

	limits := []*config.RateLimit{newSlidingLimit(sm, 10, pb.RateLimitResponse_RateLimit_MONTH)}
	cacheKeys := baseRateLimit.GenerateCacheKeys(request, limits, []utils.HitsAddend{{Value: 1}})
	march := time.Date(2024, time.March, 1, 0, 0, 0, 0, time.UTC)
	assert.Equal("domain_key_value_"+unix(march), cacheKeys[0].Key)
	// The previous window is February, and the key outlives April.
	assert.Equal("domain_key_value_"+unix(time.Date(2024, time.February, 1, 0, 0, 0, 0, time.UTC)), cacheKeys[0].Sliding.PreviousKey)
	assert.Equal(int64(31*24*60*60), cacheKeys[0].Sliding.Length)
	assert.Equal(now.Unix()-march.Unix(), cacheKeys[0].Sliding.Elapsed)
	assert.Equal(time.Date(2024, time.May, 1, 0, 0, 0, 0, time.UTC).Unix()-now.Unix(), cacheKeys[0].Sliding.ExpirationSeconds)
}

func unix(t time.Time) string {
	return strconv.FormatInt(t.Unix(), 10)
}

func TestGetResponseStatusSlidingWindow(t *testing.T) {
	assert := assert.New(t)
	controller := gomock.NewController(t)
	defer controller.Finish()
	timeSource := mock_utils.NewMockTimeSource(controller)
	timeSource.EXPECT().UnixNow().Return(int64(1200)).AnyTimes()
	sm := mockstats.NewMockStatManager(stats.NewStore(stats.NewNullSink(), false))
	localCache := freecache.NewCache(100)
	baseRateLimit := limiter.NewBaseRateLimit(timeSource, nil, 0, localCache, 0.8, "", sm, false, time.Thursday, 0)
	limit := newSlidingLimit(sm, 10, pb.RateLimitResponse_RateLimit_MINUTE)
	cacheKey := limiter.CacheKey{Key: "key", Sliding: slidingWindow(30, 10)}

	// 5 of the previous window's 10 hits are carried: 3 + 1 + 5 leaves 1.
	limitInfo := limiter.NewRateLimitInfoForCacheKey(limit, cacheKey, 3, 4)
	responseStatus := baseRateLimit.GetResponseDescriptorStatus("key", limitInfo, false, 1)
	assert.Equal(pb.RateLimitResponse_OK, responseStatus.GetCode())
	assert.Equal(uint32(1), responseStatus.GetLimitRemaining())
	assert.Equal(uint64(1), limit.Stats.NearLimit.Value())
	assert.Equal(uint64(1), limit.Stats.WithinLimit.Value())
	assert.False(baseRateLimit.IsOverLimitWithLocalCache("key"))

	// 5 + 1 + 5 is over the limit, until only 4 hits are carried.
	limitInfo = limiter.NewRateLimitInfoForCacheKey(limit, cacheKey, 5, 6)
	responseStatus = baseRateLimit.GetResponseDescriptorStatus("key", limitInfo, false, 1)
	assert.Equal(pb.RateLimitResponse_OVER_LIMIT, responseStatus.GetCode())
	assert.Equal(uint32(0), responseStatus.GetLimitRemaining())
	assert.Equal(int64(1), responseStatus.GetDurationUntilReset().GetSeconds())
	assert.Equal(uint64(1), limit.Stats.OverLimit.Value())

	// The local cache holds the key only until the limit has room again, and reports that time.
	ttl, err := localCache.TTL([]byte("key"))
	assert.NoError(err)
	assert.Equal(uint32(1), ttl)
	limitInfo = limiter.NewRateLimitInfoForCacheKey(limit, cacheKey, 0, 0)
	responseStatus = baseRateLimit.GetResponseDescriptorStatus("key", limitInfo, true, 1)
	assert.Equal(pb.RateLimitResponse_OVER_LIMIT, responseStatus.GetCode())
	assert.Equal(int64(1), responseStatus.GetDurationUntilReset().GetSeconds())

	// Hits that cannot have been let through are rejected hits of concurrent requests, which
	// take them back: at the start of the window all 10 hits are carried, and one slides out.
	limitInfo = limiter.NewRateLimitInfoForCacheKey(limit, limiter.CacheKey{Key: "concurrent", Sliding: slidingWindow(0, 10)}, 9, 10)
	responseStatus = baseRateLimit.GetResponseDescriptorStatus("concurrent", limitInfo, false, 1)
	assert.Equal(pb.RateLimitResponse_OVER_LIMIT, responseStatus.GetCode())
	assert.Equal(int64(1), responseStatus.GetDurationUntilReset().GetSeconds())
	ttl, err = localCache.TTL([]byte("concurrent"))
	assert.NoError(err)
	assert.Equal(uint32(1), ttl)

	// A rejected addend is taken back in full. While a single hit still fits, the key is not
	// over the limit in the local cache.
	limitInfo = limiter.NewRateLimitInfoForCacheKey(limit, limiter.CacheKey{Key: "addend", Sliding: slidingWindow(30, 0)}, 5, 11)
	responseStatus = baseRateLimit.GetResponseDescriptorStatus("addend", limitInfo, false, 6)
	assert.Equal(pb.RateLimitResponse_OVER_LIMIT, responseStatus.GetCode())
	assert.False(baseRateLimit.IsOverLimitWithLocalCache("addend"))
	// With no room for a single hit, it is.
	limitInfo = limiter.NewRateLimitInfoForCacheKey(limit, limiter.CacheKey{Key: "addend", Sliding: slidingWindow(30, 0)}, 10, 16)
	responseStatus = baseRateLimit.GetResponseDescriptorStatus("addend", limitInfo, false, 6)
	assert.Equal(pb.RateLimitResponse_OVER_LIMIT, responseStatus.GetCode())
	assert.Equal(int64(31), responseStatus.GetDurationUntilReset().GetSeconds())
	assert.True(baseRateLimit.IsOverLimitWithLocalCache("addend"))

	// A fixed window keeps reporting the end of the window.
	limit.Algorithm = config.AlgorithmFixedWindow
	limitInfo = limiter.NewRateLimitInfoForCacheKey(limit, limiter.CacheKey{Key: "fixed"}, 10, 11)
	responseStatus = baseRateLimit.GetResponseDescriptorStatus("fixed", limitInfo, false, 1)
	assert.Equal(pb.RateLimitResponse_OVER_LIMIT, responseStatus.GetCode())
	assert.Equal(int64(60), responseStatus.GetDurationUntilReset().GetSeconds())
	ttl, err = localCache.TTL([]byte("fixed"))
	assert.NoError(err)
	assert.Equal(uint32(60), ttl)
}
