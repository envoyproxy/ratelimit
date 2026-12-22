package redis

import (
	"math/rand"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"

	"github.com/envoyproxy/ratelimit/src/stats"

	"github.com/coocood/freecache"
	pb "github.com/envoyproxy/go-control-plane/envoy/service/ratelimit/v3"
	logger "github.com/sirupsen/logrus"
	"golang.org/x/net/context"

	"github.com/envoyproxy/ratelimit/src/assert"
	"github.com/envoyproxy/ratelimit/src/config"
	"github.com/envoyproxy/ratelimit/src/limiter"
	"github.com/envoyproxy/ratelimit/src/utils"
)

var tracer = otel.Tracer("redis.fixedCacheImpl")

type fixedRateLimitCacheImpl struct {
	client Client
	// Optional Client for a dedicated cache of per second limits.
	// If this client is nil, then the Cache will use the client for all
	// limits regardless of unit. If this client is not nil, then it
	// is used for limits that have a SECOND unit.
	perSecondClient                    Client
	stopCacheKeyIncrementWhenOverlimit bool
	baseRateLimiter                    *limiter.BaseRateLimiter
}

func pipelineAppend(client Client, pipeline *Pipeline, key string, hitsAddend uint64, result *uint64, expirationSeconds int64) {
	*pipeline = client.PipeAppend(*pipeline, result, "INCRBY", key, hitsAddend)
	*pipeline = client.PipeAppend(*pipeline, nil, "EXPIRE", key, expirationSeconds)
}

func pipelineAppendDecrement(client Client, pipeline *Pipeline, key string, hitsAddend uint64, result *uint64, expirationSeconds int64) {
	// EVAL's first positional argument is the script body, not the key, so the
	// real cache key must be passed explicitly as the routing key. Otherwise, in
	// Redis Cluster mode the command would be routed using the script text,
	// causing MOVED/CROSSSLOT errors or misrouting.
	*pipeline = client.PipeAppendWithRoutingKey(*pipeline, key, result, "EVAL", limiter.DecrementScript, 1, key, hitsAddend, expirationSeconds)
}

func (this *fixedRateLimitCacheImpl) selectPipeline(cacheKey limiter.CacheKey, pipeline *Pipeline, perSecondPipeline *Pipeline) (Client, *Pipeline) {
	if this.perSecondClient != nil && cacheKey.PerSecond {
		if *perSecondPipeline == nil {
			*perSecondPipeline = Pipeline{}
		}
		return this.perSecondClient, perSecondPipeline
	}
	if *pipeline == nil {
		*pipeline = Pipeline{}
	}
	return this.client, pipeline
}

func pipelineAppendtoGet(client Client, pipeline *Pipeline, key string, result *uint64) {
	*pipeline = client.PipeAppend(*pipeline, result, "GET", key)
}

func (this *fixedRateLimitCacheImpl) getHitsAddendValue(hitsAddend uint64, isCacheKeyOverlimit, isCacheKeyNearlimit,
	isNearLimit bool,
) uint64 {
	// If stopCacheKeyIncrementWhenOverlimit is false, then we always increment the cache key.
	if !this.stopCacheKeyIncrementWhenOverlimit {
		return hitsAddend
	}

	// If stopCacheKeyIncrementWhenOverlimit is true, and one of the keys is over limit, then
	// we do not increment the cache key.
	if isCacheKeyOverlimit {
		return 0
	}

	// If stopCacheKeyIncrementWhenOverlimit is true, and none of the keys are over limit, then
	// to check if any of the keys are near limit. If none of the keys are near limit,
	// then we increment the cache key.
	if !isCacheKeyNearlimit {
		return hitsAddend
	}

	// If stopCacheKeyIncrementWhenOverlimit is true, and some of the keys are near limit, then
	// we only increment the cache key if the key is near limit.
	if isNearLimit {
		return hitsAddend
	}

	return 0
}

func (this *fixedRateLimitCacheImpl) DoLimit(
	ctx context.Context,
	request *pb.RateLimitRequest,
	limits []*config.RateLimit,
) []*pb.RateLimitResponse_DescriptorStatus {
	logger.Debugf("starting cache lookup")

	isCheck := request.QuotaMode == pb.QuotaMode_CHECK
	isConsume := request.QuotaMode == pb.QuotaMode_CONSUME
	hitsAddends := utils.GetHitsAddends(request)

	// First build a list of all cache keys that we are actually going to hit.
	cacheKeys := this.baseRateLimiter.GenerateCacheKeys(request, limits, hitsAddends)

	isOverLimitWithLocalCache := make([]bool, len(request.Descriptors))
	results := make([]uint64, len(request.Descriptors))
	currentCount := make([]uint64, len(request.Descriptors))
	// Hits added per key and the key's TTL: a sliding window takes back the hits it rejects.
	increments := make([]uint64, len(request.Descriptors))
	expirations := make([]int64, len(request.Descriptors))
	var pipeline, perSecondPipeline, pipelineToGet, perSecondPipelineToGet Pipeline

	overlimitIndexes := make([]bool, len(request.Descriptors))
	nearlimitIndexes := make([]bool, len(request.Descriptors))
	isCacheKeyOverlimit := false
	isCacheKeyNearlimit := false

	// Check if any of the keys are already over the limit in local cache.
	// Negative hits and CONSUME skip this check so updates always execute.
	for i, cacheKey := range cacheKeys {
		if isCheck {
			assert.Assert(!hitsAddends[i].IsNegative)
		}
		if cacheKey.Key == "" || hitsAddends[i].IsNegative || isConsume {
			continue
		}

		// Check if key is over the limit in local cache.
		if this.baseRateLimiter.IsOverLimitWithLocalCache(cacheKey.Key) {
			if limits[i].ShadowMode {
				logger.Debugf("Cache key %s would be rate limited but shadow mode is enabled on this rule", cacheKey.Key)
			} else {
				logger.Debugf("cache key is over the limit: %s", cacheKey.Key)
			}
			isCacheKeyOverlimit = true
			isOverLimitWithLocalCache[i] = true
			overlimitIndexes[i] = true
		}
	}

	// If none of the keys are over limit in local cache and stopCacheKeyIncrementWhenOverlimit is true,
	// check whether any key is at the over-limit threshold in Redis. Skip this pre-read for CHECK
	// (the main pipeline below already issues GET) and CONSUME (updates apply unconditionally).
	if this.stopCacheKeyIncrementWhenOverlimit && !isCacheKeyOverlimit && !isCheck && !isConsume {
		for i, cacheKey := range cacheKeys {
			if cacheKey.Key == "" || hitsAddends[i].IsNegative {
				continue
			}

			if this.perSecondClient != nil && cacheKey.PerSecond {
				if perSecondPipelineToGet == nil {
					perSecondPipelineToGet = Pipeline{}
				}
				pipelineAppendtoGet(this.perSecondClient, &perSecondPipelineToGet, cacheKey.Key, &currentCount[i])
			} else {
				if pipelineToGet == nil {
					pipelineToGet = Pipeline{}
				}
				pipelineAppendtoGet(this.client, &pipelineToGet, cacheKey.Key, &currentCount[i])
				if cacheKey.Sliding != nil {
					pipelineAppendtoGet(this.client, &pipelineToGet, cacheKey.Sliding.PreviousKey, &cacheKey.Sliding.PreviousHits)
				}
			}
		}

		if pipelineToGet != nil {
			checkError(this.client.PipeDo(ctx, pipelineToGet))
		}
		if perSecondPipelineToGet != nil {
			checkError(this.perSecondClient.PipeDo(ctx, perSecondPipelineToGet))
		}

		for i, cacheKey := range cacheKeys {
			if cacheKey.Key == "" || hitsAddends[i].IsNegative {
				continue
			}
			// Now fetch the pipeline.
			limitBeforeIncrease := currentCount[i]
			limitAfterIncrease := limitBeforeIncrease + hitsAddends[i].Value

			limitInfo := limiter.NewRateLimitInfoForCacheKey(limits[i], cacheKey, limitBeforeIncrease, limitAfterIncrease)

			if this.baseRateLimiter.IsOverLimitThresholdReached(limitInfo) {
				nearlimitIndexes[i] = true
				isCacheKeyNearlimit = true
			}
		}
	}

	// Now, actually setup the pipeline to increase/decrease the usage of cache key, skipping empty cache keys.
	for i, cacheKey := range cacheKeys {
		if cacheKey.Key == "" || overlimitIndexes[i] {
			continue
		}

		logger.Debugf("looking up cache key: %s", cacheKey.Key)

		client, p := this.selectPipeline(cacheKey, &pipeline, &perSecondPipeline)
		if cacheKey.Sliding != nil {
			pipelineAppendtoGet(client, p, cacheKey.Sliding.PreviousKey, &cacheKey.Sliding.PreviousHits)
		}
		if isCheck || (isConsume && hitsAddends[i].Value == 0) {
			pipelineAppendtoGet(client, p, cacheKey.Key, &results[i])
			continue
		}

		expirationSeconds := this.baseRateLimiter.ExpirationSecondsForCacheKey(cacheKey, limits[i].Limit.Unit)
		if this.baseRateLimiter.ExpirationJitterMaxSeconds > 0 {
			expirationSeconds += this.baseRateLimiter.JitterRand.Int63n(this.baseRateLimiter.ExpirationJitterMaxSeconds)
		}
		expirations[i] = expirationSeconds

		if hitsAddends[i].IsNegative {
			pipelineAppendDecrement(client, p, cacheKey.Key, hitsAddends[i].Value, &results[i], expirationSeconds)
		} else if isConsume {
			pipelineAppend(client, p, cacheKey.Key, hitsAddends[i].Value, &results[i], expirationSeconds)
		} else {
			increments[i] = this.getHitsAddendValue(hitsAddends[i].Value,
				isCacheKeyOverlimit, isCacheKeyNearlimit, nearlimitIndexes[i])
			pipelineAppend(client, p, cacheKey.Key, increments[i], &results[i], expirationSeconds)
		}
	}

	// Generate trace
	_, span := tracer.Start(
		ctx, "Redis Pipeline Execution",
		trace.WithAttributes(
			attribute.Int("pipeline length", len(pipeline)),
			attribute.Int("perSecondPipeline length", len(perSecondPipeline)),
		),
	)
	defer span.End()

	if pipeline != nil {
		checkError(this.client.PipeDo(ctx, pipeline))
	}
	if perSecondPipeline != nil {
		checkError(this.perSecondClient.PipeDo(ctx, perSecondPipeline))
	}

	// Now fetch the pipeline.
	responseDescriptorStatuses := make([]*pb.RateLimitResponse_DescriptorStatus,
		len(request.Descriptors))
	var rollbackPipeline Pipeline
	var rolledBack uint64
	for i, cacheKey := range cacheKeys {
		if isCheck {
			responseDescriptorStatuses[i] = this.baseRateLimiter.GetResponseDescriptorStatusForCheck(
				cacheKey.Key, limits[i], results[i]+cacheKey.Sliding.Carried(), hitsAddends[i].Value, isOverLimitWithLocalCache[i])
		} else if hitsAddends[i].IsNegative {
			// Negative hits (refunds) always return OK with the remaining capacity,
			// even if the post-decrement counter is still above the limit.
			responseDescriptorStatuses[i] = this.baseRateLimiter.GetResponseDescriptorStatusForNegativeHits(
				cacheKey.Key, limits[i], results[i]+cacheKey.Sliding.Carried())
		} else {
			limitAfterIncrease := results[i]
			limitBeforeIncrease := limitAfterIncrease - hitsAddends[i].Value

			limitInfo := limiter.NewRateLimitInfoForCacheKey(limits[i], cacheKey, limitBeforeIncrease, limitAfterIncrease)

			// Rejected hits would count again in the next window. Never per second: main client.
			if cacheKey.Sliding != nil && increments[i] > 0 && this.baseRateLimiter.IsOverLimitThresholdReached(limitInfo) {
				// Floored, and a no-op on a missing key: a refund or the expiry may come before the rollback.
				pipelineAppendDecrement(this.client, &rollbackPipeline, cacheKey.Key, increments[i], &rolledBack, expirations[i])
			}

			responseDescriptorStatuses[i] = this.baseRateLimiter.GetResponseDescriptorStatus(cacheKey.Key,
				limitInfo, isOverLimitWithLocalCache[i], hitsAddends[i].Value)
		}
	}

	if rollbackPipeline != nil {
		checkError(this.client.PipeDo(ctx, rollbackPipeline))
	}

	return responseDescriptorStatuses
}

// Flush() is a no-op with redis since quota reads and updates happen synchronously.
func (this *fixedRateLimitCacheImpl) Flush() {}

func NewFixedRateLimitCacheImpl(client Client, perSecondClient Client, timeSource utils.TimeSource,
	jitterRand *rand.Rand, expirationJitterMaxSeconds int64, localCache *freecache.Cache, nearLimitRatio float32, cacheKeyPrefix string, statsManager stats.Manager,
	stopCacheKeyIncrementWhenOverlimit bool, useCalendarMonth bool, weekStart time.Weekday, yearStart time.Month,
	opts ...limiter.Option,
) limiter.RateLimitCache {
	return &fixedRateLimitCacheImpl{
		client:                             client,
		perSecondClient:                    perSecondClient,
		stopCacheKeyIncrementWhenOverlimit: stopCacheKeyIncrementWhenOverlimit,
		baseRateLimiter:                    limiter.NewBaseRateLimit(timeSource, jitterRand, expirationJitterMaxSeconds, localCache, nearLimitRatio, cacheKeyPrefix, statsManager, useCalendarMonth, weekStart, yearStart, opts...),
	}
}
