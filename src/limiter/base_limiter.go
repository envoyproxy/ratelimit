package limiter

import (
	"math"
	"math/rand"
	"time"

	"github.com/coocood/freecache"
	pb "github.com/envoyproxy/go-control-plane/envoy/service/ratelimit/v3"
	logger "github.com/sirupsen/logrus"
	"google.golang.org/protobuf/types/known/durationpb"

	"github.com/envoyproxy/ratelimit/src/assert"
	"github.com/envoyproxy/ratelimit/src/config"
	"github.com/envoyproxy/ratelimit/src/stats"
	"github.com/envoyproxy/ratelimit/src/utils"
)

// DecrementScript atomically decrements a rate limit counter, floored at 0.
// If the key does not exist there is nothing to refund, so it returns 0 without
// creating a phantom key.
const DecrementScript = `
local current = redis.call('GET', KEYS[1])                   -- get current count
if current == false then return 0 end                        -- key absent: nothing to refund
local new_val = math.floor(math.max(0, tonumber(current) - tonumber(ARGV[1]))) -- subtract hits, floor at 0
redis.call('SET', KEYS[1], tostring(new_val))                -- persist new value
redis.call('EXPIRE', KEYS[1], tonumber(ARGV[2]))             -- reset TTL
return new_val                                               -- return count after decrement
`

type BaseRateLimiter struct {
	timeSource                 utils.TimeSource
	JitterRand                 *rand.Rand
	ExpirationJitterMaxSeconds int64
	cacheKeyGenerator          CacheKeyGenerator
	localCache                 *freecache.Cache
	nearLimitRatio             float32
	StatsManager               stats.Manager
	// useCalendarMonth gates the MONTH-unit fix (calendar-aligned window
	// instead of a fixed 30-day divider) for expiration/TTL computations.
	useCalendarMonth bool
	// weekStart is the day-of-week on which WEEK-unit windows begin (UTC).
	// Defaults to Thursday, matching the legacy epoch-division behaviour.
	weekStart time.Weekday
	// yearStart is the month on which YEAR-unit windows begin (the 1st, UTC).
	// Zero keeps the legacy fixed 365-day window.
	yearStart time.Month
}

type LimitInfo struct {
	limit               *config.RateLimit
	limitBeforeIncrease uint64
	limitAfterIncrease  uint64
	nearLimitThreshold  uint64
	overLimitThreshold  uint64
	// Sliding window limits only: the window, and its own counter before the increase.
	slidingWindow *SlidingWindow
	windowHits    uint64
}

// Option customises a BaseRateLimiter.
type Option func(*BaseRateLimiter)

// WithDefaultAlgorithm sets the algorithm of limits that do not configure one.
func WithDefaultAlgorithm(algorithm config.Algorithm) Option {
	return func(this *BaseRateLimiter) {
		this.cacheKeyGenerator.defaultAlgorithm = algorithm
	}
}

func NewRateLimitInfo(limit *config.RateLimit, limitBeforeIncrease uint64, limitAfterIncrease uint64,
	nearLimitThreshold uint64, overLimitThreshold uint64,
) *LimitInfo {
	return &LimitInfo{
		limit: limit, limitBeforeIncrease: limitBeforeIncrease, limitAfterIncrease: limitAfterIncrease,
		nearLimitThreshold: nearLimitThreshold, overLimitThreshold: overLimitThreshold,
	}
}

// NewRateLimitInfoForCacheKey is NewRateLimitInfo plus the hits a sliding window carries over.
func NewRateLimitInfoForCacheKey(limit *config.RateLimit, cacheKey CacheKey, limitBeforeIncrease uint64,
	limitAfterIncrease uint64,
) *LimitInfo {
	limitInfo := NewRateLimitInfo(limit, limitBeforeIncrease, limitAfterIncrease, 0, 0)
	if cacheKey.Sliding != nil {
		carried := cacheKey.Sliding.Carried()
		limitInfo.limitBeforeIncrease += carried
		limitInfo.limitAfterIncrease += carried
		limitInfo.slidingWindow = cacheKey.Sliding
		limitInfo.windowHits = limitBeforeIncrease
	}
	return limitInfo
}

// Generates cache keys for given rate limit request. Each cache key is represented by a concatenation of
// domain, descriptor and current timestamp.
func (this *BaseRateLimiter) GenerateCacheKeys(request *pb.RateLimitRequest,
	limits []*config.RateLimit, hitsAddends []utils.HitsAddend,
) []CacheKey {
	assert.Assert(len(request.Descriptors) == len(limits))
	cacheKeys := make([]CacheKey, len(request.Descriptors))
	now := this.timeSource.UnixNow()
	for i := 0; i < len(request.Descriptors); i++ {
		// generateCacheKey() returns an empty string in the key if there is no limit
		// so that we can keep the arrays all the same size.
		cacheKeys[i] = this.cacheKeyGenerator.GenerateCacheKey(request.Domain, request.Descriptors[i], limits[i], now)
		// Increase statistics for limits hit by their respective requests.
		// CHECK requests are read-only probes, so they do not mutate hit counters.
		if limits[i] != nil && request.QuotaMode != pb.QuotaMode_CHECK {
			if hitsAddends[i].IsNegative {
				limits[i].Stats.TotalNegativeHits.Add(hitsAddends[i].Value)
			} else {
				limits[i].Stats.TotalHits.Add(hitsAddends[i].Value)
			}
		}
	}
	return cacheKeys
}

// ExpirationSeconds returns the number of seconds, evaluated from the current
// time, until the given rate limit unit's window ends.
func (this *BaseRateLimiter) ExpirationSeconds(unit pb.RateLimitResponse_RateLimit_Unit) int64 {
	return utils.ExpirationSeconds(unit, this.timeSource, this.useCalendarMonth, this.yearStart)
}

// ExpirationSecondsForCacheKey is ExpirationSeconds, or one window longer for a sliding window.
func (this *BaseRateLimiter) ExpirationSecondsForCacheKey(cacheKey CacheKey, unit pb.RateLimitResponse_RateLimit_Unit) int64 {
	if cacheKey.Sliding != nil {
		return cacheKey.Sliding.ExpirationSeconds
	}
	return this.ExpirationSeconds(unit)
}

// Returns `true` in case local cache is enabled and contains value for provided cache key, `false` otherwise.
func (this *BaseRateLimiter) IsOverLimitWithLocalCache(key string) bool {
	if this.localCache != nil {
		// Get returns the value or not found error.
		_, err := this.localCache.Get([]byte(key))
		if err == nil {
			return true
		}
	}
	return false
}

func (this *BaseRateLimiter) IsOverLimitThresholdReached(limitInfo *LimitInfo) bool {
	limitInfo.overLimitThreshold = uint64(limitInfo.limit.Limit.RequestsPerUnit)
	return limitInfo.limitAfterIncrease > limitInfo.overLimitThreshold
}

// Generates response descriptor status based on cache key, over the limit with local cache, over the limit and
// near the limit thresholds. Thresholds are checked in order and are mutually exclusive.
func (this *BaseRateLimiter) GetResponseDescriptorStatus(key string, limitInfo *LimitInfo,
	isOverLimitWithLocalCache bool, hitsAddend uint64,
) *pb.RateLimitResponse_DescriptorStatus {
	if key == "" {
		return this.generateResponseDescriptorStatus(pb.RateLimitResponse_OK,
			nil, 0)
	}
	var responseDescriptorStatus *pb.RateLimitResponse_DescriptorStatus
	isOverLimit := false
	if isOverLimitWithLocalCache {
		isOverLimit = true
		limitInfo.limit.Stats.OverLimit.Add(hitsAddend)
		limitInfo.limit.Stats.OverLimitWithLocalCache.Add(hitsAddend)
		responseDescriptorStatus = this.generateResponseDescriptorStatus(pb.RateLimitResponse_OVER_LIMIT,
			limitInfo.limit.Limit, 0)
		if limitInfo.slidingWindow != nil && this.localCache != nil {
			// The local cache entry expires when the sliding window has room again.
			if ttl, err := this.localCache.TTL([]byte(key)); err == nil {
				responseDescriptorStatus.DurationUntilReset = &durationpb.Duration{Seconds: int64(ttl)}
			}
		}
	} else {
		limitInfo.overLimitThreshold = uint64(limitInfo.limit.Limit.RequestsPerUnit)
		// The nearLimitThreshold is the number of requests that can be made before hitting the nearLimitRatio.
		// We need to know it in both the OK and OVER_LIMIT scenarios.
		limitInfo.nearLimitThreshold = uint64(math.Floor(float64(float32(limitInfo.overLimitThreshold) * this.nearLimitRatio)))
		logger.Debugf("cache key: %s current: %d limit: %d", key, limitInfo.limitAfterIncrease, limitInfo.overLimitThreshold)
		if limitInfo.limitAfterIncrease > limitInfo.overLimitThreshold {
			isOverLimit = true
			responseDescriptorStatus = this.generateResponseDescriptorStatus(pb.RateLimitResponse_OVER_LIMIT,
				limitInfo.limit.Limit, 0)

			this.checkOverLimitThreshold(limitInfo, hitsAddend)

			// A sliding window has room again before the window ends.
			var secondsUntilRoom int64
			if limitInfo.slidingWindow != nil {
				// Hits above the limit less the carried hits were not let through: concurrent requests take them back.
				admitted := min(limitInfo.windowHits, limitInfo.slidingWindow.Limit-limitInfo.slidingWindow.Carried())
				secondsUntilRoom = limitInfo.slidingWindow.SecondsUntilRoom(admitted)
				responseDescriptorStatus.DurationUntilReset = &durationpb.Duration{Seconds: secondsUntilRoom}
			}

			// A sliding window takes the rejected hits back, so the key is over the limit only if no single hit fits.
			if this.localCache != nil && (limitInfo.slidingWindow == nil || limitInfo.limitBeforeIncrease >= limitInfo.overLimitThreshold) {
				// Set the TTL of the local_cache to be the entire duration.
				// Since the cache_key gets changed once the time crosses over current time slot, the over-the-limit
				// cache keys in local_cache lose effectiveness.
				// For example, if we have an hour limit on all mongo connections, the cache key would be
				// similar to mongo_1h, mongo_2h, etc. In the hour 1 (0h0m - 0h59m), the cache key is mongo_1h, we start
				// to get ratelimited in the 50th minute, the ttl of local_cache will be set as 1 hour(0h50m-1h49m).
				// In the time of 1h1m, since the cache key becomes different (mongo_2h), it won't get ratelimited.
				ttl := secondsUntilRoom
				if limitInfo.slidingWindow == nil {
					ttl = this.ExpirationSeconds(limitInfo.limit.Limit.Unit)
				}
				err := this.localCache.Set([]byte(key), []byte{}, int(ttl))
				if err != nil {
					logger.Errorf("Failing to set local cache key: %s", key)
				}
			}
		} else {
			responseDescriptorStatus = this.generateResponseDescriptorStatus(pb.RateLimitResponse_OK,
				limitInfo.limit.Limit, uint32(limitInfo.overLimitThreshold-limitInfo.limitAfterIncrease))

			// The limit is OK but we additionally want to know if we are near the limit.
			this.checkNearLimitThreshold(limitInfo, hitsAddend)
			limitInfo.limit.Stats.WithinLimit.Add(uint64(hitsAddend))
		}
	}

	// If the limit is in ShadowMode, it should be always return OK
	if isOverLimit && limitInfo.limit.ShadowMode {
		logger.Debugf("Limit with key %s, is in shadow_mode", limitInfo.limit.FullKey)
		responseDescriptorStatus.Code = pb.RateLimitResponse_OK
		// Increase shadow mode stats if the limit was actually over the limit
		this.increaseShadowModeStats(isOverLimitWithLocalCache, limitInfo, hitsAddend)
	}

	return responseDescriptorStatus
}

// GetResponseDescriptorStatusForCheck evaluates a read-only CHECK descriptor
// without recording stats or updating localCache. LimitRemaining reports the
// current unconsumed budget (clamped at 0), and per-descriptor ShadowMode
// rewrites OVER_LIMIT to OK without mutating stats.
func (this *BaseRateLimiter) GetResponseDescriptorStatusForCheck(key string, limit *config.RateLimit,
	currentValue uint64, hitsAddend uint64, isOverLimitWithLocalCache bool,
) *pb.RateLimitResponse_DescriptorStatus {
	if key == "" {
		return this.generateResponseDescriptorStatus(pb.RateLimitResponse_OK, nil, 0)
	}

	var isOverLimit bool
	var limitRemaining uint32
	if isOverLimitWithLocalCache {
		isOverLimit = true
	} else {
		overLimitThreshold := uint64(limit.Limit.RequestsPerUnit)
		if currentValue < overLimitThreshold {
			limitRemaining = uint32(overLimitThreshold - currentValue)
		}
		// Compare via subtraction to avoid uint64 overflow for large hitsAddend values.
		isOverLimit = currentValue > overLimitThreshold || hitsAddend > overLimitThreshold-currentValue
	}

	code := pb.RateLimitResponse_OK
	if isOverLimit && !limit.ShadowMode {
		code = pb.RateLimitResponse_OVER_LIMIT
	}

	return this.generateResponseDescriptorStatus(code, limit.Limit, limitRemaining)
}

// GetResponseDescriptorStatusForNegativeHits generates a response for a negative-hit
// (decrement/refund) request. Refunds release capacity rather than consuming it, so they
// always return OK regardless of the counter value and never trigger over-limit side
// effects (over-limit stats, local-cache poisoning). currentValue is the counter value
// after the decrement; LimitRemaining is reported as the remaining capacity, clamped at 0
// in case the counter is still above the limit.
//
// A refund that brings the counter back to the limit or below evicts the key from
// localCache. The eviction only reaches this process: other replicas keep their
// entry until the window ends.
func (this *BaseRateLimiter) GetResponseDescriptorStatusForNegativeHits(key string, limit *config.RateLimit,
	currentValue uint64,
) *pb.RateLimitResponse_DescriptorStatus {
	if key == "" {
		return this.generateResponseDescriptorStatus(pb.RateLimitResponse_OK, nil, 0)
	}

	overLimitThreshold := uint64(limit.Limit.RequestsPerUnit)
	if this.localCache != nil && currentValue <= overLimitThreshold {
		// Without the eviction, the stale entry keeps rejecting requests for the
		// rest of the window although the refund restored capacity.
		this.localCache.Del([]byte(key))
	}
	var limitRemaining uint64
	if overLimitThreshold > currentValue {
		limitRemaining = overLimitThreshold - currentValue
	}

	return this.generateResponseDescriptorStatus(pb.RateLimitResponse_OK, limit.Limit, uint32(limitRemaining))
}

func NewBaseRateLimit(timeSource utils.TimeSource, jitterRand *rand.Rand, expirationJitterMaxSeconds int64,
	localCache *freecache.Cache, nearLimitRatio float32, cacheKeyPrefix string, statsManager stats.Manager,
	useCalendarMonth bool, weekStart time.Weekday, yearStart time.Month, opts ...Option,
) *BaseRateLimiter {
	this := &BaseRateLimiter{
		timeSource:                 timeSource,
		JitterRand:                 jitterRand,
		ExpirationJitterMaxSeconds: expirationJitterMaxSeconds,
		cacheKeyGenerator:          NewCacheKeyGenerator(cacheKeyPrefix, useCalendarMonth, weekStart, yearStart),
		localCache:                 localCache,
		nearLimitRatio:             nearLimitRatio,
		StatsManager:               statsManager,
		useCalendarMonth:           useCalendarMonth,
		weekStart:                  weekStart,
		yearStart:                  yearStart,
	}
	for _, opt := range opts {
		opt(this)
	}
	return this
}

func (this *BaseRateLimiter) checkOverLimitThreshold(limitInfo *LimitInfo, hitsAddend uint64) {
	// Increase over limit statistics. Because we support += behavior for increasing the limit, we need to
	// assess if the entire hitsAddend were over the limit. That is, if the limit's value before adding the
	// N hits was over the limit, then all the N hits were over limit.
	// Otherwise, only the difference between the current limit value and the over limit threshold
	// were over limit hits.
	if limitInfo.limitBeforeIncrease >= limitInfo.overLimitThreshold {
		limitInfo.limit.Stats.OverLimit.Add(hitsAddend)
	} else {
		limitInfo.limit.Stats.OverLimit.Add(limitInfo.limitAfterIncrease - limitInfo.overLimitThreshold)

		// If the limit before increase was below the over limit value, then some of the hits were
		// in the near limit range.
		limitInfo.limit.Stats.NearLimit.Add(limitInfo.overLimitThreshold - max(limitInfo.nearLimitThreshold, limitInfo.limitBeforeIncrease))
	}
}

func (this *BaseRateLimiter) checkNearLimitThreshold(limitInfo *LimitInfo, hitsAddend uint64) {
	if limitInfo.limitAfterIncrease > limitInfo.nearLimitThreshold {
		// Here we also need to assess which portion of the hitsAddend were in the near limit range.
		// If all the hits were over the nearLimitThreshold, then all hits are near limit. Otherwise,
		// only the difference between the current limit value and the near limit threshold were near
		// limit hits.
		if limitInfo.limitBeforeIncrease >= limitInfo.nearLimitThreshold {
			limitInfo.limit.Stats.NearLimit.Add(hitsAddend)
		} else {
			limitInfo.limit.Stats.NearLimit.Add(limitInfo.limitAfterIncrease - limitInfo.nearLimitThreshold)
		}
	}
}

func (this *BaseRateLimiter) increaseShadowModeStats(isOverLimitWithLocalCache bool, limitInfo *LimitInfo, hitsAddend uint64) {
	// Increase shadow mode statistics. For the same reason as over limit stats,
	// if the limit value before adding the N hits over the limit, then all N hits were over limit.
	if isOverLimitWithLocalCache || limitInfo.limitBeforeIncrease >= limitInfo.overLimitThreshold {
		limitInfo.limit.Stats.ShadowMode.Add(uint64(hitsAddend))
	} else {
		limitInfo.limit.Stats.ShadowMode.Add(uint64(limitInfo.limitAfterIncrease - limitInfo.overLimitThreshold))
	}
}

func (this *BaseRateLimiter) generateResponseDescriptorStatus(responseCode pb.RateLimitResponse_Code,
	limit *pb.RateLimitResponse_RateLimit, limitRemaining uint32,
) *pb.RateLimitResponse_DescriptorStatus {
	if limit != nil {
		return &pb.RateLimitResponse_DescriptorStatus{
			Code:               responseCode,
			CurrentLimit:       limit,
			LimitRemaining:     limitRemaining,
			DurationUntilReset: utils.CalculateReset(&limit.Unit, this.timeSource, this.useCalendarMonth, this.weekStart, this.yearStart),
		}
	} else {
		return &pb.RateLimitResponse_DescriptorStatus{
			Code:           responseCode,
			CurrentLimit:   limit,
			LimitRemaining: limitRemaining,
		}
	}
}
