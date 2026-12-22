// The memcached limiter uses GetMulti() to check keys in parallel and then does
// increments asynchronously in the backend, since the memcache interface doesn't
// support multi-increment and it seems worthwhile to minimize the number of
// concurrent or sequential RPCs in the critical path.
//
// Another difference from redis is that memcache doesn't create a key implicitly by
// incrementing a missing entry. Instead, when increment fails an explicit "add" needs
// to be called. The process of increment becomes a bit of a dance since we try to
// limit the number of RPCs. First we call increment, then add if the increment
// failed, then increment again if the add failed (which could happen if there was
// a race to call "add").
//
// Note that max memcache key length is 250 characters. Attempting to get or increment
// a longer key will return memcache.ErrMalformedKey

package memcached

import (
	"context"
	"crypto/tls"
	"math/rand"
	"net"
	"slices"
	"strconv"
	"sync"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"

	"github.com/envoyproxy/ratelimit/src/stats"

	"github.com/coocood/freecache"
	gostats "github.com/lyft/gostats"

	"github.com/bradfitz/gomemcache/memcache"

	logger "github.com/sirupsen/logrus"

	pb "github.com/envoyproxy/go-control-plane/envoy/service/ratelimit/v3"

	"github.com/envoyproxy/ratelimit/src/assert"
	"github.com/envoyproxy/ratelimit/src/config"
	"github.com/envoyproxy/ratelimit/src/limiter"
	"github.com/envoyproxy/ratelimit/src/settings"
	"github.com/envoyproxy/ratelimit/src/srv"
	"github.com/envoyproxy/ratelimit/src/utils"
)

var tracer = otel.Tracer("memcached.cacheImpl")

type rateLimitMemcacheImpl struct {
	client                     Client
	timeSource                 utils.TimeSource
	jitterRand                 *rand.Rand
	expirationJitterMaxSeconds int64
	localCache                 *freecache.Cache
	waitGroup                  sync.WaitGroup
	nearLimitRatio             float32
	baseRateLimiter            *limiter.BaseRateLimiter
}

var AutoFlushForIntegrationTests bool = false

var _ limiter.RateLimitCache = (*rateLimitMemcacheImpl)(nil)

func (this *rateLimitMemcacheImpl) DoLimit(
	ctx context.Context,
	request *pb.RateLimitRequest,
	limits []*config.RateLimit,
) []*pb.RateLimitResponse_DescriptorStatus {
	logger.Debugf("starting cache lookup")

	isCheck := request.QuotaMode == pb.QuotaMode_CHECK
	isConsume := request.QuotaMode == pb.QuotaMode_CONSUME

	// request.HitsAddend could be 0 (default value) if not specified by the caller in the Ratelimit request.
	hitsAddends := utils.GetHitsAddends(request)

	// First build a list of all cache keys that we are actually going to hit.
	cacheKeys := this.baseRateLimiter.GenerateCacheKeys(request, limits, hitsAddends)

	isOverLimitWithLocalCache := make([]bool, len(request.Descriptors))

	keysToGet := make([]string, 0, len(request.Descriptors))

	for i, cacheKey := range cacheKeys {
		if isCheck {
			assert.Assert(!hitsAddends[i].IsNegative)
		}
		if cacheKey.Key == "" {
			continue
		}

		// Negative hits and CONSUME skip the over-limit check so updates always execute.
		if hitsAddends[i].IsNegative || isConsume {
			keysToGet = append(keysToGet, cacheKey.Key)
			if cacheKey.Sliding != nil {
				keysToGet = append(keysToGet, cacheKey.Sliding.PreviousKey)
			}
			continue
		}

		// Check if key is over the limit in local cache.
		if this.baseRateLimiter.IsOverLimitWithLocalCache(cacheKey.Key) {
			isOverLimitWithLocalCache[i] = true
			logger.Debugf("cache key is over the limit: %s", cacheKey.Key)
			continue
		}

		logger.Debugf("looking up cache key: %s", cacheKey.Key)
		keysToGet = append(keysToGet, cacheKey.Key)
		if cacheKey.Sliding != nil {
			keysToGet = append(keysToGet, cacheKey.Sliding.PreviousKey)
		}
	}

	// Generate trace
	_, span := tracer.Start(
		ctx, "Memcached Fetch Execution",
		trace.WithAttributes(
			attribute.Int("keysToGet length", len(keysToGet)),
		),
	)
	defer span.End()

	// Now fetch from memcache.
	responseDescriptorStatuses := make([]*pb.RateLimitResponse_DescriptorStatus,
		len(request.Descriptors))

	var memcacheValues map[string]*memcache.Item
	var err error

	if len(keysToGet) > 0 {
		memcacheValues, err = this.client.GetMulti(keysToGet)
		if err != nil {
			logger.Errorf("Error multi-getting memcache keys (%s): %s", keysToGet, err)
		}
	}

	counter := func(key string) uint64 {
		rawMemcacheValue, ok := memcacheValues[key]
		if !ok {
			return 0
		}
		decoded, err := strconv.ParseInt(string(rawMemcacheValue.Value), 10, 32)
		if err != nil {
			logger.Errorf("Unexpected non-numeric value in memcached: %v", rawMemcacheValue)
			return 0
		}
		return uint64(decoded)
	}

	// A sliding window does not count rejected hits: they would count again in the next window.
	skipIncrease := slices.Clone(isOverLimitWithLocalCache)

	for i, cacheKey := range cacheKeys {
		limitBeforeIncrease := counter(cacheKey.Key)
		if cacheKey.Sliding != nil {
			cacheKey.Sliding.PreviousHits = counter(cacheKey.Sliding.PreviousKey)
		}

		if isCheck {
			responseDescriptorStatuses[i] = this.baseRateLimiter.GetResponseDescriptorStatusForCheck(
				cacheKey.Key, limits[i], limitBeforeIncrease+cacheKey.Sliding.Carried(), hitsAddends[i].Value, isOverLimitWithLocalCache[i])
		} else if hitsAddends[i].IsNegative {
			// Predict the post-decrement value (guard against uint64 underflow).
			var limitAfterDecrease uint64
			if limitBeforeIncrease > hitsAddends[i].Value {
				limitAfterDecrease = limitBeforeIncrease - hitsAddends[i].Value
			}
			// Negative hits (refunds) always return OK with the remaining capacity,
			// even if the post-decrement counter is still above the limit.
			responseDescriptorStatuses[i] = this.baseRateLimiter.GetResponseDescriptorStatusForNegativeHits(
				cacheKey.Key, limits[i], limitAfterDecrease+cacheKey.Sliding.Carried())
		} else {
			limitAfterIncrease := limitBeforeIncrease + hitsAddends[i].Value

			limitInfo := limiter.NewRateLimitInfoForCacheKey(limits[i], cacheKey, limitBeforeIncrease, limitAfterIncrease)

			responseDescriptorStatuses[i] = this.baseRateLimiter.GetResponseDescriptorStatus(cacheKey.Key,
				limitInfo, isOverLimitWithLocalCache[i], hitsAddends[i].Value)
			if cacheKey.Sliding != nil && !isConsume && this.baseRateLimiter.IsOverLimitThresholdReached(limitInfo) {
				skipIncrease[i] = true
			}
		}
	}

	if !isCheck {
		this.waitGroup.Add(1)
		runAsync(func() { this.increaseAsync(cacheKeys, skipIncrease, limits, hitsAddends, isConsume) })
		if AutoFlushForIntegrationTests {
			this.Flush()
		}
	}

	return responseDescriptorStatuses
}

// memcachedMaxRelativeExpirationSeconds is the largest expiration value memcached treats as a
// relative offset in seconds. Per the memcached protocol, any expiration greater than 30 days
// is instead interpreted as an absolute Unix timestamp.
// See https://github.com/memcached/memcached/blob/master/doc/protocol.txt ("Expiration times").
const memcachedMaxRelativeExpirationSeconds = 60 * 60 * 24 * 30

// memcacheExpiration converts a relative expiration in seconds into the value memcached expects,
// converting to an absolute Unix timestamp when the relative value would exceed memcached's
// 30-day threshold (e.g. calendar-aligned MONTH limits in 31-day months).
func (this *rateLimitMemcacheImpl) memcacheExpiration(expirationSeconds int64) int32 {
	if expirationSeconds > memcachedMaxRelativeExpirationSeconds {
		return int32(this.timeSource.UnixNow() + expirationSeconds)
	}
	return int32(expirationSeconds)
}

func (this *rateLimitMemcacheImpl) increaseAsync(cacheKeys []limiter.CacheKey, skipIncrease []bool,
	limits []*config.RateLimit, hitsAddends []utils.HitsAddend, skipZeroHits bool,
) {
	defer this.waitGroup.Done()
	for i, cacheKey := range cacheKeys {
		if cacheKey.Key == "" || skipIncrease[i] || (skipZeroHits && hitsAddends[i].Value == 0) {
			continue
		}

		if hitsAddends[i].IsNegative {
			// Memcached Decrement natively floors at 0.
			_, err := this.client.Decrement(cacheKey.Key, hitsAddends[i].Value)
			if err != nil && err != memcache.ErrCacheMiss {
				logger.Errorf("Failed to decrement key %s: %s", cacheKey.Key, err)
			}
			continue
		}

		_, err := this.client.Increment(cacheKey.Key, hitsAddends[i].Value)
		if err == memcache.ErrCacheMiss {
			expirationSeconds := this.baseRateLimiter.ExpirationSecondsForCacheKey(cacheKey, limits[i].Limit.Unit)
			if this.expirationJitterMaxSeconds > 0 {
				expirationSeconds += this.jitterRand.Int63n(this.expirationJitterMaxSeconds)
			}

			// Need to add instead of increment.
			err = this.client.Add(&memcache.Item{
				Key:        cacheKey.Key,
				Value:      []byte(strconv.FormatUint(hitsAddends[i].Value, 10)),
				Expiration: this.memcacheExpiration(expirationSeconds),
			})
			if err == memcache.ErrNotStored {
				// There was a race condition to do this add. We should be able to increment
				// now instead.
				_, err := this.client.Increment(cacheKey.Key, hitsAddends[i].Value)
				if err != nil {
					logger.Errorf("Failed to increment key %s after failing to add: %s", cacheKey.Key, err)
					continue
				}
			} else if err != nil {
				logger.Errorf("Failed to add key %s: %s", cacheKey.Key, err)
				continue
			}
		} else if err != nil {
			logger.Errorf("Failed to increment key %s: %s", cacheKey.Key, err)
			continue
		}
	}
}

func (this *rateLimitMemcacheImpl) Flush() {
	this.waitGroup.Wait()
}

func refreshServersPeriodically(serverList *memcache.ServerList, srv string, d time.Duration, resolver srv.SrvResolver, finish <-chan struct{}) {
	t := time.NewTicker(d)
	defer t.Stop()
	for {
		select {
		case <-t.C:
			err := refreshServers(serverList, srv, resolver)
			if err != nil {
				logger.Warn("failed to refresh memcache hosts")
			} else {
				logger.Debug("refreshed memcache hosts")
			}
		case <-finish:
			return
		}
	}
}

func refreshServers(serverList *memcache.ServerList, srv string, resolver srv.SrvResolver) error {
	servers, err := resolver.ServerStringsFromSrv(srv)
	if err != nil {
		return err
	}
	err = serverList.SetServers(servers...)
	if err != nil {
		return err
	}
	return nil
}

func newMemcachedFromSrv(srv string, d time.Duration, resolver srv.SrvResolver) *memcache.Client {
	serverList := new(memcache.ServerList)
	err := refreshServers(serverList, srv, resolver)
	if err != nil {
		errorText := "Unable to fetch servers from SRV"
		logger.Error(errorText)
		panic(MemcacheError(errorText))
	}

	if d > 0 {
		logger.Infof("refreshing memcache hosts every: %v milliseconds", d.Milliseconds())
		finish := make(chan struct{})
		go refreshServersPeriodically(serverList, srv, d, resolver, finish)
	} else {
		logger.Debugf("not periodically refreshing memcached hosts")
	}

	return memcache.NewFromSelector(serverList)
}

func newMemcacheFromSettings(s settings.Settings) Client {
	if s.MemcacheSrv != "" && len(s.MemcacheHostPort) > 0 {
		panic(MemcacheError("Both MEMCACHE_HOST_PORT and MEMCACHE_SRV are set"))
	}
	var client *memcache.Client
	if s.MemcacheSrv != "" {
		logger.Debugf("Using MEMCACHE_SRV: %v", s.MemcacheSrv)
		client = newMemcachedFromSrv(s.MemcacheSrv, s.MemcacheSrvRefresh, new(srv.DnsSrvResolver))
	} else {
		logger.Debugf("Using MEMCACHE_HOST_PORT: %v", s.MemcacheHostPort)
		client = memcache.New(s.MemcacheHostPort...)
	}
	client.MaxIdleConns = s.MemcacheMaxIdleConns
	if s.MemcacheTls {
		client.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
			var td tls.Dialer
			td.Config = s.MemcacheTlsConfig
			return td.DialContext(ctx, network, address)
		}
	}
	return client
}

var taskQueue = make(chan func())

func runAsync(task func()) {
	select {
	case taskQueue <- task:
		// submitted, everything is ok

	default:
		go func() {
			// do the given task
			task()

			tasksProcessedWithinOnePeriod := 0
			const tickDuration = 10 * time.Second
			tick := time.NewTicker(tickDuration)
			defer tick.Stop()

			for {
				select {
				case t := <-taskQueue:
					t()
					tasksProcessedWithinOnePeriod++
				case <-tick.C:
					if tasksProcessedWithinOnePeriod > 0 {
						tasksProcessedWithinOnePeriod = 0
						continue
					}
					return
				}
			}
		}()
	}
}

func NewRateLimitCacheImpl(client Client, timeSource utils.TimeSource, jitterRand *rand.Rand,
	expirationJitterMaxSeconds int64, localCache *freecache.Cache, statsManager stats.Manager, nearLimitRatio float32, cacheKeyPrefix string,
	useCalendarMonth bool, weekStart time.Weekday, yearStart time.Month, opts ...limiter.Option,
) limiter.RateLimitCache {
	return &rateLimitMemcacheImpl{
		client:                     client,
		timeSource:                 timeSource,
		jitterRand:                 jitterRand,
		expirationJitterMaxSeconds: expirationJitterMaxSeconds,
		localCache:                 localCache,
		nearLimitRatio:             nearLimitRatio,
		baseRateLimiter:            limiter.NewBaseRateLimit(timeSource, jitterRand, expirationJitterMaxSeconds, localCache, nearLimitRatio, cacheKeyPrefix, statsManager, useCalendarMonth, weekStart, yearStart, opts...),
	}
}

func NewRateLimitCacheImplFromSettings(s settings.Settings, timeSource utils.TimeSource, jitterRand *rand.Rand,
	localCache *freecache.Cache, scope gostats.Scope, statsManager stats.Manager,
) limiter.RateLimitCache {
	// Validated in settings.NewSettings.
	weekStart, _ := utils.ParseWeekday(s.WeekRateLimitResetDay)

	return NewRateLimitCacheImpl(
		CollectStats(newMemcacheFromSettings(s), scope.Scope("memcache")),
		timeSource,
		jitterRand,
		s.ExpirationJitterMaxSeconds,
		localCache,
		statsManager,
		s.NearLimitRatio,
		s.CacheKeyPrefix,
		s.UseCalendarMonthRateLimit,
		weekStart,
		s.CalendarYearStartMonth(),
		limiter.WithDefaultAlgorithm(config.Algorithm(s.RateLimitAlgorithm)),
	)
}
