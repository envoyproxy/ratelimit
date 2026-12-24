package limiter

import (
	"math"
	"math/rand"
	"strconv"
	"testing"
	"time"

	mockstats "github.com/envoyproxy/ratelimit/test/mocks/stats"

	"github.com/coocood/freecache"
	pb "github.com/envoyproxy/go-control-plane/envoy/service/ratelimit/v3"
	"github.com/golang/mock/gomock"
	stats "github.com/lyft/gostats"
	"github.com/stretchr/testify/assert"

	"github.com/envoyproxy/ratelimit/src/config"
	"github.com/envoyproxy/ratelimit/src/limiter"
	"github.com/envoyproxy/ratelimit/src/utils"
	"github.com/envoyproxy/ratelimit/test/common"
	mock_utils "github.com/envoyproxy/ratelimit/test/mocks/utils"
)

func TestGenerateCacheKeys(t *testing.T) {
	assert := assert.New(t)
	controller := gomock.NewController(t)
	defer controller.Finish()
	timeSource := mock_utils.NewMockTimeSource(controller)
	jitterSource := mock_utils.NewMockJitterRandSource(controller)
	statsStore := stats.NewStore(stats.NewNullSink(), false)
	sm := mockstats.NewMockStatManager(statsStore)
	timeSource.EXPECT().UnixNow().Return(int64(1234))
	baseRateLimit := limiter.NewBaseRateLimit(timeSource, rand.New(jitterSource), 3600, nil, 0.8, "", sm, false, time.Thursday, 0)
	request := common.NewRateLimitRequest("domain", [][][2]string{{{"key", "value"}}}, 1)
	limits := []*config.RateLimit{config.NewRateLimit(10, pb.RateLimitResponse_RateLimit_SECOND, sm.NewStats("key_value"), false, false, false, "", nil, false)}
	assert.Equal(uint64(0), limits[0].Stats.TotalHits.Value())
	cacheKeys := baseRateLimit.GenerateCacheKeys(request, limits, []utils.HitsAddend{{Value: 1}})
	assert.Equal(1, len(cacheKeys))
	assert.Equal("domain_key_value_1234", cacheKeys[0].Key)
	assert.Equal(uint64(1), limits[0].Stats.TotalHits.Value())
}

func TestGenerateCacheKeysNegativeHits(t *testing.T) {
	assert := assert.New(t)
	controller := gomock.NewController(t)
	defer controller.Finish()
	timeSource := mock_utils.NewMockTimeSource(controller)
	jitterSource := mock_utils.NewMockJitterRandSource(controller)
	statsStore := stats.NewStore(stats.NewNullSink(), false)
	sm := mockstats.NewMockStatManager(statsStore)
	timeSource.EXPECT().UnixNow().Return(int64(1234))
	baseRateLimit := limiter.NewBaseRateLimit(timeSource, rand.New(jitterSource), 3600, nil, 0.8, "", sm, false, time.Thursday, 0)
	request := common.NewRateLimitRequest("domain", [][][2]string{{{"key", "value"}}}, 1)
	limits := []*config.RateLimit{config.NewRateLimit(10, pb.RateLimitResponse_RateLimit_SECOND, sm.NewStats("key_value"), false, false, false, "", nil, false)}
	assert.Equal(uint64(0), limits[0].Stats.TotalHits.Value())
	assert.Equal(uint64(0), limits[0].Stats.TotalNegativeHits.Value())

	cacheKeys := baseRateLimit.GenerateCacheKeys(request, limits, []utils.HitsAddend{{Value: 3, IsNegative: true}})
	assert.Equal(1, len(cacheKeys))
	assert.Equal("domain_key_value_1234", cacheKeys[0].Key)
	// TotalHits should NOT be incremented for negative hits.
	assert.Equal(uint64(0), limits[0].Stats.TotalHits.Value())
	// TotalNegativeHits should be incremented.
	assert.Equal(uint64(3), limits[0].Stats.TotalNegativeHits.Value())
}

func TestGenerateCacheKeysPrefix(t *testing.T) {
	assert := assert.New(t)
	controller := gomock.NewController(t)
	defer controller.Finish()
	timeSource := mock_utils.NewMockTimeSource(controller)
	jitterSource := mock_utils.NewMockJitterRandSource(controller)
	statsStore := stats.NewStore(stats.NewNullSink(), false)
	sm := mockstats.NewMockStatManager(statsStore)
	timeSource.EXPECT().UnixNow().Return(int64(1234))
	baseRateLimit := limiter.NewBaseRateLimit(timeSource, rand.New(jitterSource), 3600, nil, 0.8, "prefix:", sm, false, time.Thursday, 0)
	request := common.NewRateLimitRequest("domain", [][][2]string{{{"key", "value"}}}, 1)
	limits := []*config.RateLimit{config.NewRateLimit(10, pb.RateLimitResponse_RateLimit_SECOND, sm.NewStats("key_value"), false, false, false, "", nil, false)}
	assert.Equal(uint64(0), limits[0].Stats.TotalHits.Value())
	cacheKeys := baseRateLimit.GenerateCacheKeys(request, limits, []utils.HitsAddend{{Value: 1}})
	assert.Equal(1, len(cacheKeys))
	assert.Equal("prefix:domain_key_value_1234", cacheKeys[0].Key)
	assert.Equal(uint64(1), limits[0].Stats.TotalHits.Value())
}

func TestGenerateCacheKeysMonth(t *testing.T) {
	assert := assert.New(t)
	controller := gomock.NewController(t)
	defer controller.Finish()
	timeSource := mock_utils.NewMockTimeSource(controller)
	jitterSource := mock_utils.NewMockJitterRandSource(controller)
	statsStore := stats.NewStore(stats.NewNullSink(), false)
	sm := mockstats.NewMockStatManager(statsStore)
	baseRateLimit := limiter.NewBaseRateLimit(timeSource, rand.New(jitterSource), 3600, nil, 0.8, "", sm, true, time.Thursday, 0)
	request := common.NewRateLimitRequest("domain", [][][2]string{{{"key", "value"}}}, 1)
	limits := []*config.RateLimit{config.NewRateLimit(200, pb.RateLimitResponse_RateLimit_MONTH, sm.NewStats("key_value"), false, false, false, "", nil, false)}

	// 2024-01-01T00:00:00Z is the start of the January bucket.
	monthStart := time.Date(2024, time.January, 1, 0, 0, 0, 0, time.UTC).Unix()
	// 2024-01-31T23:59:59Z is still within January, so it must map to the same bucket.
	endOfJanuary := time.Date(2024, time.January, 31, 23, 59, 59, 0, time.UTC).Unix()
	// 2024-02-01T00:00:00Z is the start of the February bucket, and must differ.
	startOfFebruary := time.Date(2024, time.February, 1, 0, 0, 0, 0, time.UTC).Unix()

	timeSource.EXPECT().UnixNow().Return(monthStart)
	cacheKeysStart := baseRateLimit.GenerateCacheKeys(request, limits, []utils.HitsAddend{{Value: 1}})

	timeSource.EXPECT().UnixNow().Return(endOfJanuary)
	cacheKeysEndOfMonth := baseRateLimit.GenerateCacheKeys(request, limits, []utils.HitsAddend{{Value: 1}})

	timeSource.EXPECT().UnixNow().Return(startOfFebruary)
	cacheKeysNextMonth := baseRateLimit.GenerateCacheKeys(request, limits, []utils.HitsAddend{{Value: 1}})

	assert.Equal(cacheKeysStart[0].Key, cacheKeysEndOfMonth[0].Key)
	assert.NotEqual(cacheKeysStart[0].Key, cacheKeysNextMonth[0].Key)
	assert.Equal("domain_key_value_"+strconv.FormatInt(monthStart, 10), cacheKeysStart[0].Key)
	assert.Equal("domain_key_value_"+strconv.FormatInt(startOfFebruary, 10), cacheKeysNextMonth[0].Key)
}

func TestGenerateCacheKeysWeek(t *testing.T) {
	assert := assert.New(t)
	controller := gomock.NewController(t)
	defer controller.Finish()
	timeSource := mock_utils.NewMockTimeSource(controller)
	jitterSource := mock_utils.NewMockJitterRandSource(controller)
	statsStore := stats.NewStore(stats.NewNullSink(), false)
	sm := mockstats.NewMockStatManager(statsStore)
	baseRateLimit := limiter.NewBaseRateLimit(timeSource, rand.New(jitterSource), 3600, nil, 0.8, "", sm, false, time.Monday, 0)
	request := common.NewRateLimitRequest("domain", [][][2]string{{{"key", "value"}}}, 1)
	limits := []*config.RateLimit{config.NewRateLimit(200, pb.RateLimitResponse_RateLimit_WEEK, sm.NewStats("key_value"), false, false, false, "", nil, false)}

	// 2026-01-14T12:00:00Z (Wednesday) must map to the start of its window, the
	// previous Monday 2026-01-12T00:00:00Z. Boundary behaviour is covered by
	// TestWeekStartUnix.
	timeSource.EXPECT().UnixNow().Return(time.Date(2026, time.January, 14, 12, 0, 0, 0, time.UTC).Unix())
	cacheKeys := baseRateLimit.GenerateCacheKeys(request, limits, []utils.HitsAddend{{Value: 1}})

	weekStart := time.Date(2026, time.January, 12, 0, 0, 0, 0, time.UTC).Unix()
	assert.Equal("domain_key_value_"+strconv.FormatInt(weekStart, 10), cacheKeys[0].Key)
}

func TestGenerateCacheKeysYear(t *testing.T) {
	assert := assert.New(t)
	controller := gomock.NewController(t)
	defer controller.Finish()
	timeSource := mock_utils.NewMockTimeSource(controller)
	jitterSource := mock_utils.NewMockJitterRandSource(controller)
	statsStore := stats.NewStore(stats.NewNullSink(), false)
	sm := mockstats.NewMockStatManager(statsStore)
	baseRateLimit := limiter.NewBaseRateLimit(timeSource, rand.New(jitterSource), 3600, nil, 0.8, "", sm, false, time.Thursday, time.April)
	request := common.NewRateLimitRequest("domain", [][][2]string{{{"key", "value"}}}, 1)
	limits := []*config.RateLimit{config.NewRateLimit(200, pb.RateLimitResponse_RateLimit_YEAR, sm.NewStats("key_value"), false, false, false, "", nil, false)}

	// 2026-04-01T00:00:00Z is the start of the year bucket for an April start.
	yearStart := time.Date(2026, time.April, 1, 0, 0, 0, 0, time.UTC).Unix()
	// 2027-03-31T23:59:59Z is still within that year, so it must map to the same bucket.
	endOfYear := time.Date(2027, time.March, 31, 23, 59, 59, 0, time.UTC).Unix()
	// 2027-04-01T00:00:00Z is the start of the next year bucket, and must differ.
	nextYearStart := time.Date(2027, time.April, 1, 0, 0, 0, 0, time.UTC).Unix()

	timeSource.EXPECT().UnixNow().Return(yearStart)
	cacheKeysStart := baseRateLimit.GenerateCacheKeys(request, limits, []utils.HitsAddend{{Value: 1}})

	timeSource.EXPECT().UnixNow().Return(endOfYear)
	cacheKeysEndOfYear := baseRateLimit.GenerateCacheKeys(request, limits, []utils.HitsAddend{{Value: 1}})

	timeSource.EXPECT().UnixNow().Return(nextYearStart)
	cacheKeysNextYear := baseRateLimit.GenerateCacheKeys(request, limits, []utils.HitsAddend{{Value: 1}})

	assert.Equal(cacheKeysStart[0].Key, cacheKeysEndOfYear[0].Key)
	assert.Equal("domain_key_value_"+strconv.FormatInt(yearStart, 10), cacheKeysStart[0].Key)
	assert.Equal("domain_key_value_"+strconv.FormatInt(nextYearStart, 10), cacheKeysNextYear[0].Key)
}

func TestGenerateCacheKeysYearDisabledUsesLegacyDivider(t *testing.T) {
	assert := assert.New(t)
	controller := gomock.NewController(t)
	defer controller.Finish()
	timeSource := mock_utils.NewMockTimeSource(controller)
	jitterSource := mock_utils.NewMockJitterRandSource(controller)
	statsStore := stats.NewStore(stats.NewNullSink(), false)
	sm := mockstats.NewMockStatManager(statsStore)
	baseRateLimit := limiter.NewBaseRateLimit(timeSource, rand.New(jitterSource), 3600, nil, 0.8, "", sm, true, time.Thursday, 0)
	request := common.NewRateLimitRequest("domain", [][][2]string{{{"key", "value"}}}, 1)
	limits := []*config.RateLimit{config.NewRateLimit(200, pb.RateLimitResponse_RateLimit_YEAR, sm.NewStats("key_value"), false, false, false, "", nil, false)}

	now := time.Date(2026, time.November, 16, 12, 0, 0, 0, time.UTC).Unix()
	timeSource.EXPECT().UnixNow().Return(now)
	cacheKeys := baseRateLimit.GenerateCacheKeys(request, limits, []utils.HitsAddend{{Value: 1}})

	const year = int64(60 * 60 * 24 * 365)
	assert.Equal("domain_key_value_"+strconv.FormatInt((now/year)*year, 10), cacheKeys[0].Key)
}

func TestGenerateCacheKeysWithShareThreshold(t *testing.T) {
	assert := assert.New(t)
	controller := gomock.NewController(t)
	defer controller.Finish()
	timeSource := mock_utils.NewMockTimeSource(controller)
	jitterSource := mock_utils.NewMockJitterRandSource(controller)
	statsStore := stats.NewStore(stats.NewNullSink(), false)
	sm := mockstats.NewMockStatManager(statsStore)
	timeSource.EXPECT().UnixNow().Return(int64(1234)).AnyTimes()
	baseRateLimit := limiter.NewBaseRateLimit(timeSource, rand.New(jitterSource), 3600, nil, 0.8, "", sm, false, time.Thursday, 0)
	// Test 1: Simple case - different values with same wildcard prefix generate same cache key
	limit := config.NewRateLimit(10, pb.RateLimitResponse_RateLimit_SECOND, sm.NewStats("files_files/*"), false, false, false, "", nil, false)
	limit.ShareThresholdKeyPattern = []string{"files/*"} // Entry at index 0

	request1 := common.NewRateLimitRequest("domain", [][][2]string{{{"files", "files/a.pdf"}}}, 1)
	limits1 := []*config.RateLimit{limit}
	cacheKeys1 := baseRateLimit.GenerateCacheKeys(request1, limits1, []utils.HitsAddend{{Value: 1}})
	assert.Equal(1, len(cacheKeys1))
	assert.Equal("domain_files_files/*_1234", cacheKeys1[0].Key)

	request2 := common.NewRateLimitRequest("domain", [][][2]string{{{"files", "files/b.csv"}}}, 1)
	limits2 := []*config.RateLimit{limit}
	cacheKeys2 := baseRateLimit.GenerateCacheKeys(request2, limits2, []utils.HitsAddend{{Value: 1}})
	assert.Equal(1, len(cacheKeys2))
	// Should generate the same cache key as the first request
	assert.Equal("domain_files_files/*_1234", cacheKeys2[0].Key)
	assert.Equal(cacheKeys1[0].Key, cacheKeys2[0].Key)

	// Test 2: Multiple different values all generate the same cache key
	testValues := []string{"files/c.txt", "files/d.json", "files/e.xml", "files/subdir/f.txt"}
	for _, value := range testValues {
		request := common.NewRateLimitRequest("domain", [][][2]string{{{"files", value}}}, 1)
		cacheKeys := baseRateLimit.GenerateCacheKeys(request, limits1, []utils.HitsAddend{{Value: 1}})
		assert.Equal(1, len(cacheKeys))
		assert.Equal("domain_files_files/*_1234", cacheKeys[0].Key, "Value %s should generate same cache key", value)
	}

	// Test 3: Nested descriptors with share_threshold at second level
	limitNested := config.NewRateLimit(10, pb.RateLimitResponse_RateLimit_SECOND, sm.NewStats("parent_files_nested/*"), false, false, false, "", nil, false)
	limitNested.ShareThresholdKeyPattern = []string{"", "nested/*"} // First entry no share_threshold, second entry has it

	request3a := common.NewRateLimitRequest("domain", [][][2]string{
		{{"parent", "value1"}, {"files", "nested/file1.txt"}},
	}, 1)
	limits3a := []*config.RateLimit{limitNested}
	cacheKeys3a := baseRateLimit.GenerateCacheKeys(request3a, limits3a, []utils.HitsAddend{{Value: 1}})
	assert.Equal(1, len(cacheKeys3a))
	assert.Equal("domain_parent_value1_files_nested/*_1234", cacheKeys3a[0].Key)

	request3b := common.NewRateLimitRequest("domain", [][][2]string{
		{{"parent", "value1"}, {"files", "nested/file2.csv"}},
	}, 1)
	cacheKeys3b := baseRateLimit.GenerateCacheKeys(request3b, limits3a, []utils.HitsAddend{{Value: 1}})
	assert.Equal(1, len(cacheKeys3b))
	// Should generate the same cache key despite different file values
	assert.Equal("domain_parent_value1_files_nested/*_1234", cacheKeys3b[0].Key)
	assert.Equal(cacheKeys3a[0].Key, cacheKeys3b[0].Key)

	// Test 4: Multiple entries with share_threshold at different positions
	limitMulti := config.NewRateLimit(10, pb.RateLimitResponse_RateLimit_SECOND, sm.NewStats("files_top/*_files_nested/*"), false, false, false, "", nil, false)
	limitMulti.ShareThresholdKeyPattern = []string{"top/*", "nested/*"} // Both entries have share_threshold

	request4a := common.NewRateLimitRequest("domain", [][][2]string{
		{{"files", "top/file1.txt"}, {"files", "nested/sub1.txt"}},
	}, 1)
	limits4a := []*config.RateLimit{limitMulti}
	cacheKeys4a := baseRateLimit.GenerateCacheKeys(request4a, limits4a, []utils.HitsAddend{{Value: 1}})
	assert.Equal(1, len(cacheKeys4a))
	assert.Equal("domain_files_top/*_files_nested/*_1234", cacheKeys4a[0].Key)

	request4b := common.NewRateLimitRequest("domain", [][][2]string{
		{{"files", "top/file2.pdf"}, {"files", "nested/sub2.csv"}},
	}, 1)
	cacheKeys4b := baseRateLimit.GenerateCacheKeys(request4b, limits4a, []utils.HitsAddend{{Value: 1}})
	assert.Equal(1, len(cacheKeys4b))
	// Should generate the same cache key despite different values
	assert.Equal("domain_files_top/*_files_nested/*_1234", cacheKeys4b[0].Key)
	assert.Equal(cacheKeys4a[0].Key, cacheKeys4b[0].Key)
}

func TestOverLimitWithLocalCache(t *testing.T) {
	assert := assert.New(t)
	controller := gomock.NewController(t)
	defer controller.Finish()
	localCache := freecache.NewCache(100)
	localCache.Set([]byte("key"), []byte("value"), 100)
	sm := mockstats.NewMockStatManager(stats.NewStore(stats.NewNullSink(), false))
	baseRateLimit := limiter.NewBaseRateLimit(nil, nil, 3600, localCache, 0.8, "", sm, false, time.Thursday, 0)
	// Returns true, as local cache contains over limit value for the key.
	assert.Equal(true, baseRateLimit.IsOverLimitWithLocalCache("key"))
}

func TestNoOverLimitWithLocalCache(t *testing.T) {
	assert := assert.New(t)
	controller := gomock.NewController(t)
	defer controller.Finish()
	sm := mockstats.NewMockStatManager(stats.NewStore(stats.NewNullSink(), false))
	baseRateLimit := limiter.NewBaseRateLimit(nil, nil, 3600, nil, 0.8, "", sm, false, time.Thursday, 0)
	// Returns false, as local cache is nil.
	assert.Equal(false, baseRateLimit.IsOverLimitWithLocalCache("domain_key_value_1234"))
	localCache := freecache.NewCache(100)
	baseRateLimitWithLocalCache := limiter.NewBaseRateLimit(nil, nil, 3600, localCache, 0.8, "", sm, false, time.Thursday, 0)
	// Returns false, as local cache does not contain value for cache key.
	assert.Equal(false, baseRateLimitWithLocalCache.IsOverLimitWithLocalCache("domain_key_value_1234"))
}

func TestGetResponseStatusEmptyKey(t *testing.T) {
	assert := assert.New(t)
	controller := gomock.NewController(t)
	defer controller.Finish()
	sm := mockstats.NewMockStatManager(stats.NewStore(stats.NewNullSink(), false))
	baseRateLimit := limiter.NewBaseRateLimit(nil, nil, 3600, nil, 0.8, "", sm, false, time.Thursday, 0)
	responseStatus := baseRateLimit.GetResponseDescriptorStatus("", nil, false, 1)
	assert.Equal(pb.RateLimitResponse_OK, responseStatus.GetCode())
	assert.Equal(uint32(0), responseStatus.GetLimitRemaining())
}

func TestGetResponseStatusOverLimitWithLocalCache(t *testing.T) {
	assert := assert.New(t)
	controller := gomock.NewController(t)
	defer controller.Finish()
	timeSource := mock_utils.NewMockTimeSource(controller)
	timeSource.EXPECT().UnixNow().Return(int64(1234))
	statsStore := stats.NewStore(stats.NewNullSink(), false)
	sm := mockstats.NewMockStatManager(statsStore)
	baseRateLimit := limiter.NewBaseRateLimit(timeSource, nil, 3600, nil, 0.8, "", sm, false, time.Thursday, 0)
	limits := []*config.RateLimit{config.NewRateLimit(5, pb.RateLimitResponse_RateLimit_SECOND, sm.NewStats("key_value"), false, false, false, "", nil, false)}
	limitInfo := limiter.NewRateLimitInfo(limits[0], 2, 6, 4, 5)
	// As `isOverLimitWithLocalCache` is passed as `true`, immediate response is returned with no checks of the limits.
	responseStatus := baseRateLimit.GetResponseDescriptorStatus("key", limitInfo, true, 2)
	assert.Equal(pb.RateLimitResponse_OVER_LIMIT, responseStatus.GetCode())
	assert.Equal(uint32(0), responseStatus.GetLimitRemaining())
	assert.Equal(limits[0].Limit, responseStatus.GetCurrentLimit())
	assert.Equal(uint64(2), limits[0].Stats.OverLimit.Value())
	assert.Equal(uint64(2), limits[0].Stats.OverLimitWithLocalCache.Value())
	// No shadow_mode so, no stats change
	assert.Equal(uint64(0), limits[0].Stats.ShadowMode.Value())
}

func TestGetResponseStatusOverLimitWithLocalCacheShadowMode(t *testing.T) {
	assert := assert.New(t)
	controller := gomock.NewController(t)
	defer controller.Finish()
	timeSource := mock_utils.NewMockTimeSource(controller)
	timeSource.EXPECT().UnixNow().Return(int64(1234))
	statsStore := stats.NewStore(stats.NewNullSink(), false)
	sm := mockstats.NewMockStatManager(statsStore)
	baseRateLimit := limiter.NewBaseRateLimit(timeSource, nil, 3600, nil, 0.8, "", sm, false, time.Thursday, 0)
	// This limit is in ShadowMode
	limits := []*config.RateLimit{config.NewRateLimit(5, pb.RateLimitResponse_RateLimit_SECOND, sm.NewStats("key_value"), false, true, false, "", nil, false)}
	limitInfo := limiter.NewRateLimitInfo(limits[0], 2, 6, 4, 5)
	// As `isOverLimitWithLocalCache` is passed as `true`, immediate response is returned with no checks of the limits.
	responseStatus := baseRateLimit.GetResponseDescriptorStatus("key", limitInfo, true, 2)
	// Limit is reached, but response is still OK due to ShadowMode
	assert.Equal(pb.RateLimitResponse_OK, responseStatus.GetCode())
	assert.Equal(uint32(0), responseStatus.GetLimitRemaining())
	assert.Equal(limits[0].Limit, responseStatus.GetCurrentLimit())
	assert.Equal(uint64(2), limits[0].Stats.OverLimit.Value())
	// ShadowMode statistics should also be updated
	assert.Equal(uint64(2), limits[0].Stats.ShadowMode.Value())
	assert.Equal(uint64(2), limits[0].Stats.OverLimitWithLocalCache.Value())
}

func TestGetResponseStatusOverLimit(t *testing.T) {
	assert := assert.New(t)
	controller := gomock.NewController(t)
	defer controller.Finish()
	timeSource := mock_utils.NewMockTimeSource(controller)
	timeSource.EXPECT().UnixNow().Return(int64(1234))
	statsStore := stats.NewStore(stats.NewNullSink(), false)
	localCache := freecache.NewCache(100)
	sm := mockstats.NewMockStatManager(statsStore)
	baseRateLimit := limiter.NewBaseRateLimit(timeSource, nil, 3600, localCache, 0.8, "", sm, false, time.Thursday, 0)
	limits := []*config.RateLimit{config.NewRateLimit(5, pb.RateLimitResponse_RateLimit_SECOND, sm.NewStats("key_value"), false, false, false, "", nil, false)}
	limitInfo := limiter.NewRateLimitInfo(limits[0], 2, 7, 4, 5)
	responseStatus := baseRateLimit.GetResponseDescriptorStatus("key", limitInfo, false, 1)
	assert.Equal(pb.RateLimitResponse_OVER_LIMIT, responseStatus.GetCode())
	assert.Equal(uint32(0), responseStatus.GetLimitRemaining())
	assert.Equal(limits[0].Limit, responseStatus.GetCurrentLimit())
	result, _ := localCache.Get([]byte("key"))
	// Local cache should have been populated with over the limit key.
	assert.Equal("", string(result))
	assert.Equal(uint64(2), limits[0].Stats.OverLimit.Value())
	assert.Equal(uint64(1), limits[0].Stats.NearLimit.Value())
	// No shadow_mode so, no stats change
	assert.Equal(uint64(0), limits[0].Stats.ShadowMode.Value())
}

func TestGetResponseStatusOverLimitShadowMode(t *testing.T) {
	assert := assert.New(t)
	controller := gomock.NewController(t)
	defer controller.Finish()
	timeSource := mock_utils.NewMockTimeSource(controller)
	timeSource.EXPECT().UnixNow().Return(int64(1234))
	statsStore := stats.NewStore(stats.NewNullSink(), false)
	localCache := freecache.NewCache(100)
	sm := mockstats.NewMockStatManager(statsStore)
	baseRateLimit := limiter.NewBaseRateLimit(timeSource, nil, 3600, localCache, 0.8, "", sm, false, time.Thursday, 0)
	// Key is in shadow_mode: true
	limits := []*config.RateLimit{config.NewRateLimit(5, pb.RateLimitResponse_RateLimit_SECOND, sm.NewStats("key_value"), false, true, false, "", nil, false)}
	limitInfo := limiter.NewRateLimitInfo(limits[0], 2, 7, 4, 5)
	responseStatus := baseRateLimit.GetResponseDescriptorStatus("key", limitInfo, false, 1)
	assert.Equal(pb.RateLimitResponse_OK, responseStatus.GetCode())
	assert.Equal(uint32(0), responseStatus.GetLimitRemaining())
	assert.Equal(limits[0].Limit, responseStatus.GetCurrentLimit())
	result, _ := localCache.Get([]byte("key"))
	// Local cache should have been populated with over the limit key.
	assert.Equal("", string(result))
	assert.Equal(uint64(2), limits[0].Stats.OverLimit.Value())
	assert.Equal(uint64(1), limits[0].Stats.NearLimit.Value())
}

func TestGetResponseStatusBelowLimit(t *testing.T) {
	assert := assert.New(t)
	controller := gomock.NewController(t)
	defer controller.Finish()
	timeSource := mock_utils.NewMockTimeSource(controller)
	timeSource.EXPECT().UnixNow().Return(int64(1234))
	statsStore := stats.NewStore(stats.NewNullSink(), false)
	sm := mockstats.NewMockStatManager(statsStore)
	baseRateLimit := limiter.NewBaseRateLimit(timeSource, nil, 3600, nil, 0.8, "", sm, false, time.Thursday, 0)
	limits := []*config.RateLimit{config.NewRateLimit(10, pb.RateLimitResponse_RateLimit_SECOND, sm.NewStats("key_value"), false, false, false, "", nil, false)}
	limitInfo := limiter.NewRateLimitInfo(limits[0], 2, 6, 9, 10)
	responseStatus := baseRateLimit.GetResponseDescriptorStatus("key", limitInfo, false, 1)
	assert.Equal(pb.RateLimitResponse_OK, responseStatus.GetCode())
	assert.Equal(uint32(4), responseStatus.GetLimitRemaining())
	assert.Equal(uint64(0), limits[0].Stats.NearLimit.Value())
	assert.Equal(limits[0].Limit, responseStatus.GetCurrentLimit())
	assert.Equal(uint64(1), limits[0].Stats.WithinLimit.Value())
	// No shadow_mode so, no stats change
	assert.Equal(uint64(0), limits[0].Stats.ShadowMode.Value())
}

func TestGetResponseStatusBelowLimitShadowMode(t *testing.T) {
	assert := assert.New(t)
	controller := gomock.NewController(t)
	defer controller.Finish()
	timeSource := mock_utils.NewMockTimeSource(controller)
	timeSource.EXPECT().UnixNow().Return(int64(1234))
	statsStore := stats.NewStore(stats.NewNullSink(), false)
	sm := mockstats.NewMockStatManager(statsStore)
	baseRateLimit := limiter.NewBaseRateLimit(timeSource, nil, 3600, nil, 0.8, "", sm, false, time.Thursday, 0)
	limits := []*config.RateLimit{config.NewRateLimit(10, pb.RateLimitResponse_RateLimit_SECOND, sm.NewStats("key_value"), false, true, false, "", nil, false)}
	limitInfo := limiter.NewRateLimitInfo(limits[0], 2, 6, 9, 10)
	responseStatus := baseRateLimit.GetResponseDescriptorStatus("key", limitInfo, false, 1)
	assert.Equal(pb.RateLimitResponse_OK, responseStatus.GetCode())
	assert.Equal(uint32(4), responseStatus.GetLimitRemaining())
	assert.Equal(uint64(0), limits[0].Stats.NearLimit.Value())
	assert.Equal(limits[0].Limit, responseStatus.GetCurrentLimit())
	assert.Equal(uint64(1), limits[0].Stats.WithinLimit.Value())
	// No shadow_mode so, no stats change
	assert.Equal(uint64(0), limits[0].Stats.ShadowMode.Value())
}

func TestGenerateCacheKeysCheckSkipsStats(t *testing.T) {
	assert := assert.New(t)
	controller := gomock.NewController(t)
	defer controller.Finish()

	timeSource := mock_utils.NewMockTimeSource(controller)
	timeSource.EXPECT().UnixNow().Return(int64(1234))
	statsStore := stats.NewStore(stats.NewNullSink(), false)
	sm := mockstats.NewMockStatManager(statsStore)
	baseRateLimit := limiter.NewBaseRateLimit(timeSource, nil, 3600, nil, 0.8, "", sm, false, time.Thursday, 0)

	request := common.NewRateLimitRequest("domain", [][][2]string{{{"key", "value"}}}, 5)
	request.QuotaMode = pb.QuotaMode_CHECK
	limits := []*config.RateLimit{config.NewRateLimit(10, pb.RateLimitResponse_RateLimit_SECOND, sm.NewStats("key_value"), false, false, false, "", nil, false)}

	cacheKeys := baseRateLimit.GenerateCacheKeys(request, limits, []utils.HitsAddend{{Value: 5}})
	assert.Equal("domain_key_value_1234", cacheKeys[0].Key)
	assert.Equal(uint64(0), limits[0].Stats.TotalHits.Value())
	assert.Equal(uint64(0), limits[0].Stats.TotalNegativeHits.Value())
}

func TestGetResponseDescriptorStatusForCheck(t *testing.T) {
	testCases := []struct {
		name              string
		key               string
		limitPerUnit      uint32
		shadowMode        bool
		currentValue      uint64
		hitsAddend        uint64
		overLimitLocal    bool
		expectedCode      pb.RateLimitResponse_Code
		expectedRemaining uint32
		expectLimit       bool
	}{
		{
			name:              "empty key returns OK with nil limit",
			key:               "",
			expectedCode:      pb.RateLimitResponse_OK,
			expectedRemaining: 0,
			expectLimit:       false,
		},
		{
			name:              "under limit reports unconsumed remaining budget",
			key:               "domain_key_value_1234",
			limitPerUnit:      10,
			currentValue:      3,
			hitsAddend:        4,
			expectedCode:      pb.RateLimitResponse_OK,
			expectedRemaining: 7,
			expectLimit:       true,
		},
		{
			name:              "exact threshold match is OK with unconsumed budget",
			key:               "domain_key_value_1234",
			limitPerUnit:      10,
			currentValue:      3,
			hitsAddend:        7,
			expectedCode:      pb.RateLimitResponse_OK,
			expectedRemaining: 7,
			expectLimit:       true,
		},
		{
			name:              "exceeding limit preserves positive unconsumed budget",
			key:               "domain_key_value_1234",
			limitPerUnit:      10,
			currentValue:      8,
			hitsAddend:        5,
			expectedCode:      pb.RateLimitResponse_OVER_LIMIT,
			expectedRemaining: 2,
			expectLimit:       true,
		},
		{
			name:              "at limit with zero hits is OK",
			key:               "domain_key_value_1234",
			limitPerUnit:      10,
			currentValue:      10,
			hitsAddend:        0,
			expectedCode:      pb.RateLimitResponse_OK,
			expectedRemaining: 0,
			expectLimit:       true,
		},
		{
			name:              "at limit with one hit is OVER_LIMIT",
			key:               "domain_key_value_1234",
			limitPerUnit:      10,
			currentValue:      10,
			hitsAddend:        1,
			expectedCode:      pb.RateLimitResponse_OVER_LIMIT,
			expectedRemaining: 0,
			expectLimit:       true,
		},
		{
			name:              "above limit clamps remaining at zero",
			key:               "domain_key_value_1234",
			limitPerUnit:      10,
			currentValue:      15,
			hitsAddend:        0,
			expectedCode:      pb.RateLimitResponse_OVER_LIMIT,
			expectedRemaining: 0,
			expectLimit:       true,
		},
		{
			name:              "large hitsAddend does not overflow uint64",
			key:               "domain_key_value_1234",
			limitPerUnit:      10,
			currentValue:      3,
			hitsAddend:        math.MaxUint64,
			expectedCode:      pb.RateLimitResponse_OVER_LIMIT,
			expectedRemaining: 7,
			expectLimit:       true,
		},
		{
			name:              "local cache over limit fast-paths with zero remaining",
			key:               "domain_key_value_1234",
			limitPerUnit:      10,
			overLimitLocal:    true,
			hitsAddend:        1,
			expectedCode:      pb.RateLimitResponse_OVER_LIMIT,
			expectedRemaining: 0,
			expectLimit:       true,
		},
		{
			name:              "shadow mode rewrites OVER_LIMIT to OK without mutating stats",
			key:               "domain_key_value_1234",
			limitPerUnit:      10,
			shadowMode:        true,
			currentValue:      8,
			hitsAddend:        5,
			expectedCode:      pb.RateLimitResponse_OK,
			expectedRemaining: 2,
			expectLimit:       true,
		},
		{
			name:              "shadow mode rewrites local-cache OVER_LIMIT to OK",
			key:               "domain_key_value_1234",
			limitPerUnit:      10,
			shadowMode:        true,
			overLimitLocal:    true,
			hitsAddend:        1,
			expectedCode:      pb.RateLimitResponse_OK,
			expectedRemaining: 0,
			expectLimit:       true,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			assert := assert.New(t)
			controller := gomock.NewController(t)
			defer controller.Finish()

			timeSource := mock_utils.NewMockTimeSource(controller)
			localCache := freecache.NewCache(1024 * 1024)
			statsStore := stats.NewStore(stats.NewNullSink(), false)
			sm := mockstats.NewMockStatManager(statsStore)
			baseRateLimit := limiter.NewBaseRateLimit(timeSource, nil, 3600, localCache, 0.8, "", sm, false, time.Thursday, 0)

			var limit *config.RateLimit
			if tc.expectLimit {
				timeSource.EXPECT().UnixNow().Return(int64(1234))
				limit = config.NewRateLimit(tc.limitPerUnit, pb.RateLimitResponse_RateLimit_SECOND, sm.NewStats("key_value"), false, tc.shadowMode, false, "", nil, false)
			}

			status := baseRateLimit.GetResponseDescriptorStatusForCheck(tc.key, limit, tc.currentValue, tc.hitsAddend, tc.overLimitLocal)
			assert.Equal(tc.expectedCode, status.GetCode())
			assert.Equal(tc.expectedRemaining, status.GetLimitRemaining())
			if tc.expectLimit {
				assert.Equal(limit.Limit, status.GetCurrentLimit())
				assert.Equal(uint64(0), limit.Stats.TotalHits.Value())
				assert.Equal(uint64(0), limit.Stats.OverLimit.Value())
				assert.Equal(uint64(0), limit.Stats.OverLimitWithLocalCache.Value())
				assert.Equal(uint64(0), limit.Stats.NearLimit.Value())
				assert.Equal(uint64(0), limit.Stats.WithinLimit.Value())
				assert.Equal(uint64(0), limit.Stats.ShadowMode.Value())
				assert.False(baseRateLimit.IsOverLimitWithLocalCache(tc.key))
			} else {
				assert.Nil(status.GetCurrentLimit())
			}
		})
	}
}

func TestGetResponseDescriptorStatusForNegativeHitsEvictsLocalCache(t *testing.T) {
	testCases := []struct {
		name          string
		currentValue  uint64
		expectEvicted bool
	}{
		{name: "counter below the limit evicts the entry", currentValue: 8, expectEvicted: true},
		{name: "counter at the limit evicts the entry", currentValue: 10, expectEvicted: true},
		{name: "counter above the limit keeps the entry", currentValue: 12, expectEvicted: false},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			assert := assert.New(t)
			controller := gomock.NewController(t)
			defer controller.Finish()

			timeSource := mock_utils.NewMockTimeSource(controller)
			timeSource.EXPECT().UnixNow().Return(int64(1234)).AnyTimes()
			localCache := freecache.NewCache(1024 * 1024)
			statsStore := stats.NewStore(stats.NewNullSink(), false)
			sm := mockstats.NewMockStatManager(statsStore)
			baseRateLimit := limiter.NewBaseRateLimit(timeSource, nil, 3600, localCache, 0.8, "", sm, false, time.Thursday, 0)
			limit := config.NewRateLimit(10, pb.RateLimitResponse_RateLimit_SECOND, sm.NewStats("key_value"), false, false, false, "", nil, false)

			const key = "domain_key_value_1234"
			assert.NoError(localCache.Set([]byte(key), []byte{}, 60))

			status := baseRateLimit.GetResponseDescriptorStatusForNegativeHits(key, limit, tc.currentValue)
			assert.Equal(pb.RateLimitResponse_OK, status.GetCode())
			assert.Equal(!tc.expectEvicted, baseRateLimit.IsOverLimitWithLocalCache(key))
		})
	}
}

func TestIsAlwaysOverLimit(t *testing.T) {
	statsStore := stats.NewStore(stats.NewNullSink(), false)
	sm := mockstats.NewMockStatManager(statsStore)
	baseRateLimit := limiter.NewBaseRateLimit(nil, nil, 3600, nil, 0.8, "", sm, false, time.Thursday, 0)
	zero := config.NewRateLimit(0, pb.RateLimitResponse_RateLimit_SECOND, sm.NewStats("zero"), false, false, false, "", nil, false)
	ten := config.NewRateLimit(10, pb.RateLimitResponse_RateLimit_SECOND, sm.NewStats("ten"), false, false, false, "", nil, false)
	unlimited := config.NewRateLimit(0, pb.RateLimitResponse_RateLimit_UNKNOWN, sm.NewStats("unlimited"), true, false, false, "", nil, false)

	for _, tc := range []struct {
		name       string
		limit      *config.RateLimit
		hitsAddend utils.HitsAddend
		expected   bool
	}{
		{"zero limit with a positive hit", zero, utils.HitsAddend{Value: 1}, true},
		{"zero limit with several hits", zero, utils.HitsAddend{Value: 5}, true},
		{"zero limit check only", zero, utils.HitsAddend{Value: 0}, true},
		{"zero limit negative hit", zero, utils.HitsAddend{Value: 1, IsNegative: true}, false},
		{"non-zero limit", ten, utils.HitsAddend{Value: 1}, false},
		{"unlimited", unlimited, utils.HitsAddend{Value: 1}, false},
		{"no limit", nil, utils.HitsAddend{Value: 1}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.expected, baseRateLimit.IsAlwaysOverLimit(tc.limit, tc.hitsAddend))
		})
	}
}

func TestGetResponseStatusForZeroLimit(t *testing.T) {
	assert := assert.New(t)
	controller := gomock.NewController(t)
	defer controller.Finish()
	timeSource := mock_utils.NewMockTimeSource(controller)
	timeSource.EXPECT().UnixNow().Return(int64(1234)).AnyTimes()
	statsStore := stats.NewStore(stats.NewNullSink(), false)
	localCache := freecache.NewCache(100)
	sm := mockstats.NewMockStatManager(statsStore)
	baseRateLimit := limiter.NewBaseRateLimit(timeSource, nil, 3600, localCache, 0.8, "", sm, false, time.Thursday, 0)
	limit := config.NewRateLimit(0, pb.RateLimitResponse_RateLimit_SECOND, sm.NewStats("key_value"), false, false, false, "", nil, false)

	responseStatus := baseRateLimit.GetResponseDescriptorStatusForZeroLimit(limit, 3)
	assert.Equal(pb.RateLimitResponse_OVER_LIMIT, responseStatus.GetCode())
	assert.Equal(uint32(0), responseStatus.GetLimitRemaining())
	assert.Equal(limit.Limit, responseStatus.GetCurrentLimit())
	assert.Equal(utils.CalculateReset(&limit.Limit.Unit, timeSource, false, time.Thursday, 0), responseStatus.GetDurationUntilReset())
	assert.Equal(uint64(3), limit.Stats.OverLimit.Value())
	assert.Equal(uint64(0), limit.Stats.OverLimitWithLocalCache.Value())
	assert.Equal(uint64(0), limit.Stats.NearLimit.Value())
	assert.Equal(uint64(0), limit.Stats.WithinLimit.Value())
	assert.Equal(uint64(0), limit.Stats.ShadowMode.Value())
	// Local cache should not have been populated.
	assert.Equal(int64(0), localCache.EntryCount())

	// A hits_addend of 0 is also over the limit.
	responseStatus = baseRateLimit.GetResponseDescriptorStatusForZeroLimit(limit, 0)
	assert.Equal(pb.RateLimitResponse_OVER_LIMIT, responseStatus.GetCode())
	assert.Equal(uint64(3), limit.Stats.OverLimit.Value())
}

func TestGetResponseStatusForZeroLimitShadowMode(t *testing.T) {
	assert := assert.New(t)
	controller := gomock.NewController(t)
	defer controller.Finish()
	timeSource := mock_utils.NewMockTimeSource(controller)
	timeSource.EXPECT().UnixNow().Return(int64(1234))
	statsStore := stats.NewStore(stats.NewNullSink(), false)
	sm := mockstats.NewMockStatManager(statsStore)
	baseRateLimit := limiter.NewBaseRateLimit(timeSource, nil, 3600, nil, 0.8, "", sm, false, time.Thursday, 0)
	limit := config.NewRateLimit(0, pb.RateLimitResponse_RateLimit_SECOND, sm.NewStats("key_value"), false, true, false, "", nil, false)

	responseStatus := baseRateLimit.GetResponseDescriptorStatusForZeroLimit(limit, 2)
	assert.Equal(pb.RateLimitResponse_OK, responseStatus.GetCode())
	assert.Equal(uint32(0), responseStatus.GetLimitRemaining())
	assert.Equal(limit.Limit, responseStatus.GetCurrentLimit())
	assert.Equal(uint64(2), limit.Stats.OverLimit.Value())
	assert.Equal(uint64(2), limit.Stats.ShadowMode.Value())
}
