package settings

import (
	"crypto/tls"
	"fmt"
	"time"

	"github.com/kelseyhightower/envconfig"
	"google.golang.org/grpc"

	"github.com/envoyproxy/ratelimit/src/utils"
)

type Settings struct {
	// runtime options
	// Optional unary interceptor for the gRPC server; the runner installs its stats reporter here.
	GrpcUnaryInterceptor grpc.UnaryServerInterceptor
	// Server listen address config
	Host      string `envconfig:"HOST" default:"0.0.0.0"`
	Port      int    `envconfig:"PORT" default:"8080"`
	DebugHost string `envconfig:"DEBUG_HOST" default:"0.0.0.0"`
	DebugPort int    `envconfig:"DEBUG_PORT" default:"6070"`

	// GRPC server settings
	// If GrpcUds is set we'll listen on the specified unix domain socket address
	// rather then GrpcHost:GrpcPort. e.g. GrpcUds=/tmp/ratelimit.sock
	GrpcUds  string `envconfig:"GRPC_UDS" default:""`
	GrpcHost string `envconfig:"GRPC_HOST" default:"0.0.0.0"`
	GrpcPort int    `envconfig:"GRPC_PORT" default:"8081"`
	// GrpcServerTlsConfig configures grpc for the server
	GrpcServerTlsConfig *tls.Config
	// GrpcMaxConnectionAge is a duration for the maximum amount of time a connection may exist before it will be closed by sending a GoAway.
	// A random jitter of +/-10% will be added to MaxConnectionAge to spread out connection storms.
	GrpcMaxConnectionAge time.Duration `envconfig:"GRPC_MAX_CONNECTION_AGE" default:"24h" description:"Duration a connection may exist before it will be closed by sending a GoAway."`
	// GrpcMaxConnectionAgeGrace is an additive period after MaxConnectionAge after which the connection will be forcibly closed.
	GrpcMaxConnectionAgeGrace time.Duration `envconfig:"GRPC_MAX_CONNECTION_AGE_GRACE" default:"1h" description:"Period after MaxConnectionAge after which the connection will be forcibly closed."`
	// GrpcMaxConcurrentStreams bounds the number of concurrent calls (streams)
	// on each gRPC connection. 0 keeps the gRPC default (unbounded).
	GrpcMaxConcurrentStreams uint32 `envconfig:"GRPC_MAX_CONCURRENT_STREAMS" default:"0"`
	// GrpcServerUseTLS enables gprc connections to server over TLS
	GrpcServerUseTLS bool `envconfig:"GRPC_SERVER_USE_TLS" default:"false"`
	// Allow to set the server certificate and key for TLS connections.
	// 	GrpcServerTlsCert is the path to the file containing the server cert chain
	GrpcServerTlsCert string `envconfig:"GRPC_SERVER_TLS_CERT" default:""`
	// 	GrpcServerTlsKey is the path to the file containing the server private key
	GrpcServerTlsKey string `envconfig:"GRPC_SERVER_TLS_KEY" default:""`
	// GrpcClientTlsCACert is the path to the file containing the client CA certificate.
	// Use for validating client certificate
	GrpcClientTlsCACert string `envconfig:"GRPC_CLIENT_TLS_CACERT" default:""`
	// GrpcClientTlsSAN is the SAN to validate from the client cert during mTLS auth
	GrpcClientTlsSAN string `envconfig:"GRPC_CLIENT_TLS_SAN" default:""`
	// Logging settings
	LogLevel  string `envconfig:"LOG_LEVEL" default:"WARN"`
	LogFormat string `envconfig:"LOG_FORMAT" default:"text"`

	// Rate limit configuration
	// ConfigType is the method of configuring rate limits. Possible values "FILE", "GRPC_XDS_SOTW".
	ConfigType string `envconfig:"CONFIG_TYPE" default:"FILE"`
	// ForceStartWithoutInitialConfig enables start the server without initial rate limit config event
	ForceStartWithoutInitialConfig bool `envconfig:"FORCE_START_WITHOUT_INITIAL_CONFIG" default:"false"`

	// xDS rate limit configuration
	// ConfigGrpcXdsNodeId is the Node ID. xDS server should set snapshots to this Node ID
	ConfigGrpcXdsNodeId                     string            `envconfig:"CONFIG_GRPC_XDS_NODE_ID" default:"default"`
	ConfigGrpcXdsNodeMetadata               string            `envconfig:"CONFIG_GRPC_XDS_NODE_METADATA" default:""` // eg: "key1:val1,key2=val2"
	ConfigGrpcXdsServerUrl                  string            `envconfig:"CONFIG_GRPC_XDS_SERVER_URL" default:"localhost:18000"`
	ConfigGrpcXdsServerConnectRetryInterval time.Duration     `envconfig:"CONFIG_GRPC_XDS_SERVER_CONNECT_RETRY_INTERVAL" default:"3s"`
	ConfigGrpcXdsClientAdditionalHeaders    map[string]string `envconfig:"CONFIG_GRPC_XDS_CLIENT_ADDITIONAL_HEADERS" default:""`

	// xDS config server TLS configurations
	ConfigGrpcXdsTlsConfig       *tls.Config
	ConfigGrpcXdsServerUseTls    bool   `envconfig:"CONFIG_GRPC_XDS_SERVER_USE_TLS" default:"false"`
	ConfigGrpcXdsClientTlsCert   string `envconfig:"CONFIG_GRPC_XDS_CLIENT_TLS_CERT" default:""`
	ConfigGrpcXdsClientTlsKey    string `envconfig:"CONFIG_GRPC_XDS_CLIENT_TLS_KEY" default:""`
	ConfigGrpcXdsServerTlsCACert string `envconfig:"CONFIG_GRPC_XDS_SERVER_TLS_CACERT" default:""`
	// GrpcClientTlsSAN is the SAN to validate from the client cert during mTLS auth
	ConfigGrpcXdsServerTlsSAN string `envconfig:"CONFIG_GRPC_XDS_SERVER_TLS_SAN" default:""`

	// xDS client backoff configuration
	XdsClientBackoffInitialInterval time.Duration `envconfig:"XDS_CLIENT_BACKOFF_INITIAL_INTERVAL" default:"10s"`
	XdsClientBackoffMaxInterval     time.Duration `envconfig:"XDS_CLIENT_BACKOFF_MAX_INTERVAL" default:"60s"`
	XdsClientBackoffRandomFactor    float64       `envconfig:"XDS_CLIENT_BACKOFF_RANDOM_FACTOR" default:"0.5"`
	XdsClientBackoffJitter          bool          `envconfig:"XDS_CLIENT_BACKOFF_JITTER" default:"true"`

	// xDS client gRPC options
	XdsClientGrpcOptionsMaxMsgSizeInBytes int `envconfig:"XDS_CLIENT_MAX_MSG_SIZE_IN_BYTES" default:""`

	// Stats-related settings
	UseDogStatsd                         bool              `envconfig:"USE_DOG_STATSD" default:"false"`
	UseDogStatsdMogrifiers               []string          `envconfig:"USE_DOG_STATSD_MOGRIFIERS" default:""`
	UseStatsd                            bool              `envconfig:"USE_STATSD" default:"true"`
	StatsdHost                           string            `envconfig:"STATSD_HOST" default:"localhost"`
	StatsdPort                           int               `envconfig:"STATSD_PORT" default:"8125"`
	ExtraTags                            map[string]string `envconfig:"EXTRA_TAGS" default:""`
	StatsFlushInterval                   time.Duration     `envconfig:"STATS_FLUSH_INTERVAL" default:"10s"`
	DisableStats                         bool              `envconfig:"DISABLE_STATS" default:"false"`
	SanitizeDescriptorMetricDots         bool              `envconfig:"SANITIZE_DESCRIPTOR_METRIC_DOTS" default:"false"`
	UsePrometheus                        bool              `envconfig:"USE_PROMETHEUS" default:"false"`
	PrometheusAddr                       string            `envconfig:"PROMETHEUS_ADDR" default:":9090"`
	PrometheusPath                       string            `envconfig:"PROMETHEUS_PATH" default:"/metrics"`
	PrometheusMapperYaml                 string            `envconfig:"PROMETHEUS_MAPPER_YAML" default:""`
	PrometheusResponseTimeAsMilliseconds bool              `envconfig:"PROMETHEUS_RESPONSE_TIME_AS_MILLISECONDS" default:"false"`

	// Settings for rate limit configuration
	RuntimePath           string `envconfig:"RUNTIME_ROOT" default:"/srv/runtime_data/current"`
	RuntimeSubdirectory   string `envconfig:"RUNTIME_SUBDIRECTORY"`
	RuntimeAppDirectory   string `envconfig:"RUNTIME_APPDIRECTORY" default:"config"`
	RuntimeIgnoreDotFiles bool   `envconfig:"RUNTIME_IGNOREDOTFILES" default:"false"`
	RuntimeWatchRoot      bool   `envconfig:"RUNTIME_WATCH_ROOT" default:"true"`

	// Settings for all cache types
	ExpirationJitterMaxSeconds         int64   `envconfig:"EXPIRATION_JITTER_MAX_SECONDS" default:"300"`
	LocalCacheSizeInBytes              int     `envconfig:"LOCAL_CACHE_SIZE_IN_BYTES" default:"0"`
	NearLimitRatio                     float32 `envconfig:"NEAR_LIMIT_RATIO" default:"0.8"`
	CacheKeyPrefix                     string  `envconfig:"CACHE_KEY_PREFIX" default:""`
	BackendType                        string  `envconfig:"BACKEND_TYPE" default:"redis"`
	StopCacheKeyIncrementWhenOverlimit bool    `envconfig:"STOP_CACHE_KEY_INCREMENT_WHEN_OVERLIMIT" default:"false"`
	// UseCalendarMonthRateLimit switches MONTH-unit rate limits to a true calendar
	// month window (the 1st through the last day of the month, UTC) for cache key
	// bucketing, TTL/expiration, and the reported reset time. Defaults to false,
	// which preserves the legacy behavior of a fixed 30-day rolling window counted
	// from the Unix epoch, so enabling this for existing MONTH limits changes when
	// they reset and is opt-in.
	UseCalendarMonthRateLimit bool `envconfig:"USE_CALENDAR_MONTH_RATE_LIMIT" default:"false"`
	// WeekRateLimitResetDay sets the day of the week on which WEEK-unit rate-limit windows
	// reset (00:00 UTC); each window begins on that day and lasts 7 days. Valid values
	// (case-insensitive): Sunday, Monday, Tuesday, Wednesday, Thursday, Friday, Saturday.
	// Defaults to Thursday, which preserves the historical behaviour (Unix epoch 0 was a
	// Thursday, so epoch-division always snapped on Thursdays). An unrecognised value fails
	// at startup.
	WeekRateLimitResetDay string `envconfig:"WEEK_RATE_LIMIT_RESET_DAY" default:"Thursday"`
	// UseCalendarYearRateLimit switches YEAR-unit rate limits to a calendar-aligned
	// year beginning at 00:00 UTC on the 1st of YearRateLimitStartMonth, for cache key
	// bucketing, TTL/expiration, and the reported reset time. Defaults to false, which
	// preserves the legacy fixed 365-day window counted from the Unix epoch, so enabling
	// this for existing YEAR limits changes when they reset and is opt-in.
	UseCalendarYearRateLimit bool `envconfig:"USE_CALENDAR_YEAR_RATE_LIMIT" default:"false"`
	// YearRateLimitStartMonth sets the month on which calendar-aligned YEAR windows begin,
	// for example April for a fiscal year ending March 31. Valid values (case-insensitive):
	// January through December. Only used when UseCalendarYearRateLimit is true. An
	// unrecognised value fails at startup.
	YearRateLimitStartMonth string `envconfig:"YEAR_RATE_LIMIT_START_MONTH" default:"January"`

	// Settings for optional returning of custom headers
	RateLimitResponseHeadersEnabled bool `envconfig:"LIMIT_RESPONSE_HEADERS_ENABLED" default:"false"`
	// value: the current limit
	HeaderRatelimitLimit string `envconfig:"LIMIT_LIMIT_HEADER" default:"RateLimit-Limit"`
	// value: remaining count
	HeaderRatelimitRemaining string `envconfig:"LIMIT_REMAINING_HEADER" default:"RateLimit-Remaining"`
	// value: remaining seconds
	HeaderRatelimitReset string `envconfig:"LIMIT_RESET_HEADER" default:"RateLimit-Reset"`
	// Return limit and remaining headers for the closest descriptor of each unit.
	RateLimitPerUnitHeadersEnabled bool `envconfig:"LIMIT_PER_UNIT_HEADERS_ENABLED" default:"false"`

	// Settings for optional injection of rate limit headers into the upstream request (request_headers_to_add)
	RateLimitRequestHeadersEnabled bool `envconfig:"LIMIT_REQUEST_HEADERS_ENABLED" default:"false"`
	// header name for the current limit value injected into the upstream request
	HeaderRequestRatelimitLimit string `envconfig:"LIMIT_REQUEST_LIMIT_HEADER" default:"RateLimit-Limit"`
	// header name for the remaining count injected into the upstream request
	HeaderRequestRatelimitRemaining string `envconfig:"LIMIT_REQUEST_REMAINING_HEADER" default:"RateLimit-Remaining"`
	// header name for the reset seconds injected into the upstream request
	HeaderRequestRatelimitReset string `envconfig:"LIMIT_REQUEST_RESET_HEADER" default:"RateLimit-Reset"`

	// Health-check settings
	HealthyWithAtLeastOneConfigLoaded bool `envconfig:"HEALTHY_WITH_AT_LEAST_ONE_CONFIG_LOADED" default:"false"`

	// Redis settings
	RedisSocketType string `envconfig:"REDIS_SOCKET_TYPE" default:"unix"`
	RedisType       string `envconfig:"REDIS_TYPE" default:"SINGLE"`
	RedisUrl        string `envconfig:"REDIS_URL" default:"/var/run/nutcracker/ratelimit.sock"`
	RedisPoolSize   int    `envconfig:"REDIS_POOL_SIZE" default:"10"`
	RedisAuth       string `envconfig:"REDIS_AUTH" default:""`
	RedisAuthFile   string `envconfig:"REDIS_AUTH_FILE" default:""`
	RedisAwsIamAuth bool   `envconfig:"REDIS_AWS_IAM_AUTH" default:"false"`
	// A serverless cache's name, or a node-based cache's replication group ID. Never the endpoint hostname.
	RedisAwsIamCacheName  string `envconfig:"REDIS_AWS_IAM_CACHE_NAME" default:""`
	RedisAwsIamUserId     string `envconfig:"REDIS_AWS_IAM_USER_ID" default:""`
	RedisAwsIamServerless bool   `envconfig:"REDIS_AWS_IAM_SERVERLESS" default:"false"`
	RedisAwsIamRegion     string `envconfig:"REDIS_AWS_IAM_REGION" default:""`
	RedisGcpIamAuth       bool   `envconfig:"REDIS_GCP_IAM_AUTH" default:"false"`
	RedisTls              bool   `envconfig:"REDIS_TLS" default:"false"`
	// TODO: Make this setting configurable out of the box instead of having to provide it through code.
	RedisTlsConfig *tls.Config
	// Allow to set the client certificate and key for TLS connections.
	RedisTlsClientCert               string `envconfig:"REDIS_TLS_CLIENT_CERT" default:""`
	RedisTlsClientKey                string `envconfig:"REDIS_TLS_CLIENT_KEY" default:""`
	RedisTlsCACert                   string `envconfig:"REDIS_TLS_CACERT" default:""`
	RedisTlsSkipHostnameVerification bool   `envconfig:"REDIS_TLS_SKIP_HOSTNAME_VERIFICATION" default:"false"`

	// RedisPipelineWindow sets the WriteFlushInterval for radix v4 connections.
	// This controls how often buffered writes are flushed to the network connection.
	// When set to a non-zero value, radix v4 will buffer multiple concurrent write operations
	// and flush them together, reducing system calls and improving throughput.
	// If zero, each write is flushed immediately (no buffering).
	// Required for Redis Cluster mode. Recommended value: 150us-500us.
	// See: https://pkg.go.dev/github.com/mediocregopher/radix/v4#Dialer
	RedisPipelineWindow time.Duration `envconfig:"REDIS_PIPELINE_WINDOW" default:"0"`
	// RedisPipelineLimit is DEPRECATED and unused in radix v4.
	// This setting has no effect. Radix v4 does not support explicit pipeline size limits.
	// Write buffering is controlled solely by RedisPipelineWindow (WriteFlushInterval).
	RedisPipelineLimit int `envconfig:"REDIS_PIPELINE_LIMIT" default:"0"`
	// RedisClusterPipelineParallelism controls how many per-key pipeline groups
	// can be executed concurrently in Redis Cluster mode.
	//   - 0: auto, bounded to REDIS_POOL_SIZE
	//   - 1: serial legacy behavior (default)
	//   - >1: bounded parallelism, capped to REDIS_POOL_SIZE
	RedisClusterPipelineParallelism int    `envconfig:"REDIS_CLUSTER_PIPELINE_PARALLELISM" default:"1"`
	RedisPerSecond                  bool   `envconfig:"REDIS_PERSECOND" default:"false"`
	RedisPerSecondSocketType        string `envconfig:"REDIS_PERSECOND_SOCKET_TYPE" default:"unix"`
	RedisPerSecondType              string `envconfig:"REDIS_PERSECOND_TYPE" default:"SINGLE"`
	RedisPerSecondUrl               string `envconfig:"REDIS_PERSECOND_URL" default:"/var/run/nutcracker/ratelimitpersecond.sock"`
	RedisPerSecondPoolSize          int    `envconfig:"REDIS_PERSECOND_POOL_SIZE" default:"10"`
	RedisPerSecondAuth              string `envconfig:"REDIS_PERSECOND_AUTH" default:""`
	RedisPerSecondAuthFile          string `envconfig:"REDIS_PERSECOND_AUTH_FILE" default:""`
	RedisPerSecondAwsIamAuth        bool   `envconfig:"REDIS_PERSECOND_AWS_IAM_AUTH" default:"false"`
	RedisPerSecondAwsIamCacheName   string `envconfig:"REDIS_PERSECOND_AWS_IAM_CACHE_NAME" default:""`
	RedisPerSecondAwsIamUserId      string `envconfig:"REDIS_PERSECOND_AWS_IAM_USER_ID" default:""`
	RedisPerSecondAwsIamServerless  bool   `envconfig:"REDIS_PERSECOND_AWS_IAM_SERVERLESS" default:"false"`
	RedisPerSecondAwsIamRegion      string `envconfig:"REDIS_PERSECOND_AWS_IAM_REGION" default:""`
	RedisPerSecondGcpIamAuth        bool   `envconfig:"REDIS_PERSECOND_GCP_IAM_AUTH" default:"false"`
	RedisPerSecondTls               bool   `envconfig:"REDIS_PERSECOND_TLS" default:"false"`
	// RedisSentinelAuth is the password for authenticating to Redis Sentinel nodes (not the Redis master/replica).
	// This is separate from RedisAuth which is used for authenticating to the Redis master/replica nodes.
	// If empty, no authentication will be attempted when connecting to Sentinel nodes.
	RedisSentinelAuth string `envconfig:"REDIS_SENTINEL_AUTH" default:""`
	// RedisPerSecondSentinelAuth is the password for authenticating to per-second Redis Sentinel nodes.
	// This is separate from RedisPerSecondAuth which is used for authenticating to the Redis master/replica nodes.
	// If empty, no authentication will be attempted when connecting to per-second Sentinel nodes.
	RedisPerSecondSentinelAuth string `envconfig:"REDIS_PERSECOND_SENTINEL_AUTH" default:""`
	// RedisPerSecondPipelineWindow sets the WriteFlushInterval for per-second redis connections.
	// See comments of RedisPipelineWindow for details.
	RedisPerSecondPipelineWindow time.Duration `envconfig:"REDIS_PERSECOND_PIPELINE_WINDOW" default:"0"`
	// RedisPerSecondPipelineLimit is DEPRECATED and unused in radix v4.
	// See comments of RedisPipelineLimit for details.
	RedisPerSecondPipelineLimit int `envconfig:"REDIS_PERSECOND_PIPELINE_LIMIT" default:"0"`
	// RedisPerSecondClusterPipelineParallelism controls per-key pipeline group
	// concurrency for per-second Redis Cluster mode.
	// See comments of RedisClusterPipelineParallelism for details.
	RedisPerSecondClusterPipelineParallelism int `envconfig:"REDIS_PERSECOND_CLUSTER_PIPELINE_PARALLELISM" default:"1"`
	// Enable healthcheck to check Redis Connection. If there is no active connection, healthcheck failed.
	RedisHealthCheckActiveConnection bool `envconfig:"REDIS_HEALTH_CHECK_ACTIVE_CONNECTION" default:"false"`
	// RedisHealthCheckPingInterval enables a probe that PINGs each Redis at this
	// interval and fails the health check after RedisHealthCheckFailureThreshold
	// consecutive failures (and recovers after one success). 0 disables it.
	RedisHealthCheckPingInterval time.Duration `envconfig:"REDIS_HEALTH_CHECK_PING_INTERVAL" default:"0"`
	// RedisHealthCheckFailureThreshold is the number of consecutive failed PINGs
	// before the health check fails.
	RedisHealthCheckFailureThreshold int `envconfig:"REDIS_HEALTH_CHECK_FAILURE_THRESHOLD" default:"3"`
	// RedisCloseConnectionOnReadOnlyError closes a pooled Redis connection when a command
	// on it fails with a READONLY error reply, so the pool re-dials through the configured
	// address. After a master->replica failover in deployments that fail over by repointing
	// an address at the new master (a Kubernetes Service, DNS, or a proxy), the demoted
	// master keeps established connections open and every write on them fails with READONLY
	// until they reconnect; enabling this makes the pool recover automatically. Applies to
	// both the main and the per-second Redis clients.
	RedisCloseConnectionOnReadOnlyError bool `envconfig:"REDIS_CLOSE_CONNECTION_ON_READONLY_ERROR" default:"false"`
	// RedisTimeout sets the timeout for Redis connection and I/O operations.
	// Reads and writes use it too unless RedisIoTimeout is set.
	RedisTimeout time.Duration `envconfig:"REDIS_TIMEOUT" default:"10s"`
	// RedisPerSecondTimeout sets the timeout for per-second Redis connection and I/O operations.
	// Reads and writes use it too unless RedisPerSecondIoTimeout is set.
	RedisPerSecondTimeout time.Duration `envconfig:"REDIS_PERSECOND_TIMEOUT" default:"10s"`
	// RedisIoTimeout bounds how long a Redis connection waits for a reply, or
	// for a write to be accepted, before it is closed and replaced. Unset means
	// RedisTimeout; 0 disables it.
	RedisIoTimeout *time.Duration `envconfig:"REDIS_IO_TIMEOUT"`
	// RedisPerSecondIoTimeout is RedisIoTimeout for the per-second Redis.
	RedisPerSecondIoTimeout *time.Duration `envconfig:"REDIS_PERSECOND_IO_TIMEOUT"`
	// RedisMaxInflight bounds the number of Redis commands (pipelines) in
	// flight per Redis client; further commands fail right away. Commands a
	// caller stopped waiting for count until Redis answers or the I/O timeout
	// fires. 0 means unbounded.
	RedisMaxInflight int `envconfig:"REDIS_MAX_INFLIGHT" default:"0"`
	// RedisPerSecondMaxInflight is RedisMaxInflight for the per-second Redis.
	RedisPerSecondMaxInflight int `envconfig:"REDIS_PERSECOND_MAX_INFLIGHT" default:"0"`
	// RedisTcpKeepAlive sets the TCP keepalive idle time and probe interval of
	// Redis connections. A negative value disables keepalive.
	RedisTcpKeepAlive time.Duration `envconfig:"REDIS_TCP_KEEPALIVE" default:"10s"`
	// RedisPerSecondTcpKeepAlive is RedisTcpKeepAlive for the per-second Redis.
	RedisPerSecondTcpKeepAlive time.Duration `envconfig:"REDIS_PERSECOND_TCP_KEEPALIVE" default:"10s"`
	// RedisTcpUserTimeout sets TCP_USER_TIMEOUT on Redis connections (Linux
	// only): how long sent data may stay unacknowledged before the kernel closes
	// the connection. 0 leaves the OS default.
	RedisTcpUserTimeout time.Duration `envconfig:"REDIS_TCP_USER_TIMEOUT" default:"0"`
	// RedisPerSecondTcpUserTimeout is RedisTcpUserTimeout for the per-second Redis.
	RedisPerSecondTcpUserTimeout time.Duration `envconfig:"REDIS_PERSECOND_TCP_USER_TIMEOUT" default:"0"`

	// RedisPoolOnEmptyBehavior controls what happens when a command needs a
	// connection and the pool has none (Redis is unreachable and the pool is
	// re-dialing). Possible values:
	//   - "WAIT": wait for a connection, up to the request deadline (default)
	//   - "ERROR": fail right away
	//   - "CREATE": NOT SUPPORTED in radix v4 - will cause panic at startup
	RedisPoolOnEmptyBehavior string `envconfig:"REDIS_POOL_ON_EMPTY_BEHAVIOR" default:"WAIT"`

	// RedisPerSecondPoolOnEmptyBehavior controls pool-empty behavior for per-second Redis.
	// See RedisPoolOnEmptyBehavior for possible values and details.
	RedisPerSecondPoolOnEmptyBehavior string `envconfig:"REDIS_PERSECOND_POOL_ON_EMPTY_BEHAVIOR" default:"WAIT"`

	// RedisStartupInitialInterval is the initial backoff interval when retrying Redis connection at startup.
	RedisStartupInitialInterval time.Duration `envconfig:"REDIS_STARTUP_INITIAL_INTERVAL" default:"1s"`
	// RedisStartupMaxInterval is the maximum backoff interval between Redis connection retries at startup.
	RedisStartupMaxInterval time.Duration `envconfig:"REDIS_STARTUP_MAX_INTERVAL" default:"30s"`
	// RedisStartupMaxElapsedTime is the total time to keep retrying the Redis connection at startup.
	// 0 means retry indefinitely until the connection succeeds.
	RedisStartupMaxElapsedTime time.Duration `envconfig:"REDIS_STARTUP_MAX_ELAPSED_TIME" default:"0"`

	// Memcache settings
	MemcacheHostPort []string `envconfig:"MEMCACHE_HOST_PORT" default:""`
	// MemcacheMaxIdleConns sets the maximum number of idle TCP connections per memcached node.
	// The default is 2 as that is the default of the underlying library. This is the maximum
	// number of connections to memcache kept idle in pool, if a connection is needed but none
	// are idle a new connection is opened, used and closed and can be left in a time-wait state
	// which can result in high CPU usage.
	MemcacheMaxIdleConns                int           `envconfig:"MEMCACHE_MAX_IDLE_CONNS" default:"2"`
	MemcacheSrv                         string        `envconfig:"MEMCACHE_SRV" default:""`
	MemcacheSrvRefresh                  time.Duration `envconfig:"MEMCACHE_SRV_REFRESH" default:"0"`
	MemcacheTls                         bool          `envconfig:"MEMCACHE_TLS" default:"false"`
	MemcacheTlsConfig                   *tls.Config
	MemcacheTlsClientCert               string `envconfig:"MEMCACHE_TLS_CLIENT_CERT" default:""`
	MemcacheTlsClientKey                string `envconfig:"MEMCACHE_TLS_CLIENT_KEY" default:""`
	MemcacheTlsCACert                   string `envconfig:"MEMCACHE_TLS_CACERT" default:""`
	MemcacheTlsSkipHostnameVerification bool   `envconfig:"MEMCACHE_TLS_SKIP_HOSTNAME_VERIFICATION" default:"false"`

	// Should the ratelimiting be running in Global shadow-mode, ie. never report a ratelimit status, unless a rate was provided from envoy as an override
	GlobalShadowMode bool `envconfig:"SHADOW_MODE" default:"false"`

	// Should the ratelimiting be running in Global quota-mode, ie. set metadata but never report OVER_LIMIT status when quota limits are exceeded
	GlobalQuotaMode bool `envconfig:"QUOTA_MODE" default:"false"`

	ResponseDynamicMetadata bool `envconfig:"RESPONSE_DYNAMIC_METADATA" default:"false"`

	// CompliancePolicy is an install-wide TLS mode (pqc, cnsa-1.0 or cnsa-2.0) applied to the
	// gRPC server and to the connection to the xDS config server.
	CompliancePolicy string `envconfig:"COMPLIANCE_POLICY" default:""`

	// Allow merging of multiple yaml files referencing the same domain
	MergeDomainConfigurations bool `envconfig:"MERGE_DOMAIN_CONFIG" default:"false"`

	// OTLP trace settings
	TracingEnabled           bool   `envconfig:"TRACING_ENABLED" default:"false"`
	TracingServiceName       string `envconfig:"TRACING_SERVICE_NAME" default:"RateLimit"`
	TracingServiceNamespace  string `envconfig:"TRACING_SERVICE_NAMESPACE" default:""`
	TracingServiceInstanceId string `envconfig:"TRACING_SERVICE_INSTANCE_ID" default:""`
	// can only be http or gRPC
	TracingExporterProtocol string `envconfig:"TRACING_EXPORTER_PROTOCOL" default:"http"`
	// detailed setting of exporter should refer to https://opentelemetry.io/docs/reference/specification/protocol/exporter/, e.g. OTEL_EXPORTER_OTLP_ENDPOINT, OTEL_EXPORTER_OTLP_CERTIFICATE, OTEL_EXPORTER_OTLP_TIMEOUT
	// TracingSamplingRate defaults to 1 which amounts to using the `AlwaysSample` sampler
	TracingSamplingRate float64 `envconfig:"TRACING_SAMPLING_RATE" default:"1"`
}

type Option func(*Settings)

func NewSettings() Settings {
	var s Settings
	if err := envconfig.Process("", &s); err != nil {
		panic(err)
	}
	if _, err := utils.ParseWeekday(s.WeekRateLimitResetDay); err != nil {
		panic(fmt.Errorf("assigning WEEK_RATE_LIMIT_RESET_DAY: %w", err))
	}
	if _, err := utils.ParseMonth(s.YearRateLimitStartMonth); err != nil {
		panic(fmt.Errorf("assigning YEAR_RATE_LIMIT_START_MONTH: %w", err))
	}
	// When we require TLS to connect to Redis, we check if we need to connect using the provided key-pair.
	RedisTlsConfig(s.RedisTls || s.RedisPerSecondTls)(&s)
	MemcacheTlsConfig(s.MemcacheTls)(&s)
	policy, err := parseCompliancePolicy(s.CompliancePolicy)
	if err != nil {
		panic(err)
	}
	s.CompliancePolicy = policy
	GrpcServerTlsConfig()(&s)
	ConfigGrpcXdsServerTlsConfig()(&s)
	applyCompliancePolicy(s.CompliancePolicy, s.GrpcServerTlsConfig)
	applyCompliancePolicy(s.CompliancePolicy, s.ConfigGrpcXdsTlsConfig)
	return s
}

func RedisTlsConfig(redisTls bool) Option {
	return func(s *Settings) {
		// Golang copy-by-value causes the RootCAs to no longer be nil
		// which isn't the expected default behavior of continuing to use system roots
		// so let's just initialize to what we want the correct value to be.
		s.RedisTlsConfig = &tls.Config{}
		if redisTls {
			s.RedisTlsConfig = utils.TlsConfigFromFiles(s.RedisTlsClientCert, s.RedisTlsClientKey, s.RedisTlsCACert, utils.ServerCA, s.RedisTlsSkipHostnameVerification)
		}
	}
}

func MemcacheTlsConfig(memcacheTls bool) Option {
	return func(s *Settings) {
		s.MemcacheTlsConfig = &tls.Config{}
		if memcacheTls {
			s.MemcacheTlsConfig = utils.TlsConfigFromFiles(s.MemcacheTlsClientCert, s.MemcacheTlsClientKey, s.MemcacheTlsCACert, utils.ServerCA, s.MemcacheTlsSkipHostnameVerification)
		}
	}
}

func GrpcServerTlsConfig() Option {
	return func(s *Settings) {
		if s.GrpcServerUseTLS {
			grpcServerTlsConfig := utils.TlsConfigFromFiles(s.GrpcServerTlsCert, s.GrpcServerTlsKey, s.GrpcClientTlsCACert, utils.ClientCA, false)
			if s.GrpcClientTlsCACert != "" {
				grpcServerTlsConfig.ClientAuth = tls.RequireAndVerifyClientCert
			} else {
				grpcServerTlsConfig.ClientAuth = tls.NoClientCert
			}
			s.GrpcServerTlsConfig = grpcServerTlsConfig
		}
	}
}

func ConfigGrpcXdsServerTlsConfig() Option {
	return func(s *Settings) {
		if s.ConfigGrpcXdsServerUseTls {
			configGrpcXdsServerTlsConfig := utils.TlsConfigFromFiles(s.ConfigGrpcXdsClientTlsCert, s.ConfigGrpcXdsClientTlsKey, s.ConfigGrpcXdsServerTlsCACert, utils.ServerCA, false)
			if s.ConfigGrpcXdsServerTlsCACert != "" {
				configGrpcXdsServerTlsConfig.ClientAuth = tls.RequireAndVerifyClientCert
			} else {
				configGrpcXdsServerTlsConfig.ClientAuth = tls.NoClientCert
			}
			s.ConfigGrpcXdsTlsConfig = configGrpcXdsServerTlsConfig
		}
	}
}

func GrpcUnaryInterceptor(i grpc.UnaryServerInterceptor) Option {
	return func(s *Settings) {
		s.GrpcUnaryInterceptor = i
	}
}

// CalendarYearStartMonth returns the month on which YEAR-unit rate-limit windows
// begin when UseCalendarYearRateLimit is enabled, or 0 when YEAR limits keep the
// legacy fixed 365-day window. YearRateLimitStartMonth is validated in NewSettings.
func (s Settings) CalendarYearStartMonth() time.Month {
	if !s.UseCalendarYearRateLimit {
		return 0
	}
	month, _ := utils.ParseMonth(s.YearRateLimitStartMonth)
	return month
}
