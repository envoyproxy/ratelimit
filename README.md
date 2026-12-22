<!-- START doctoc generated TOC please keep comment here to allow auto update -->
<!-- DON'T EDIT THIS SECTION, INSTEAD RE-RUN doctoc TO UPDATE -->

- [Overview](#overview)
- [Docker Image](#docker-image)
  - [Distroless Base Image](#distroless-base-image)
    - [Benefits of Distroless:](#benefits-of-distroless)
    - [Debugging with Distroless:](#debugging-with-distroless)
- [Supported Envoy APIs](#supported-envoy-apis)
  - [API Deprecation History](#api-deprecation-history)
- [Building and Testing](#building-and-testing)
  - [Docker-compose setup](#docker-compose-setup)
  - [Full test environment - Configure rate limits through files](#full-test-environment---configure-rate-limits-through-files)
  - [Full test environment - Configure rate limits through an xDS Management Server](#full-test-environment---configure-rate-limits-through-an-xds-management-server)
  - [Self-contained end-to-end integration test](#self-contained-end-to-end-integration-test)
- [Configuration](#configuration)
  - [The configuration format](#the-configuration-format)
    - [Definitions](#definitions)
    - [Descriptor list definition](#descriptor-list-definition)
    - [Rate limit definition](#rate-limit-definition)
    - [Replaces](#replaces)
    - [ShadowMode](#shadowmode)
    - [Including detailed metrics for unspecified values](#including-detailed-metrics-for-unspecified-values)
    - [Including descriptor values in metrics](#including-descriptor-values-in-metrics)
    - [Sharing thresholds for wildcard matches](#sharing-thresholds-for-wildcard-matches)
    - [Examples](#examples)
      - [Example 1](#example-1)
      - [Example 2](#example-2)
      - [Example 3](#example-3)
      - [Example 4](#example-4)
      - [Example 5](#example-5)
      - [Example 6](#example-6)
      - [Example 7](#example-7)
      - [Example 8](#example-8)
      - [Example 9](#example-9)
      - [Example 10](#example-10)
      - [Example 11](#example-11)
  - [Loading Configuration](#loading-configuration)
    - [File Based Configuration Loading](#file-based-configuration-loading)
    - [xDS Management Server Based Configuration Loading](#xds-management-server-based-configuration-loading)
  - [Log Format](#log-format)
  - [GRPC Keepalive](#grpc-keepalive)
  - [GRPC Concurrency](#grpc-concurrency)
  - [Health-check](#health-check)
    - [Health-check configurations](#health-check-configurations)
  - [GRPC server](#grpc-server)
- [Request Fields](#request-fields)
  - [Negative hits](#negative-hits)
- [GRPC Client](#grpc-client)
  - [Commandline flags](#commandline-flags)
- [Global ShadowMode](#global-shadowmode)
  - [Configuration](#configuration-1)
  - [Statistics](#statistics)
- [Statistics](#statistics-1)
  - [Service statistics](#service-statistics)
  - [Redis statistics](#redis-statistics)
  - [Statistics options](#statistics-options)
  - [DogStatsD](#dogstatsd)
    - [Example](#example)
    - [Continued example:](#continued-example)
  - [Prometheus](#prometheus)
- [HTTP Port](#http-port)
  - [/json endpoint](#json-endpoint)
- [Debug Port](#debug-port)
- [Local Cache](#local-cache)
- [Redis](#redis)
  - [Redis type](#redis-type)
  - [Valkey](#valkey)
  - [Connection Pool Settings](#connection-pool-settings)
    - [Pool Size](#pool-size)
    - [Connection Timeout](#connection-timeout)
    - [Request Deadlines](#request-deadlines)
    - [TCP Settings](#tcp-settings)
    - [Pool On-Empty Behavior](#pool-on-empty-behavior)
    - [Pipelining](#pipelining)
  - [One Redis Instance](#one-redis-instance)
  - [Two Redis Instances](#two-redis-instances)
  - [Health Checking for Redis Active Connection](#health-checking-for-redis-active-connection)
  - [Recovering from a failover (READONLY errors)](#recovering-from-a-failover-readonly-errors)
  - [Redis failover and unresponsive Redis](#redis-failover-and-unresponsive-redis)
  - [Credentials that expire or rotate](#credentials-that-expire-or-rotate)
    - [AWS ElastiCache IAM authentication](#aws-elasticache-iam-authentication)
    - [GCP Memorystore IAM authentication](#gcp-memorystore-iam-authentication)
  - [Calendar-aligned MONTH rate limits](#calendar-aligned-month-rate-limits)
  - [Configurable WEEK rate limit reset day](#configurable-week-rate-limit-reset-day)
  - [Calendar-aligned YEAR rate limits](#calendar-aligned-year-rate-limits)
  - [Sliding window rate limits](#sliding-window-rate-limits)
- [Memcache](#memcache)
- [Custom headers](#custom-headers)
  - [RequestHeadersToAdd](#requestheaderstoadd)
- [Tracing](#tracing)
- [TLS](#tls)
- [mTLS](#mtls)
- [Contact](#contact)

<!-- END doctoc generated TOC please keep comment here to allow auto update -->

# Overview

The rate limit service is a Go/gRPC service designed to enable generic rate limit scenarios from different types of
applications. Applications request a rate limit decision based on a domain and a set of descriptors. The service
reads the configuration from disk via [runtime](https://github.com/lyft/goruntime), composes a cache key, and talks to the Redis cache. A
decision is then returned to the caller.

[![OpenSSF Scorecard](https://api.securityscorecards.dev/projects/github.com/envoyproxy/ratelimit/badge)](https://securityscorecards.dev/viewer/?uri=github.com/envoyproxy/ratelimit)

# Docker Image

For every main commit, an image is pushed to [Dockerhub](https://hub.docker.com/r/envoyproxy/ratelimit/tags?page=1&ordering=last_updated). There is currently no versioning (post v1.4.0) and tags are based on commit sha.

## Distroless Base Image

The Docker image uses Google's [distroless](https://github.com/GoogleContainerTools/distroless) base image (`gcr.io/distroless/static-debian12:nonroot`) for enhanced security and minimal attack surface. Distroless images contain only the application and its runtime dependencies, omitting unnecessary OS components like package managers, shells, and other utilities.

The image is pinned to a specific SHA digest for deterministic builds and uses the `nonroot` variant to run as a non-privileged user, following security best practices.

### Benefits of Distroless:

- **Enhanced Security**: Minimal attack surface with no unnecessary components
- **Smaller Image Size**: Significantly smaller than traditional base images
- **Reduced Vulnerabilities**: Fewer components means fewer potential security issues
- **Better Compliance**: Meets security requirements for minimal base images
- **Non-root Execution**: Runs as a non-privileged user (UID 65532) for enhanced security
- **Deterministic Builds**: Pinned to specific SHA digest ensures reproducible builds

### Debugging with Distroless:

For debugging purposes, you can use the debug variant of the distroless image:

```dockerfile
FROM gcr.io/distroless/static-debian12:debug
COPY --from=build /go/bin/ratelimit /bin/ratelimit
```

This provides shell access and debugging tools while maintaining the security benefits of distroless.

# Supported Envoy APIs

[v3 rls.proto](https://github.com/envoyproxy/data-plane-api/blob/master/envoy/service/ratelimit/v3/rls.proto) is currently supported.
Support for [v2 rls proto](https://github.com/envoyproxy/data-plane-api/blob/master/envoy/service/ratelimit/v2/rls.proto) is now deprecated.

## API Deprecation History

1. `v1.0.0` tagged on commit `0ded92a2af8261d43096eba4132e45b99a3b8b14`. Ratelimit has been in production use at Lyft for over 2 years.
2. `v1.1.0` introduces the data-plane-api proto and initiates the deprecation of the legacy [ratelimit.proto](https://github.com/lyft/ratelimit/blob/0ded92a2af8261d43096eba4132e45b99a3b8b14/proto/ratelimit/ratelimit.proto).
3. `e91321b` [commit](https://github.com/envoyproxy/ratelimit/commit/e91321b10f1ad7691d0348e880bd75d0fca05758) deleted support for the legacy [ratelimit.proto](https://github.com/envoyproxy/ratelimit/blob/0ded92a2af8261d43096eba4132e45b99a3b8b14/proto/ratelimit/ratelimit.proto).
   The current version of ratelimit protocol is changed to [v3 rls.proto](https://github.com/envoyproxy/data-plane-api/blob/master/envoy/service/ratelimit/v3/rls.proto)
   while [v2 rls.proto](https://github.com/envoyproxy/data-plane-api/blob/master/envoy/service/ratelimit/v3/rls.proto) is still supported
   as a legacy protocol.
4. `4bb32826` deleted support for legacy [v2 rls.proto](https://github.com/envoyproxy/data-plane-api/blob/master/envoy/service/ratelimit/v3/rls.proto)

# Building and Testing

- Install Redis-server.
- Make sure go is setup correctly and checkout rate limit service into your go path. More information about installing
  go [here](https://golang.org/doc/install).
- In order to run the integration tests using a local Redis server please run two Redis-server instances: one on port `6379` and another on port `6380`
  ```bash
  redis-server --port 6379 &
  redis-server --port 6380 &
  ```
- To setup for the first time (only done once):
  ```bash
  make bootstrap
  ```
- To compile:

  ```bash
  make compile
  ```

  Ensure you set the correct platform if running OSX host with a linux container e.g.

  ```bash
  GOOS=linux make compile
  ```

- To compile and run tests:
  ```bash
  make tests
  ```
- To run the full integration suite in a container, which is what CI does. The second target runs the same suite with Valkey serving the Redis protocol instead of Redis:
  ```bash
  make docker_tests
  make docker_tests_valkey
  ```
- To run the server locally using some sensible default settings you can do this (this will setup the server to read the configuration files from the path you specify):
  ```bash
  USE_STATSD=false LOG_LEVEL=debug REDIS_SOCKET_TYPE=tcp REDIS_URL=localhost:6379 RUNTIME_ROOT=/home/user/src/runtime/data RUNTIME_SUBDIRECTORY=ratelimit RUNTIME_APPDIRECTORY=config
  ```

## Docker-compose setup

The docker-compose setup uses a distroless-based container for the ratelimit service. In order to run the docker-compose setup from the root of the repo, run

```bash
docker-compose up
```

The ratelimit service is built using the main Dockerfile which uses Google's distroless base image for enhanced security and minimal attack surface. The distroless image contains only the application and its runtime dependencies, omitting unnecessary OS components like package managers and shells.

If you want to run with [two redis instances](#two-redis-instances), you will need to modify
the docker-compose.yml file to run a second redis container, and change the environment variables
as explained in the [two redis instances](#two-redis-instances) section.

## Full test environment - Configure rate limits through files

To run a fully configured environment to demo Envoy based rate limiting, run:

```bash
export CONFIG_TYPE=FILE
docker-compose -f docker-compose-example.yml up --build --remove-orphans
```

This will run ratelimit, redis, prom-statsd-exporter and two Envoy containers such that you can demo rate limiting by hitting the below endpoints.

```bash
curl localhost:8888/test
curl localhost:8888/header -H "foo: foo" # Header based
curl localhost:8888/twoheader -H "foo: foo" -H "bar: bar" # Two headers
curl localhost:8888/twoheader -H "foo: foo" -H "baz: baz"  # This will be rate limited
curl localhost:8888/twoheader -H "foo: foo" -H "bar: banned" # Ban a particular header value
curl localhost:8888/twoheader -H "foo: foo" -H "baz: shady" # This will never be ratelimited since "baz" with value "shady" is in shadow_mode
curl localhost:8888/twoheader -H "foo: foo" -H "baz: not-so-shady" # This is subject to rate-limiting because the it's now in shadow_mode
```

Edit `examples/ratelimit/config/example.yaml` to test different rate limit configs. Hot reloading is enabled.

The descriptors in `example.yaml` and the actions in `examples/envoy/proxy.yaml` should give you a good idea on how to configure rate limits.

To see the metrics in the example

```bash
# The metrics for the shadow_mode keys
curl http://localhost:9102/metrics | grep -i shadow
```

## Full test environment - Configure rate limits through an xDS Management Server

To run a fully configured environment to demo Envoy based rate limiting, run:

```bash
export CONFIG_TYPE=GRPC_XDS_SOTW
docker-compose -f docker-compose-example.yml --profile xds-config up --build --remove-orphans
```

This will run in `xds-config` docker-compose profile which will run example xDS-Server, ratelimit, redis, prom-statsd-exporter and two Envoy containers such that you can demo rate limiting by hitting the below endpoints.

```bash
curl localhost:8888/test
curl localhost:8888/header -H "foo: foo" # Header based
curl localhost:8888/twoheader -H "foo: foo" -H "bar: bar" # Two headers
curl localhost:8888/twoheader -H "foo: foo" -H "baz: baz"  # This will be rate limited
curl localhost:8888/twoheader -H "foo: foo" -H "bar: banned" # Ban a particular header value
curl localhost:8888/twoheader -H "foo: foo" -H "baz: shady" # This will never be ratelimited since "baz" with value "shady" is in shadow_mode
curl localhost:8888/twoheader -H "foo: foo" -H "baz: not-so-shady" # This is subject to rate-limiting because the it's now in shadow_mode
```

Edit[`examples/xds-sotw-config-server/resource.go`](examples/xds-sotw-config-server/resource.go) to test different rate limit configs.

To see the metrics in the example

```bash
# The metrics for the shadow_mode keys
curl http://localhost:9102/metrics | grep -i shadow
```

## Self-contained end-to-end integration test

Integration tests are coded as bash-scripts in `integration-test/scripts`.

The test suite will spin up a docker-compose environment from `integration-test/docker-compose-integration-test.yml`

If the test suite fails it will exit with code 1.

```bash
make integration_tests
```

# Configuration

## The configuration format

The rate limit configuration file format is YAML (mainly so that comments are supported).

### Definitions

- **Domain:** A domain is a container for a set of rate limits. All domains known to the Ratelimit service must be
  globally unique. They serve as a way for different teams/projects to have rate limit configurations that don't conflict.
- **Descriptor:** A descriptor is a list of key/value pairs owned by a domain that the Ratelimit service uses to
  select the correct rate limit to use when limiting. Descriptors are case-sensitive. Examples of descriptors are:
  - ("database", "users")
  - ("message_type", "marketing"),("to_number","2061234567")
  - ("to_cluster", "service_a")
  - ("to_cluster", "service_a"),("from_cluster", "service_b")

### Descriptor list definition

Each configuration contains a top level descriptor list and potentially multiple nested lists beneath that. The format is:

```yaml
domain: <unique domain ID>
descriptors:
  - key: <rule key: required>
    value: <rule value: optional>
    rate_limit: (optional block)
      name: (optional)
      replaces: (optional)
       - name: (optional)
      unit: <see below: required>
      requests_per_unit: <see below: required>
      algorithm: <see below: optional>
    shadow_mode: (optional)
    detailed_metric: (optional)
    value_to_metric: (optional)
    share_threshold: (optional)
    descriptors: (optional block)
      - ... (nested repetition of above)
```

Each descriptor in a descriptor list must have a key. It can also optionally have a value to enable a more specific
match. The "rate_limit" block is optional and if present sets up an actual rate limit rule. See below for how the
rule is defined. If the rate limit is not present and there are no nested descriptors, then the descriptor is
effectively whitelisted. Otherwise, nested descriptors allow more complex matching and rate limiting scenarios.

### Rate limit definition

```yaml
rate_limit:
  unit: <second, minute, hour, day>
  requests_per_unit: <uint>
  algorithm: <fixed_window, sliding_window>
```

The rate limit block specifies the actual rate limit that will be used when there is a match.
Currently the service supports per second, minute, hour, and day limits. More types of limits may be added in the
future based on user demand.

`algorithm` is optional and selects how hits are counted, see [Sliding window rate limits](#sliding-window-rate-limits).
Without it, the limit uses the algorithm set by `RATE_LIMIT_ALGORITHM`.

### Replaces

The replaces key indicates that this descriptor will replace the configuration set by another descriptor.

If there is a rule being evaluated, and multiple descriptors can apply, the replaces descriptor will drop evaluation of
the descriptor which it is replacing.

To enable this, any descriptor which should potentially be replaced by another should have a name keyword in the
rate_limit section, and any descriptor which should potentially replace the original descriptor should have a name
keyword in its respective replaces section. Whenever limits match to both rules, only the rule which replaces the
original will take effect, and the limit of the original will not be changed after evaluation.

For example, let's say you have a bunch of endpoints and each is classified under read or write, with read having a
certain limit and write having another. Each user has a certain limit for both endpoints. However, let's say that you
want to increase a user's limit to a single read endpoint. The only option without using replaces would be to increase
their limit for the read category. The replaces keyword allows increasing the limit of a single endpoint in this case.

### ShadowMode

A shadow_mode key in a rule indicates that whatever the outcome of the evaluation of the rule, the end-result will always be "OK".

When a block is in ShadowMode all functions of the rate limiting service are executed as normal, with cache-lookup and statistics

An additional statistic is added to keep track of how many times a key with "shadow_mode" has overridden result.

There is also a Global Shadow Mode

### Including detailed metrics for unspecified values

Setting the `detailed_metric: true` for a descriptor will extend the metrics that are produced. Normally a descriptor that matches a value that is not explicitly listed in the configuration will from a metrics point-of-view be rolled-up into the base entry. This can be problematic if you want to have those details available for analysis.

NB! This should only be enabled in situations where the potentially large cardinality of metrics that this can lead to is acceptable.

### Including descriptor values in metrics

Setting `value_to_metric: true` (default: `false`) for a descriptor will include the descriptor's runtime value in the metric key, even when the descriptor value is not explicitly defined in the configuration. This allows you to track metrics per descriptor value when the value comes from the runtime request, providing visibility into different rate limit scenarios without needing to pre-define every possible value.

**Note:** If a value is explicitly specified in a descriptor (e.g., `value: "GET"`), that value is always included in the metric key regardless of the `value_to_metric` setting. The `value_to_metric` flag only affects descriptors where the value is not explicitly defined in the configuration.

When combined with wildcard matching, the full runtime value is included in the metric key, not just the wildcard prefix. This feature works independently of `detailed_metric` - when `detailed_metric` is set, it takes precedence and `value_to_metric` is ignored.

### Sharing thresholds for wildcard matches

Setting `share_threshold: true` (default: `false`) for a descriptor with a wildcard value (ending with `*`) allows all values matching that wildcard to share the same rate limit threshold, instead of using isolated thresholds for each matching value.

This is useful when you want to apply a single rate limit across multiple resources that match a wildcard pattern. For example, if you have a rule for `files/*`, both `files/a.pdf` and `files/b.csv` will share the same threshold when `share_threshold: true` is set.

**Important notes:**

- `share_threshold` can only be used with wildcard values (values ending with `*`)
- When `share_threshold: true` is enabled, all matching values share the same cache key and rate limit counter
- When `share_threshold: false` (or not set), each matching value has its own isolated threshold
- When combined with `value_to_metric: true`, the metric key includes the wildcard prefix (the part before `*`) instead of the full runtime value, to reflect that values are sharing a threshold
- When combined with `detailed_metric: true`, the metric key also includes the wildcard prefix for entries with `share_threshold` enabled

### Examples

#### Example 1

Let's start with a simple example:

```yaml
domain: mongo_cps
descriptors:
  - key: database
    value: users
    rate_limit:
      unit: second
      requests_per_unit: 500

  - key: database
    value: default
    rate_limit:
      unit: second
      requests_per_unit: 500
```

In the configuration above
the domain is "mongo_cps" and we setup 2 different rate limits in the top level descriptor list. Each of the limits
have the same key ("database"). They have a different value ("users", and "default"), and each of them setup a 500
request per second rate limit.

#### Example 2

A slightly more complex example:

```yaml
domain: messaging
descriptors:
  # Only allow 5 marketing messages a day
  - key: message_type
    value: marketing
    descriptors:
      - key: to_number
        rate_limit:
          unit: day
          requests_per_unit: 5

  # Only allow 100 messages a day to any unique phone number
  - key: to_number
    rate_limit:
      unit: day
      requests_per_unit: 100
```

In the preceding example, the domain is "messaging" and we setup two different scenarios that illustrate more
complex functionality. First, we want to limit on marketing messages to a specific number. To enable this, we make
use of _nested descriptor lists._ The top level descriptor is ("message_type", "marketing"). However this descriptor
does not have a limit assigned so it's just a placeholder. Contained within this entry we have another descriptor list
that includes an entry with key "to_number". However, notice that no value is provided. This means that the service
will match against any value supplied for "to_number" and generate a unique limit. Thus, ("message_type", "marketing"),
("to_number", "2061111111") and ("message_type", "marketing"),("to_number", "2062222222") will each get 5 requests
per day.

The configuration also sets up another rule without a value. This one creates an overall limit for messages sent to
any particular number during a 1 day period. Thus, ("to_number", "2061111111") and ("to_number", "2062222222") both
get 100 requests per day.

When calling the rate limit service, the client can specify _multiple descriptors_ to limit on in a single call. This
limits round trips and allows limiting on aggregate rule definitions. For example, using the preceding configuration,
the client could send this complete request (in pseudo IDL):

```
RateLimitRequest:
  domain: messaging
  descriptor: ("message_type", "marketing"),("to_number", "2061111111")
  descriptor: ("to_number", "2061111111")
```

And the service will rate limit against _all_ matching rules and return an aggregate result; a logical OR of all
the individual rate limit decisions.

#### Example 3

An example to illustrate matching order.

```yaml
domain: edge_proxy_per_ip
descriptors:
  - key: remote_address
    rate_limit:
      unit: second
      requests_per_unit: 10

  # Black list IP
  - key: remote_address
    value: 50.0.0.5
    rate_limit:
      unit: second
      requests_per_unit: 0
```

In the preceding example, we setup a generic rate limit for individual IP addresses. The architecture's edge proxy can
be configured to make a rate limit service call with the descriptor `("remote_address", "50.0.0.1")` for example. This IP would
get 10 requests per second as
would any other IP. However, the configuration also contains a second configuration that explicitly defines a
value along with the same key.
If the descriptor `("remote_address", "50.0.0.5")` is received, the service
will _attempt the most specific match possible_. This means
the most specific descriptor at the same level as your request. Thus, key/value is always attempted as a match before just key.

#### Example 4

The Ratelimit service matches requests to configuration entries with the same level, i.e
same number of tuples in the request's descriptor as nested levels of descriptors
in the configuration file. For instance, the following request:

```
RateLimitRequest:
  domain: example4
  descriptor: ("key", "value"),("subkey", "subvalue")
```

Would **not** match the following configuration. Even though the first descriptor in
the request matches the 1st level descriptor in the configuration, the request has
two tuples in the descriptor.

```yaml
domain: example4
descriptors:
  - key: key
    value: value
    rate_limit:
      requests_per_unit: 300
      unit: second
```

However, it would match the following configuration:

```yaml
domain: example4
descriptors:
  - key: key
    value: value
    descriptors:
      - key: subkey
        rate_limit:
          requests_per_unit: 300
          unit: second
```

#### Example 5

We can also define unlimited rate limit descriptors:

```yaml
domain: internal
descriptors:
  - key: ldap
    rate_limit:
      unlimited: true

  - key: azure
    rate_limit:
      unit: minute
      requests_per_unit: 100
```

For an unlimited descriptor, the request will not be sent to the underlying cache (Redis/Memcached), but will be quickly returned locally by the ratelimit instance.
This can be useful for collecting statistics, or if one wants to define a descriptor that has no limit but the client wants to distinguish between such descriptor and one that does not exist.

The return value for unlimited descriptors will be an OK status code with the LimitRemaining field set to MaxUint32 value.

#### Example 6

A rule using shadow_mode is useful for soft-launching rate limiting. In this example

```
RateLimitRequest:
  domain: example6
  descriptor: ("service", "auth-service"),("user", "user-a")
```

`user-a` of the `auth-service` would not get rate-limited regardless of the rate of requests, there would however be statistics related to the breach of the configured limit of 10 req / sec.

`user-b` would be limited to 20 req / sec however.

```yaml
domain: example6
descriptors:
  - key: service
    descriptors:
      - key: user
        value: user-a
        rate_limit:
          requests_per_unit: 10
          unit: second
        shadow_mode: true
      - key: user
        value: user-b
        rate_limit:
          requests_per_unit: 20
          unit: second
```

#### Example 7

When the replaces keyword is used, that limit will replace any limit which has the name being replaced as its name, and
the original descriptor's limit will not be affected.

In the example below, the following limits will apply:

```
(key_1, value_1), (user, bkthomps): 5 / sec
(key_2, value_2), (user, bkthomps): 10 / sec
(key_1, value_1), (key_2, value_2), (user, bkthomps): 10 / sec since the (key_1, value_1), (user, bkthomps) rule was replaced and this will not affect the 5 / sec limit that would take effect with (key_2, value_2), (user, bkthomps)
```

```yaml
domain: example7
descriptors:
  - key: key_1
    value: value_1
    descriptors:
      - key: user
        value: bkthomps
        rate_limit:
          name: specific_limit
          requests_per_unit: 5
          unit: second
  - key: key_2
    value: value_2
    descriptors:
      - key: user
        value: bkthomps
        rate_limit:
          replaces:
            - name: specific_limit
          requests_per_unit: 10
          unit: second
```

#### Example 8

In this example we demonstrate how a descriptor without a specified value is configured to override the default behavior and include the matched-value in the metrics.

Rate limiting configuration and tracking works as normally

```
(key_1, unspecified_value): 10 / sec
(key_1, unspecified_value2): 10 / sec
(key_1, value_1): 20 / sec
```

```yaml
domain: example8
descriptors:
  - key: key1
    detailed_metric: true
    rate_limit:
      unit: minute
      requests_per_unit: 10
  - key: key1
    value: value1
    rate_limit:
      unit: minute
      requests_per_unit: 20
```

The metrics keys will be the following:

"key1_unspecified_value"
"key1_unspecified_value2"
"key1_value1"

rather than the normal
"key1"
"key1_value1"

#### Example 9

Value supports wildcard matching using `*`, which can appear at any position — trailing, middle, or multiple times. Each `*` matches zero or more characters.

Trailing wildcard — matches any value starting with the given prefix:

```yaml
domain: example9
descriptors:
  - key: key1
    value: value*
    rate_limit:
      unit: minute
      requests_per_unit: 20
```

Matches `value1`, `value2`, `valueXYZ`, etc.

Middle wildcard — matches values with a fixed prefix **and** suffix:

```yaml
domain: example9
descriptors:
  - key: path
    value: /api/*/action
    rate_limit:
      unit: minute
      requests_per_unit: 20
```

Matches `/api/123/action`, `/api/user-id/action`. Does not match `/api/123/other`.

Multiple wildcards — each `*` matches an independent segment, in order:

```yaml
domain: example9
descriptors:
  - key: route
    value: /api/*/resource/*/action
    rate_limit:
      unit: minute
      requests_per_unit: 20
```

Matches `/api/v1/resource/123/action`, `/api/v2/resource/456/action`.

#### Example 10

Using `value_to_metric: true` to include descriptor values in metrics when values are not explicitly defined in the configuration:

```yaml
domain: example10
descriptors:
  - key: route
    value_to_metric: true
    descriptors:
      - key: http_method
        value_to_metric: true
        descriptors:
          - key: subject_id
            rate_limit:
              unit: minute
              requests_per_unit: 60
```

With this configuration, requests with different runtime values for `route` and `http_method` will generate separate metrics:

- Request: `route=api`, `http_method=GET`, `subject_id=123`
- Metric key: `example10.route_api.http_method_GET.subject_id`

- Request: `route=web`, `http_method=POST`, `subject_id=456`
- Metric key: `example10.route_web.http_method_POST.subject_id`

Without `value_to_metric: true`, both requests would use the same metric key: `example10.route.http_method.subject_id`.

When combined with wildcard matching, the full runtime value is included:

```yaml
domain: example10_wildcard
descriptors:
  - key: user
    value_to_metric: true
    descriptors:
      - key: action
        value: read*
        value_to_metric: true
        descriptors:
          - key: resource
            rate_limit:
              unit: minute
              requests_per_unit: 100
```

- Request: `user=alice`, `action=readfile`, `resource=documents`
- Metric key: `example10_wildcard.user_alice.action_readfile.resource`

Note: When `detailed_metric: true` is set on a descriptor, it takes precedence and `value_to_metric` is ignored for that descriptor.

#### Example 11

Using `share_threshold: true` to share rate limits across wildcard matches:

```yaml
domain: example11
descriptors:
  # With share_threshold: true, all files/* matches share the same threshold
  - key: files
    value: files/*
    share_threshold: true
    rate_limit:
      unit: hour
      requests_per_unit: 10

  # Without share_threshold, each files_no_share/* match has its own isolated threshold
  - key: files_no_share
    value: files_no_share/*
    share_threshold: false
    rate_limit:
      unit: hour
      requests_per_unit: 10
```

With this configuration:

- Requests for `files/a.pdf`, `files/b.csv`, and `files/c.txt` all share the same threshold of 10 requests per hour
- If 5 requests are made for `files/a.pdf` and 5 requests for `files/b.csv`, a request for `files/c.txt` will be rate limited (OVER_LIMIT) because the shared threshold of 10 has been reached
- Requests for `files_no_share/a.pdf` and `files_no_share/b.csv` each have their own isolated threshold of 10 requests per hour
- If 10 requests are made for `files_no_share/a.pdf` (exhausting its quota), requests for `files_no_share/b.csv` will still be allowed (up to 10 requests)

Combining `share_threshold` with `value_to_metric`:

```yaml
domain: example11_metrics
descriptors:
  - key: route
    value: api/*
    share_threshold: true
    value_to_metric: true
    descriptors:
      - key: method
        rate_limit:
          unit: minute
          requests_per_unit: 60
```

- Request: `route=api/v1`, `method=GET`
- Metric key: `example11_metrics.route_api.method_GET` (includes the wildcard prefix `api` instead of the full value `api/v1`)

This reflects that all `api/*` routes share the same threshold, while still providing visibility into which API routes are being accessed.

## Loading Configuration

Rate limit service supports following configuration loading methods. You can define which methods to use by configuring environment variable `CONFIG_TYPE`.

| Config Loading Method                                                             | Value for Environment Variable `CONFIG_TYPE` |
| --------------------------------------------------------------------------------- | -------------------------------------------- |
| [File Based Configuration Loading](#file-based-configuration-loading)             | `FILE` (Default)                             |
| [xDS Server Based Configuration Loading](#xds-server-based-configuration-loading) | `GRPC_XDS_SOTW`                              |

When the environment variable `FORCE_START_WITHOUT_INITIAL_CONFIG` set to `false`, the Rate limit service will wait for initial rate limit configuration before
starting the server (gRPC, Rest server endpoints). When set to `true` the server will start even without initial configuration.

### File Based Configuration Loading

The Ratelimit service uses a library written by Lyft called [goruntime](https://github.com/lyft/goruntime) to do configuration loading. Goruntime monitors
a designated path, and watches for symlink swaps to files in the directory tree to reload configuration files.

The path to watch can be configured via the [settings](https://github.com/envoyproxy/ratelimit/blob/master/src/settings/settings.go)
package with the following environment variables:

```
RUNTIME_ROOT default:"/srv/runtime_data/current"
RUNTIME_SUBDIRECTORY
RUNTIME_APPDIRECTORY default:"config"
RUNTIME_IGNOREDOTFILES default:"false"
```

**Configuration files are loaded from RUNTIME_ROOT/RUNTIME_SUBDIRECTORY/RUNTIME_APPDIRECTORY/\*.yaml**

There are two methods for triggering a configuration reload:

1. Symlink RUNTIME_ROOT to a different directory.
2. Update the contents inside `RUNTIME_ROOT/RUNTIME_SUBDIRECTORY/RUNTIME_APPDIRECTORY/` directly.

The former is the default behavior. To use the latter method, set the `RUNTIME_WATCH_ROOT` environment variable to `false`.

The following filesystem operations on configuration files inside `RUNTIME_ROOT/RUNTIME_SUBDIRECTORY/RUNTIME_APPDIRECTORY/` will force a reload of all config files:

- Write
- Create
- Chmod
- Remove

For more information on how runtime works you can read its [README](https://github.com/lyft/goruntime).

By default it is not possible to define multiple configuration files within `RUNTIME_SUBDIRECTORY` referencing the same domain.
To enable this behavior set `MERGE_DOMAIN_CONFIG` to `true`.

### xDS Management Server Based Configuration Loading

xDS Management Server is a gRPC server which implements the [Aggregated Discovery Service (ADS)](https://github.com/envoyproxy/data-plane-api/blob/97b6dae39046f7da1331a4dc57830d20e842fc26/envoy/service/discovery/v3/ads.proto).
The xDS Management server serves [Discovery Response](https://github.com/envoyproxy/data-plane-api/blob/97b6dae39046f7da1331a4dc57830d20e842fc26/envoy/service/discovery/v3/discovery.proto#L69) with [Ratelimit Configuration Resources](api/ratelimit/config/ratelimit/v3/rls_conf.proto)
and with Type URL `"type.googleapis.com/ratelimit.config.ratelimit.v3.RateLimitConfig"`.

The xDS client in the Rate limit service configure Rate limit service with the provided configuration.
In case of connection failures, the xDS Client retries the connection to the xDS server with exponential backoff and the backoff parameters are configurable.

1. `XDS_CLIENT_BACKOFF_JITTER`: set to `"true"` to add jitter to the exponential backoff.
2. `XDS_CLIENT_BACKOFF_INITIAL_INTERVAL`: The base amount of time the xDS client waits before retrying the connection after failure. Default: "10s"
3. `XDS_CLIENT_BACKOFF_MAX_INTERVAL`: The max backoff interval is the upper limit on the amount of time the xDS client will wait between retries. After reaching the max backoff interval, the next retries will continue using the max interval. Default: "60s"
4. `XDS_CLIENT_BACKOFF_RANDOM_FACTOR`: This is a factor by which the initial interval is multiplied to calculate the next backoff interval. Default: "0.5"

The followings are the gRPC connection options.

1. `XDS_CLIENT_MAX_MSG_SIZE_IN_BYTES`: The maximum message size in bytes that the xDS client can receive.

For more information on xDS protocol please refer to the [envoy proxy documentation](https://www.envoyproxy.io/docs/envoy/latest/api-docs/xds_protocol).

You can refer to [the sample xDS configuration management server](examples/xds-sotw-config-server/README.md).

The xDS server for listening for configuration can be set via [settings](https://github.com/envoyproxy/ratelimit/blob/master/src/settings/settings.go)
package with the following environment variables:

```
CONFIG_GRPC_XDS_NODE_ID default:"default"
CONFIG_GRPC_XDS_SERVER_URL default:"localhost:18000"
CONFIG_GRPC_XDS_SERVER_CONNECT_RETRY_INTERVAL default:"3s"
```

As well Ratelimit supports TLS connections, these can be configured using the following environment variables:

1. `CONFIG_GRPC_XDS_SERVER_USE_TLS`: set to `"true"` to enable a TLS connection with the xDS configuration management server.
2. `CONFIG_GRPC_XDS_CLIENT_TLS_CERT`, `CONFIG_GRPC_XDS_CLIENT_TLS_KEY`, and `CONFIG_GRPC_XDS_SERVER_TLS_CACERT` to provides files to specify a TLS connection configuration to the xDS configuration management server.
3. `CONFIG_GRPC_XDS_SERVER_TLS_SAN`: (Optional) Override the SAN value to validate from the server certificate.

When using xDS you can configure extra headers that will be added to GRPC requests to the xDS Management server.
Extra headers can be useful for providing additional authorization information. This can be configured using the following environment variable:

`CONFIG_GRPC_XDS_CLIENT_ADDITIONAL_HEADERS` - set to `"<k1:v1>,<k2:v2>"` to add multiple headers to GRPC requests.

## Log Format

A centralized log collection system works better with logs in json format. JSON format avoids the need for custom parsing rules.
The Ratelimit service produces logs in a text format by default. For Example:

```
time="2020-09-10T17:22:35Z" level=debug msg="loading domain: messaging"
time="2020-09-10T17:22:35Z" level=debug msg="loading descriptor: key=messaging.message_type_marketing"
time="2020-09-10T17:22:35Z" level=debug msg="loading descriptor: key=messaging.message_type_marketing.to_number ratelimit={requests_per_unit=5, unit=DAY}"
time="2020-09-10T17:22:35Z" level=debug msg="loading descriptor: key=messaging.to_number ratelimit={requests_per_unit=100, unit=DAY}"
time="2020-09-10T17:21:55Z" level=warning msg="Listening for debug on ':6070'"
time="2020-09-10T17:21:55Z" level=warning msg="Listening for HTTP on ':8080'"
time="2020-09-10T17:21:55Z" level=debug msg="waiting for runtime update"
time="2020-09-10T17:21:55Z" level=warning msg="Listening for gRPC on ':8081'"
```

JSON Log format can be configured using the following environment variables:

```
LOG_FORMAT=json
```

Output example:

```
{"@message":"loading domain: messaging","@timestamp":"2020-09-10T17:22:44.926010192Z","level":"debug"}
{"@message":"loading descriptor: key=messaging.message_type_marketing","@timestamp":"2020-09-10T17:22:44.926019315Z","level":"debug"}
{"@message":"loading descriptor: key=messaging.message_type_marketing.to_number ratelimit={requests_per_unit=5, unit=DAY}","@timestamp":"2020-09-10T17:22:44.926037174Z","level":"debug"}
{"@message":"loading descriptor: key=messaging.to_number ratelimit={requests_per_unit=100, unit=DAY}","@timestamp":"2020-09-10T17:22:44.926048993Z","level":"debug"}
{"@message":"Listening for debug on ':6070'","@timestamp":"2020-09-10T17:22:44.926113905Z","level":"warning"}
{"@message":"Listening for gRPC on ':8081'","@timestamp":"2020-09-10T17:22:44.926182006Z","level":"warning"}
{"@message":"Listening for HTTP on ':8080'","@timestamp":"2020-09-10T17:22:44.926227031Z","level":"warning"}
{"@message":"waiting for runtime update","@timestamp":"2020-09-10T17:22:44.926267808Z","level":"debug"}
```

## GRPC Keepalive

Client-side GRPC DNS re-resolution in scenarios with auto scaling enabled might not work as expected and the current workaround is to [configure connection keepalive](https://github.com/grpc/grpc/issues/12295#issuecomment-382794204) on server-side.
The behavior can be fixed by configuring the following env variables for the ratelimit server:

- `GRPC_MAX_CONNECTION_AGE`: a duration for the maximum amount of time a connection may exist before it will be closed by sending a GoAway. A random jitter of +/-10% will be added to MaxConnectionAge to spread out connection storms.
- `GRPC_MAX_CONNECTION_AGE_GRACE`: an additive period after MaxConnectionAge after which the connection will be forcibly closed.

## GRPC Concurrency

- `GRPC_MAX_CONCURRENT_STREAMS`: maximum number of concurrent calls on each gRPC connection. Calls beyond it wait on the client side (HTTP/2 flow control) instead of piling up in the rate limit service while it is slow, e.g. because Redis is. Size it above the normal number of concurrent calls per connection (calls per second per connection × latency). `0` keeps the gRPC default (unbounded). Default: `0`

## Health-check

Health check status is determined internally by individual components.
Currently, we have three components that determine the overall health status of the rate limit service.
Each of the individual component's health needs to be healthy for the overall to report healthy.
Some components may be turned OFF via configurations so overall health is not effected by that component's health status.

- Redis health (Turned ON. Defaults to healthy)
- Configuration status (Turned OFF unless configured to be ON via `HEALTHY_WITH_AT_LEAST_ONE_CONFIG_LOADED` see below section. Defaults to unhealthy)
  - If the environment variable is enabled then, it will start in an unhealthy state and become healthy when at least one config is loaded. If we later fail to load any configs, it will go unhealthy again.
- Sigterm (Turned ON. Defaults to healthy)
  - Turns unhealthy if receives sigterm signal
    All components needs to be healthy for overall health to be healthy.

The overall health is served on `/healthcheck` and the gRPC health service. Readiness is served separately on `/ready`: it is healthy when the overall health is, and, when the [Redis health probe](#health-checking-for-redis-active-connection) is enabled, while Redis answers. Use `/healthcheck` for liveness probes and `/ready` for readiness probes.

### Health-check configurations

Health check can be configured to check if rate-limit configurations are loaded using the following environment variable.

```
HEALTHY_WITH_AT_LEAST_ONE_CONFIG_LOADED default:"false"`
```

If `HEALTHY_WITH_AT_LEAST_ONE_CONFIG_LOADED` is enabled then health check will start as unhealthy and becomes healthy if
it detects at least one domain is loaded with the config. If it detects no config again then it will change to unhealthy.

## GRPC server

By default the ratelimit gRPC server binds to `0.0.0.0:8081`. To change this set
`GRPC_HOST` and/or `GRPC_PORT`. If you want to run the server on a unix domain
socket then set `GRPC_UDS`, e.g. `GRPC_UDS=/<dir>/ratelimit.sock` and leave
`GRPC_HOST` and `GRPC_PORT` unmodified.

# Request Fields

For information on the fields of a Ratelimit gRPC request please read the information
on the RateLimitRequest message type in the Ratelimit [proto file.](https://github.com/envoyproxy/envoy/blob/master/api/envoy/service/ratelimit/v3/rls.proto)

## Negative hits

Each descriptor entry may set the `is_negative_hits` field. When it is `true`, the descriptor's
`hits_addend` is subtracted from the rate limit counter instead of being added to it, effectively
refunding previously consumed capacity.

Negative-hit behavior:

- The counter is floored at `0` and can never go negative. Redis performs the decrement-and-floor
  atomically via a Lua script; Memcached uses its native `Decrement`, which floors at `0` by default.
- A negative-hit descriptor always returns `OK`. It bypasses the over-limit and near-limit checks and
  does not trigger any over-limit side effects (over-limit stats or local-cache poisoning), even when
  the counter is still above the limit after the decrement.
- The requested decrement is counted in the `total_negative_hits` statistic (see [Statistics](#statistics-1)).

# GRPC Client

The [gRPC client](https://github.com/envoyproxy/ratelimit/blob/master/src/client_cmd/main.go) will interact with ratelimit server and tell you if the requests are over limit.

## Commandline flags

- `-dial_string`: used to specify the address of ratelimit server. It defaults to `localhost:8081`.
- `-domain`: used to specify the domain.
- `-descriptors`: used to specify one descriptor. You can pass multiple descriptors like following:

```
go run main.go -domain test \
-descriptors name=foo,age=14 -descriptors name=bar,age=18
```

# Global ShadowMode

There is a global shadow-mode which can make it easier to introduce rate limiting into an existing service landscape. It will override whatever result is returned by the regular rate limiting process.

## Configuration

The global shadow mode is configured with an environment variable

Setting environment variable `SHADOW_MODE` to `true` will enable the feature.

## Statistics

There is an additional service-level statistics generated that will increment whenever the global shadow mode has overridden a rate limiting result.

# Statistics

The rate limit service generates various statistics for each configured rate limit rule that will be useful for end
users both for visibility and for setting alarms. Ratelimit uses [gostats](https://github.com/lyft/gostats) as its statistics library. Please refer
to [gostats' documentation](https://godoc.org/github.com/lyft/gostats) for more information on the library.

Statistics default to using [StatsD](https://github.com/statsd/statsd) and configured via the env vars from [gostats](https://github.com/lyft/gostats).

To output statistics to stdout instead, set env var `USE_STATSD` to `false`

Configure statistics output frequency with `STATS_FLUSH_INTERVAL`, where the type is `time.Duration`, e.g. `10s` is the default value.

To disable statistics entirely, set env var `DISABLE_STATS` to `true`

To sanitize `.` characters in descriptor keys and values before they are published as metrics, set env var
`SANITIZE_DESCRIPTOR_METRIC_DOTS` to `true` (default `false`). When enabled, each `.` in a descriptor key or value is
replaced with `_` in the emitted metric name. Because `.` is the statsd metric-hierarchy separator, a dotted value
(e.g. a gRPC path like `/helloworld.Greeter/SayHello`) would otherwise inject unintended extra hierarchy levels —
which breaks the Prometheus `statsd_exporter` metric-name-to-label mapping. This only affects metric names; rate limit
matching (which keys off the raw descriptor) is unchanged. It is disabled by default for backward compatibility.

Rate Limit Statistic Path:

```
ratelimit.service.rate_limit.DOMAIN.KEY_VALUE.STAT
```

DOMAIN:

- As specified in the domain value in the YAML runtime file

KEY_VALUE:

- A combination of the key value
- Nested descriptors would be suffixed in the stats path

The default mode is that the value-part is omitted if the rule that matches is a descriptor without a value. Specifying the `detailed_metric` configuration parameter changes this behavior and creates a unique metric even in this situation.

STAT:

- near_limit: Number of rule hits over the NearLimit ratio threshold (currently 80%) but under the threshold rate.
- over_limit: Number of rule hits exceeding the threshold rate
- total_hits: Number of rule hits in total
- total_negative_hits: Number of rule hits requested as negative hits (decrements/refunds via `is_negative_hits`)
- shadow_mode: Number of rule hits where shadow_mode would trigger and override the over_limit result

To use a custom near_limit ratio threshold, you can specify with `NEAR_LIMIT_RATIO` environment variable. It defaults to `0.8` (0-1 scale). These are examples of generated stats for some configured rate limit rules from the above examples:

```
ratelimit.service.rate_limit.mongo_cps.database_default.over_limit: 0
ratelimit.service.rate_limit.mongo_cps.database_default.total_hits: 2846
ratelimit.service.rate_limit.mongo_cps.database_users.over_limit: 0
ratelimit.service.rate_limit.mongo_cps.database_users.total_hits: 2939
ratelimit.service.rate_limit.messaging.message_type_marketing.to_number.over_limit: 0
ratelimit.service.rate_limit.messaging.message_type_marketing.to_number.total_hits: 0
ratelimit.service.rate_limit.messaging.auth-service.over_limit.total_hits: 1
ratelimit.service.rate_limit.messaging.auth-service.over_limit.over_limit: 1
ratelimit.service.rate_limit.messaging.auth-service.over_limit.shadow_mode: 1
```

## Service statistics

Besides the per-rule statistics, the service reports:

```
ratelimit.service.call.should_rate_limit.redis_error     # calls that failed with a Redis error
ratelimit.service.call.should_rate_limit.service_error   # calls that failed with any other error
ratelimit.service.call.should_rate_limit.inflight        # calls received and not answered yet (gauge)
```

A rising `inflight` with a flat `redis_error` means calls are waiting on Redis. Redis errors are also logged at warning level, at most once every 10 seconds per process, with the number of suppressed similar messages.

## Redis statistics

Each Redis client reports under `ratelimit.redis_pool` (and `ratelimit.redis_per_second_pool` for the per-second Redis):

```
cx_active               # open connections (gauge)
cx_total                # connections opened
cx_connect_error        # failed connection attempts
cx_connect_time         # time to open a connection, including TLS and AUTH, in milliseconds (timer)
cx_local_close          # connections closed
cx_local_close_error    # connections closed after an error (I/O timeout, reset, ...)
cmd_inflight            # Redis commands (pipelines) in flight, including those whose caller gave up (gauge)
cmd_total               # Redis commands issued
cmd_success             # commands that succeeded
cmd_error               # commands that failed with a Redis or connection error
cmd_io_timeout          # commands that failed because Redis did not answer within the I/O timeout
cmd_deadline_exceeded   # commands whose caller's deadline expired first
cmd_rejected            # commands rejected without reaching Redis (REDIS_MAX_INFLIGHT, REDIS_POOL_ON_EMPTY_BEHAVIOR=ERROR)
cmd_time                # command latency in milliseconds, until the command completed, also in the background (timer)
```

With the Prometheus sink, `cmd_time` is exported as `ratelimit_redis_cmd_time_seconds`, in seconds, with a `pool` label (`redis_pool` or `redis_per_second_pool`). `PROMETHEUS_RESPONSE_TIME_AS_MILLISECONDS` does not affect it.

`cmd_inflight` stuck at a high value means commands are waiting on Redis. Connections closed after an error are also logged at warning level, at most once every 10 seconds per process.

## Statistics options

1. `EXTRA_TAGS`: set to `"<k1:v1>,<k2:v2>"` to tag all emitted stats with the provided tags. You might want to tag build commit or release version, for example.

## DogStatsD

To enable dogstatsd integration set:

1. `USE_DOG_STATSD`: `true` to use [DogStatsD](https://docs.datadoghq.com/developers/dogstatsd/?code-lang=go)

`STATSD_HOST` may also be a Unix domain socket address such as `unix:///var/run/datadog/dsd.socket` (`unixgram://` and `unixstream://` are accepted too). In that case `STATSD_PORT` is ignored.

dogstatsd also enables so called `mogrifiers` which can
convert from traditional stats tags into a combination of stat name and tags.

To enable mogrifiers, set a comma-separated list of them in `DOG_STATSD_MOGRIFIERS`.

e.g. `USE_DOG_STATSD_MOGRIFIERS`: `FOO,BAR`

For each mogrifier, define variables that declare the mogrification

1. `DOG_STATSD_MOGRIFIERS_%s_PATTERN`: The regex pattern to match on
2. `DOG_STATSD_MOGRIFIERS_%s_NAME`: The name of the metric to emit. Can contain variables.
3. `DOG_STATSD_MOGRIFIERS_%s_TAGS`: Comma-separated list of tags to emit. Can contain variables.

Variables within mogrifiers are strings such as `$1`, `$2`, `$3` which can be used to reference
a match group from the regex pattern.

### Example

In the example below we will set mogrifier DOMAIN to adjust
`some.original.metric.TAG` to `some.original.metric` with tag `domain:TAG`

First enable a single mogrifier:

1. `USE_DOG_STATSD_MOGRIFIERS`: `DOMAIN`

Then, declare the rules for the `DOMAIN` modifier:

1. `DOG_STATSD_MOGRIFIER_DOMAIN_PATTERN`: `^some\.original\.metric\.(.*)$`
2. `DOG_STATSD_MOGRIFIER_DOMAIN_NAME`: `some.original.metric`
3. `DOG_STATSD_MOGRIFIER_DOMAIN_TAGS`: `domain:$1`

### Continued example:

Let's also set another mogrifier which outputs the hits metrics with a domain and descriptor tag

First, enable an extra mogrifier:

1. `USE_DOG_STATSD_MOGRIFIERS`: `DOMAIN,HITS`

Then, declare additional rules for the `DESCRIPTOR` mogrifier

1. `DOG_STATSD_MOGRIFIER_HITS_PATTERN`: `^ratelimit\.service\.rate_limit\.([^.]+)\.(.*)\.([^.]+)$`
2. `DOG_STATSD_MOGRIFIER_HITS_NAME`: `ratelimit.service.rate_limit.$3`
3. `DOG_STATSD_MOGRIFIER_HITS_TAGS`: `domain:$1,descriptor:$2`

## Prometheus

To enable Prometheus integration set:

1. `USE_PROMETHEUS`: `true` to use [Prometheus](https://prometheus.io/)
2. `PROMETHEUS_ADDR`: The port to listen on for Prometheus metrics. Defaults to `:9090`
3. `PROMETHEUS_PATH`: The path to listen on for Prometheus metrics. Defaults to `/metrics`
4. `PROMETHEUS_MAPPER_YAML`: The path to the YAML file that defines the mapping from statsd to prometheus metrics.
5. `PROMETHEUS_RESPONSE_TIME_AS_MILLISECONDS`: `true` to keep the legacy millisecond behavior for `ratelimit_server.*.response_time` in the built-in mapper. Ignored when `PROMETHEUS_MAPPER_YAML` is set.

Define the mapping from statsd to prometheus metrics in a YAML file.
Find more information about the mapping in the [Metric Mapping and Configuration](https://github.com/prometheus/statsd_exporter?tab=readme-ov-file#metric-mapping-and-configuration).
The default setting is:

```yaml
mappings: # Requires statsd exporter >= v0.6.0 since it uses the "drop" action.
  - match: "ratelimit.service.rate_limit.*.*.near_limit"
    name: "ratelimit_service_rate_limit_near_limit"
    timer_type: "histogram"
    labels:
      domain: "$1"
      key1: "$2"
  - match: "ratelimit.service.rate_limit.*.*.over_limit"
    name: "ratelimit_service_rate_limit_over_limit"
    timer_type: "histogram"
    labels:
      domain: "$1"
      key1: "$2"
  - match: "ratelimit.service.rate_limit.*.*.total_hits"
    name: "ratelimit_service_rate_limit_total_hits"
    timer_type: "histogram"
    labels:
      domain: "$1"
      key1: "$2"
  - match: "ratelimit.service.rate_limit.*.*.within_limit"
    name: "ratelimit_service_rate_limit_within_limit"
    timer_type: "histogram"
    labels:
      domain: "$1"
      key1: "$2"

  - match: "ratelimit.service.rate_limit.*.*.*.near_limit"
    name: "ratelimit_service_rate_limit_near_limit"
    timer_type: "histogram"
    labels:
      domain: "$1"
      key1: "$2"
      key2: "$3"
  - match: "ratelimit.service.rate_limit.*.*.*.over_limit"
    name: "ratelimit_service_rate_limit_over_limit"
    timer_type: "histogram"
    labels:
      domain: "$1"
      key1: "$2"
      key2: "$3"
  - match: "ratelimit.service.rate_limit.*.*.*.total_hits"
    name: "ratelimit_service_rate_limit_total_hits"
    timer_type: "histogram"
    labels:
      domain: "$1"
      key1: "$2"
      key2: "$3"
  - match: "ratelimit.service.rate_limit.*.*.*.within_limit"
    name: "ratelimit_service_rate_limit_within_limit"
    timer_type: "histogram"
    labels:
      domain: "$1"
      key1: "$2"
      key2: "$3"

  - match: "ratelimit.service.call.should_rate_limit.*"
    name: "ratelimit_service_should_rate_limit_error"
    match_metric_type: counter
    labels:
      err_type: "$1"

  - match: "ratelimit_server.*.total_requests"
    name: "ratelimit_service_total_requests"
    match_metric_type: counter
    labels:
      grpc_method: "$1"

  - match: "ratelimit_server.*.response_time"
    name: "ratelimit_service_response_time_seconds"
    timer_type: histogram
    scale: 0.001
    labels:
      grpc_method: "$1"

  - match: "ratelimit.service.config_load_success"
    name: "ratelimit_service_config_load_success"
    match_metric_type: counter
  - match: "ratelimit.service.config_load_error"
    name: "ratelimit_service_config_load_error"
    match_metric_type: counter

  - match: "ratelimit.service.rate_limit.*.*.*.shadow_mode"
    name: "ratelimit_service_rate_limit_shadow_mode"
    timer_type: "histogram"
    labels:
      domain: "$1"
      key1: "$2"
      key2: "$3"
```

# HTTP Port

The ratelimit service listens to HTTP 1.1 (by default on port 8080) with two endpoints:

1. /healthcheck → return a 200 if this service is healthy
1. /ready → return a 200 if this service is ready to serve: healthy, and, when the [Redis health probe](#health-checking-for-redis-active-connection) is enabled, able to reach Redis
1. /json → HTTP 1.1 endpoint for interacting with ratelimit service

## /json endpoint

Takes an HTTP POST with a JSON body of the form e.g.

```json
{
  "domain": "dummy",
  "descriptors": [
    { "entries": [{ "key": "one_per_day", "value": "something" }] }
  ]
}
```

The service will return an http 200 if this request is allowed (if no ratelimits exceeded) or 429 if one or more
ratelimits were exceeded.

The response is a RateLimitResponse encoded with
[proto3-to-json mapping](https://developers.google.com/protocol-buffers/docs/proto3#json):

```json
{
  "overallCode": "OVER_LIMIT",
  "statuses": [
    {
      "code": "OVER_LIMIT",
      "currentLimit": {
        "requestsPerUnit": 1,
        "unit": "MINUTE"
      }
    },
    {
      "code": "OK",
      "currentLimit": {
        "requestsPerUnit": 2,
        "unit": "MINUTE"
      },
      "limitRemaining": 1
    }
  ]
}
```

# Debug Port

The debug port can be used to interact with the running process.

```
$ curl 0:6070/
/debug/pprof/: root of various pprof endpoints. hit for help.
/rlconfig: print out the currently loaded configuration for debugging
/stats: print out stats
```

You can specify the debug server address with the `DEBUG_HOST` and `DEBUG_PORT` environment variables. They currently default to `0.0.0.0` and `6070` respectively.

# Local Cache

Ratelimit optionally uses [freecache](https://github.com/coocood/freecache) as its local caching layer, which stores the over-the-limit cache keys, and thus avoids reading the
redis cache again for the already over-the-limit keys. The local cache size can be configured via `LocalCacheSizeInBytes` in the [settings](https://github.com/envoyproxy/ratelimit/blob/master/src/settings/settings.go).
If `LocalCacheSizeInBytes` is 0, local cache is disabled.

# Redis

Ratelimit uses Redis as its caching layer. Ratelimit supports two operation modes:

1. One Redis server for all limits.
1. Two Redis instances: one for per second limits and another one for all other limits.

As well Ratelimit supports TLS connections and authentication. These can be configured using the following environment variables:

1. `REDIS_TLS` & `REDIS_PERSECOND_TLS`: set to `"true"` to enable a TLS connection for the specific connection type.
1. `REDIS_TLS_CLIENT_CERT`, `REDIS_TLS_CLIENT_KEY`, and `REDIS_TLS_CACERT` to provides files to specify a TLS connection configuration to Redis server that requires client certificate verification. (This is effective when `REDIS_TLS` or `REDIS_PERSECOND_TLS` is set to to `"true"`).
1. `REDIS_TLS_SKIP_HOSTNAME_VERIFICATION` set to `"true"` will skip hostname verification in environments where the certificate has an invalid hostname, such as GCP Memorystore.
1. `REDIS_AUTH` & `REDIS_PERSECOND_AUTH`: set to `"password"` to enable password-only authentication to the Redis master/replica nodes.
1. `REDIS_AUTH` & `REDIS_PERSECOND_AUTH`: set to `"username:password"` to enable username-password authentication to the Redis master/replica nodes.
1. `REDIS_AUTH_FILE` & `REDIS_PERSECOND_AUTH_FILE`: set to the path of a file holding `"password"` or `"username:password"`. The file is re-read on every connection attempt, so a credential that expires or rotates keeps working. Mutually exclusive with `REDIS_AUTH`/`REDIS_PERSECOND_AUTH`. See [Credentials that expire or rotate](#credentials-that-expire-or-rotate).
1. `REDIS_AWS_IAM_AUTH` & `REDIS_GCP_IAM_AUTH` (and their `REDIS_PERSECOND_` twins): set to `"true"` to authenticate to AWS ElastiCache or GCP Memorystore with short-lived IAM tokens. See [Credentials that expire or rotate](#credentials-that-expire-or-rotate).
1. `REDIS_SENTINEL_AUTH` & `REDIS_PERSECOND_SENTINEL_AUTH`: set to `"password"` or `"username:password"` to enable authentication to Redis Sentinel nodes. This is separate from `REDIS_AUTH`/`REDIS_PERSECOND_AUTH` which authenticate to the Redis master/replica nodes. Only used when `REDIS_TYPE` or `REDIS_PERSECOND_TYPE` is set to `"sentinel"`. If not set, no authentication will be attempted when connecting to Sentinel nodes.
1. `CACHE_KEY_PREFIX`: a string to prepend to all cache keys

For controlling the behavior of cache key incrementation when any of them is already over the limit, you can use the following configuration:

1. `STOP_CACHE_KEY_INCREMENT_WHEN_OVERLIMIT`: Set this configuration to `true` to disallow key incrementation when one of the keys is already over the limit.

`STOP_CACHE_KEY_INCREMENT_WHEN_OVERLIMIT` is useful when multiple descriptors are included in a single request. Setting this to `true` can prevent the incrementation of other descriptors' counters if any of the descriptors is already over the limit.

## Redis type

Ratelimit supports different types of redis deployments:

1. Single instance (default): Talk to a single instance of redis, or a redis proxy (e.g. https://www.envoyproxy.io/docs/envoy/latest/intro/arch_overview/other_protocols/redis)
1. Sentinel: Talk to a redis deployment with sentinel instances (see https://redis.io/topics/sentinel)
1. Cluster: Talk to a redis in cluster mode (see https://redis.io/topics/cluster-spec)

The deployment type can be specified with the `REDIS_TYPE` / `REDIS_PERSECOND_TYPE` environment variables. Depending on the type defined, the `REDIS_URL` and `REDIS_PERSECOND_URL` are expected to have the following formats:

1. "single": Depending on the socket type defined, either a single hostname:port pair or a unix domain socket reference.
1. "sentinel": A comma separated list with the first string as the master name of the sentinel cluster followed by hostname:port pairs. The list size should be >= 2. The first item is the name of the master and the rest are the sentinels.
1. "cluster": A comma separated list of hostname:port pairs with all the nodes in the cluster.

## Valkey

Ratelimit reaches its caching layer over the Redis protocol, using [radix](https://github.com/mediocregopher/radix). Valkey serves that protocol, so it can be used in place of Redis without any configuration change: point `REDIS_URL` at the Valkey endpoint and leave the rest of the settings above as they are. There is no separate Valkey socket type, URL variable, or client.

Redis and Valkey have developed independently since Redis 7.2, so this is asserted rather than assumed. `make tests_with_valkey` runs the same integration suite as `make tests_with_redis` with `valkey-server` in place of `redis-server`, and CI runs both (`build` and `build-valkey`) on every pull request; see the CI log for the exact Valkey version under test, since the Debian package it installs moves independently of this document. Each run also checks that the server actually listening on the store's port self-reports as the store that run selected, and fails before testing if it does not.

What the Valkey run covers, because the integration suite exercises it against both stores identically:

- The single, sentinel, and cluster deployment types described above
- The stunnel-fronted TLS paths
- Password authentication (`REDIS_AUTH`)
- The negative-hits `EVAL` path and the stop-increment-when-over-limit `GET` path

What it does not cover:

- AWS ElastiCache IAM authentication (ElastiCache-specific; there is no equivalent for Valkey)
- Any Valkey major version other than the one Debian trixie packages, since the integration image installs from Debian's `apt` repository rather than a third-party source

Redis remains the default everywhere: in `docker-compose.yml`, in the examples, and in `make tests_with_redis`.

## Connection Pool Settings

### Pool Size

1. `REDIS_POOL_SIZE`: the number of connections to keep in the pool. Default: `10`
1. `REDIS_PERSECOND_POOL_SIZE`: pool size for per-second Redis. Default: `10`

### Connection Timeout

Controls the maximum duration for Redis connection establishment, read operations, and write operations.

1. `REDIS_TIMEOUT`: sets the timeout for Redis connection and I/O operations. Default: `10s`
1. `REDIS_PERSECOND_TIMEOUT`: sets the timeout for per-second Redis connection and I/O operations. Default: `10s`
1. `REDIS_IO_TIMEOUT` & `REDIS_PERSECOND_IO_TIMEOUT`: override the I/O part of the timeout above. When set, this is how long a connection may wait for Redis to reply to a command, or to accept a write, before ratelimit closes the connection, fails the commands in flight on it and dials a new one. Idle connections are not affected. Set to `0` to disable (not recommended). Default: the value of `REDIS_TIMEOUT` / `REDIS_PERSECOND_TIMEOUT`.

The I/O timeout is what makes ratelimit fail fast when Redis stops answering without closing its connections, for example after a failover that keeps the server address. Without it, commands block until the operating system gives up on the connection, which takes about 15 minutes with default Linux settings. Keep it well above the slowest normal Redis reply, since every command in flight on a timed-out connection fails. Sentinel connections are not subject to the I/O timeout.

### Request Deadlines

Rate limit calls carry the deadline set by the client (e.g. Envoy's rate limit filter `timeout`). Ratelimit stops waiting for Redis when that deadline expires and returns an error, so the client can apply its failure mode (`failure_mode_deny`) instead of timing out on its own. A Redis command whose caller gave up keeps running in the background until Redis answers or the I/O timeout fires; calls that arrive with an already expired deadline are not sent to Redis at all.

Once a command has been handed to Redis it is always executed, and counted towards the rate limit, even if its caller gives up before it is written. Letting the caller's deadline cancel commands in flight would make healthy connections be closed whenever Redis is slower than that deadline, and the reconnections slow down the calls that follow. The result is that, while Redis is slow, more commands run at once than the callers are waiting for; `REDIS_MAX_INFLIGHT` bounds them. With the I/O timeout disabled (`REDIS_IO_TIMEOUT=0`), nothing would bound those commands, so they keep the caller's deadline instead.

1. `REDIS_MAX_INFLIGHT` & `REDIS_PERSECOND_MAX_INFLIGHT`: maximum number of Redis commands (pipelines) in flight per Redis client, counting those whose caller gave up. Further calls fail right away. This bounds the work queued up while Redis is slow or unreachable. `0` means unbounded. Default: `0`

### TCP Settings

1. `REDIS_TCP_KEEPALIVE` & `REDIS_PERSECOND_TCP_KEEPALIVE`: TCP keepalive idle time and probe interval for Redis connections. Set to a negative value to disable keepalive. Default: `10s`
1. `REDIS_TCP_USER_TIMEOUT` & `REDIS_PERSECOND_TCP_USER_TIMEOUT`: sets `TCP_USER_TIMEOUT` on Redis connections (Linux only, ignored elsewhere): how long data sent to Redis may stay unacknowledged before the kernel closes the connection. Keepalive cannot detect a dead peer while there is unacknowledged data, so without this a connection to a server that vanished is only closed after `net.ipv4.tcp_retries2` retransmissions (about 15 minutes by default). `0` leaves the OS default. Default: `0`

### Pool On-Empty Behavior

The pool keeps a fixed number of connections, and rate limit calls share them, so a call only has to wait for a connection when the pool has none: Redis is unreachable and the pool is re-dialing.

1. `REDIS_POOL_ON_EMPTY_BEHAVIOR`: controls what happens when a call needs a connection and the pool has none. Default: `WAIT`
   - `WAIT`: wait for a connection, up to the call's deadline.
   - `ERROR`: fail the call right away.
   - `CREATE`: not supported; ratelimit refuses to start. The pool cannot create overflow connections, consider increasing `REDIS_POOL_SIZE` instead.
1. `REDIS_PERSECOND_POOL_ON_EMPTY_BEHAVIOR`: same as above for per-second Redis pool. Default: `WAIT`

### Pipelining

By default, for each request, ratelimit will pick up a connection from pool, write multiple redis commands in a single write then reads their responses in a single read. This reduces network delay.

For high throughput scenarios, ratelimit supports write buffering via [radix v4's WriteFlushInterval](https://pkg.go.dev/github.com/mediocregopher/radix/v4#Dialer). It can be configured using the following environment variables:

1. `REDIS_PIPELINE_WINDOW` & `REDIS_PERSECOND_PIPELINE_WINDOW`: controls how often buffered writes are flushed to the network connection. When set to a non-zero value (e.g., 150us-500us), radix v4 will buffer multiple concurrent write operations and flush them together, reducing system calls and improving throughput. If zero, each write is flushed immediately. **Required for Redis Cluster mode.**
1. `REDIS_PIPELINE_LIMIT` & `REDIS_PERSECOND_PIPELINE_LIMIT`: **DEPRECATED** - These settings have no effect in radix v4. Write buffering is controlled solely by the window settings above.
1. `REDIS_CLUSTER_PIPELINE_PARALLELISM` & `REDIS_PERSECOND_CLUSTER_PIPELINE_PARALLELISM`: controls per-key pipeline group concurrency in Redis Cluster mode. Default: `1`, which preserves the legacy serial behavior. Set to `0` for auto parallelism bounded by the corresponding Redis pool size, or a value greater than `1` to bound concurrent Redis group calls per pipeline execution. Configured values greater than the corresponding Redis pool size are capped to the pool size.

Write buffering is disabled by default (window = 0). For optimal performance, set `REDIS_PIPELINE_WINDOW` to 150us-500us depending on your latency requirements and load patterns.

## One Redis Instance

To configure one Redis instance use the following environment variables:

1. `REDIS_SOCKET_TYPE`
1. `REDIS_URL`
1. `REDIS_POOL_SIZE`
1. `REDIS_TYPE` (optional)

This setup will use the same Redis server for all limits.

## Two Redis Instances

To configure two Redis instances use the following environment variables:

1. `REDIS_SOCKET_TYPE`
1. `REDIS_URL`
1. `REDIS_POOL_SIZE`
1. `REDIS_PERSECOND`: set this to `"true"`.
1. `REDIS_PERSECOND_SOCKET_TYPE`
1. `REDIS_PERSECOND_URL`
1. `REDIS_PERSECOND_POOL_SIZE`
1. `REDIS_PERSECOND_TYPE` (optional)

This setup will use the Redis server configured with the `_PERSECOND_` vars for
per second limits, and the other Redis server for all other limits.

## Health Checking for Redis Active Connection

To configure whether to return health check failure if there is no active redis connection

1. `REDIS_HEALTH_CHECK_ACTIVE_CONNECTION` : (default is "false")

`REDIS_HEALTH_CHECK_ACTIVE_CONNECTION` only fails once every connection to Redis has been closed. A Redis that stops answering without closing its connections keeps it healthy. To make the health check reflect whether Redis actually answers, enable the health probe:

1. `REDIS_HEALTH_CHECK_PING_INTERVAL`: PING each Redis (main and per-second) at this interval through the same path as rate limit calls, with the I/O timeout capped to the interval. The `/ready` endpoint fails after `REDIS_HEALTH_CHECK_FAILURE_THRESHOLD` consecutive failed PINGs and recovers after one success. `0` disables it. Default: `0`
1. `REDIS_HEALTH_CHECK_FAILURE_THRESHOLD`: consecutive failed PINGs before `/ready` fails. Default: `3`

The probe only affects `/ready`, never `/healthcheck` or the gRPC health service. Point readiness probes at `/ready` and keep liveness probes on `/healthcheck`: a Redis outage affects every replica at once, and restarting them cannot fix it, only delay recovery.

## Recovering from a failover (READONLY errors)

1. `REDIS_CLOSE_CONNECTION_ON_READONLY_ERROR` : (default is "false")

When a Redis master is failed over by repointing an address at the new master (a Kubernetes
Service, DNS, or a proxy — common with Redis-compatible servers like Dragonfly, or Redis
deployments without Sentinel), the demoted master keeps already-established connections open.
Pooled connections are only discarded on IO errors, so every write on those stale connections
keeps failing with `READONLY You can't write against a read only replica.` until the process
restarts.

Setting `REDIS_CLOSE_CONNECTION_ON_READONLY_ERROR` to `"true"` closes a pooled connection
whenever a command on it fails with a READONLY error reply, so the pool reconnects through the
configured address and reaches the current master. The failing command still returns its error
to the caller; only the connection handling changes. Applies to both the main and the
per-second Redis clients.

## Redis failover and unresponsive Redis

A Redis failover, or any event that makes Redis stop answering without closing its connections (a managed Redis that moves the primary behind the same IP, a network partition, a node that hangs), leaves ratelimit's connections open with no reply coming. Ratelimit handles it in layers, from the fastest to the slowest:

1. **Request deadline.** A call returns an error as soon as the deadline set by its client expires (see [Request Deadlines](#request-deadlines)). Envoy then applies its failure mode right away (allow by default, or deny with `failure_mode_deny`).
1. **I/O timeout.** A connection that does not reply within `REDIS_TIMEOUT` (or `REDIS_IO_TIMEOUT`) is closed and the pool dials a new one, which reaches the current primary. This is what ends the outage on the ratelimit side; without it the connections stay blocked until the OS closes them, about 15 minutes with default Linux settings.
1. **`TCP_USER_TIMEOUT`.** With `REDIS_TCP_USER_TIMEOUT`, the kernel itself closes connections whose data stays unacknowledged, as a second line of defense.
1. **Readiness.** With `REDIS_HEALTH_CHECK_PING_INTERVAL`, replicas that cannot reach Redis report not ready on `/ready`, so a readiness probe can take them out of rotation while the rest keep serving. `/healthcheck`, used for liveness, is not affected: restarting replicas cannot fix Redis.

Recommended settings for a Redis with failover (e.g. Sentinel, a managed Redis such as GCP Memorystore or AWS ElastiCache, or a Kubernetes Service in front of a primary):

```
REDIS_TIMEOUT=1s                              # dial and I/O timeout: well above the slowest normal reply
REDIS_TCP_USER_TIMEOUT=5s                     # Linux only
REDIS_CLOSE_CONNECTION_ON_READONLY_ERROR=true # if the failover demotes the old primary behind the same address
REDIS_HEALTH_CHECK_PING_INTERVAL=1s           # point readiness probes at /ready, keep liveness on /healthcheck
REDIS_MAX_INFLIGHT=<a few times the normal number of concurrent calls>
```

Use the same values for the `REDIS_PERSECOND_*` settings when a per-second Redis is configured.

The I/O timeout fails every command in flight on a connection that timed out, so keep it well above the slowest reply Redis normally gives, including under load and across zones; a few hundred milliseconds to a couple of seconds suits most deployments. The client's own timeout (e.g. Envoy's rate limit filter `timeout`) should in turn be above the normal Redis round-trip: calls that miss it are not rate limited (or are denied, with `failure_mode_deny`) even though Redis is healthy.

To watch for these situations, alert on `ratelimit.service.call.should_rate_limit.redis_error`, `cmd_io_timeout` and `cx_local_close_error`, and on `ratelimit.service.call.should_rate_limit.inflight` or `cmd_inflight` growing (see [Service statistics](#service-statistics) and [Redis statistics](#redis-statistics)).

## Credentials that expire or rotate

1. `REDIS_AUTH_FILE` : (default is "")
1. `REDIS_PERSECOND_AUTH_FILE` : (default is "")

`REDIS_AUTH` is read once, at startup, and replayed on every connection the pool ever opens. Any
credential with a lifetime shorter than the process cannot be used through it: once it expires, every
new connection fails to authenticate and the pool cannot recover without a restart. That covers
short-lived credentials issued by a secret manager, passwords rotated on a schedule, and cloud
providers whose authentication tokens are valid for minutes.

Setting `REDIS_AUTH_FILE` (or `REDIS_PERSECOND_AUTH_FILE`) to a file path makes ratelimit read the
credential from that file on every connection attempt instead. The file holds the same
`password` or `username:password` value `REDIS_AUTH` would take; surrounding whitespace is ignored.
Whatever writes the file — a secret-manager agent, a CSI driver, a sidecar that mints tokens, a
rotation job — controls the credential's lifetime, and a new value takes effect on the next
connection without restarting ratelimit.

### AWS ElastiCache IAM authentication

1. `REDIS_AWS_IAM_AUTH` : (default is "false")
1. `REDIS_AWS_IAM_CACHE_NAME` : (default is "")
1. `REDIS_AWS_IAM_USER_ID` : (default is "")
1. `REDIS_AWS_IAM_SERVERLESS` : (default is "false")
1. `REDIS_AWS_IAM_REGION` : (default is "")
1. `REDIS_PERSECOND_AWS_IAM_AUTH`, `REDIS_PERSECOND_AWS_IAM_CACHE_NAME`, `REDIS_PERSECOND_AWS_IAM_USER_ID`, `REDIS_PERSECOND_AWS_IAM_SERVERLESS`, `REDIS_PERSECOND_AWS_IAM_REGION` : the same, for the per-second client

Setting `REDIS_AWS_IAM_AUTH` to `"true"` authenticates to AWS ElastiCache with IAM instead of a
password. The password becomes a short-lived authentication token that ratelimit signs itself from
the credentials the AWS SDK resolves, so no credential is configured here at all: an EKS Pod
Identity association, an IRSA role, an ECS task role, an instance profile, or the usual AWS
environment variables all work. `REDIS_AWS_IAM_CACHE_NAME` is a serverless cache's name, or a
node-based cache's replication group ID — never the endpoint hostname — and
`REDIS_AWS_IAM_USER_ID` is the ElastiCache user to connect as. Set `REDIS_AWS_IAM_SERVERLESS` to
`"true"` for a serverless cache, whose tokens are signed differently. `REDIS_AWS_IAM_REGION` is
only needed when the SDK cannot resolve a region on its own, and like every other setting here it
does not carry over to the per-second client.

On the AWS side the cache needs an ElastiCache user created with `authentication_mode` type `iam`,
whose user name equals its user id, attached to the cache through a user group; the IAM role
ratelimit runs as needs `elasticache:Connect` on both the cache ARN and the user ARN.
[ElastiCache requires in-transit encryption to be enabled on the cache for IAM authentication](https://docs.aws.amazon.com/AmazonElastiCache/latest/dg/auth-iam.html),
so `REDIS_TLS` (or `REDIS_PERSECOND_TLS`) has to be `"true"` too, unless something between
ratelimit and the cache originates the TLS connection on its behalf.

One token is signed locally — no API call — and shared by every connection in the pool for most of
its 15-minute validity, because ElastiCache throttles authentication requests. Reuse also stops
early when the AWS credentials that signed the token are close to expiring, since
[a presigned request expires with the credentials behind its signature](https://docs.aws.amazon.com/AmazonS3/latest/userguide/using-presigned-url.html).

ElastiCache force-closes IAM-authenticated connections after 12 hours. Ratelimit handles that the
same way it handles any dropped connection: the pool discards it and reconnects, authenticating
with a fresh token. Nothing needs to be configured for it, and no restart is involved.

### GCP Memorystore IAM authentication

1. `REDIS_GCP_IAM_AUTH` : (default is "false")
1. `REDIS_PERSECOND_GCP_IAM_AUTH` : the same, for the per-second client

Setting `REDIS_GCP_IAM_AUTH` to `"true"` authenticates to
[Memorystore for Valkey](https://cloud.google.com/memorystore/docs/valkey/about-iam-auth) with
IAM instead of a password. The password becomes a Google access
token, sent with no username, which Memorystore accepts as the default user. Ratelimit gets the
token through Google's Application Default Credentials, so nothing is configured here: GKE Workload
Identity, a VM's attached service account, or `GOOGLE_APPLICATION_CREDENTIALS` all work. Ratelimit
fails at startup if it finds no credentials at all. Credentials that are found but cannot get a
token, or that Memorystore rejects, show up as connection errors instead.

On the GCP side the instance needs IAM authentication enabled, and the principal ratelimit runs as
needs `memorystore.instances.connect`, which `roles/memorystore.dbConnectionUser` grants. Memorystore
does not require in-transit encryption for IAM authentication, but without it the token is sent in
the clear, so `REDIS_TLS` should be `"true"` as well.

Access tokens are valid for an hour. Ratelimit shares one token across the pool. When the token
comes from the metadata server (GKE or a Compute Engine VM), ratelimit fetches a new one 3 minutes
45 seconds before it expires; with a credentials file, Google's library refreshes it ten seconds
before expiry instead. Memorystore only checks the token when a connection
authenticates, so connections that are already open keep working after it expires.
Memorystore also throttles new IAM-authenticated connections, so restarting many replicas at once
can briefly fail some connection attempts.

## Calendar-aligned MONTH rate limits

1. `USE_CALENDAR_MONTH_RATE_LIMIT` : (default is "false")

By default, a `unit: month` rate limit uses a fixed 30-day window counted from the Unix epoch,
which does not line up with real calendar months (it drifts, and treats every month as 30 days
regardless of its actual length).

Setting `USE_CALENDAR_MONTH_RATE_LIMIT` to `"true"` switches `MONTH` limits to a true calendar
month window instead: the cache key bucket, TTL/expiration, and reported reset time all cover
the 1st through the last day of the month (UTC). This is opt-in because it changes when
existing `MONTH` limits reset and is therefore not enabled by default.

## Configurable WEEK rate limit reset day

1. `WEEK_RATE_LIMIT_RESET_DAY` : (default is "Thursday")

By default, a `unit: week` rate limit counts 7-day windows from the Unix epoch. Since the epoch
(1970-01-01) was a Thursday, every weekly window begins and resets on Thursday 00:00 UTC.

Setting `WEEK_RATE_LIMIT_RESET_DAY` to a weekday name (`Sunday`, `Monday`, `Tuesday`, `Wednesday`,
`Thursday`, `Friday` or `Saturday`; case-insensitive) makes `WEEK` limits reset on that day at
00:00 UTC, with each weekly window running from that point for 7 days. The cache key bucket and
reported reset time follow the configured day. Unrecognised values cause the service to fail at
startup.

The default preserves the existing behaviour exactly, so nothing changes on upgrade. Changing the
value on a running deployment moves the window boundary, so the current week's counters effectively
reset when the new value takes effect.

## Calendar-aligned YEAR rate limits

1. `USE_CALENDAR_YEAR_RATE_LIMIT` : (default is "false")
1. `YEAR_RATE_LIMIT_START_MONTH` : (default is "January")

By default, a `unit: year` rate limit counts fixed 365-day windows from the Unix epoch. Because
leap days are not counted, the window boundary drifts through the calendar (it currently falls in
mid-December) and does not line up with any calendar or fiscal year.

Setting `USE_CALENDAR_YEAR_RATE_LIMIT` to `"true"` switches `YEAR` limits to a calendar-aligned
year that begins at 00:00 UTC on the 1st of `YEAR_RATE_LIMIT_START_MONTH`: the cache key bucket,
TTL/expiration, and reported reset time all follow that boundary, and leap years are 366 days long.
`YEAR_RATE_LIMIT_START_MONTH` takes an English month name (`January` through `December`;
case-insensitive), so `January` gives the calendar year and, for example, `April` gives a fiscal
year that runs from April 1 to March 31. Unrecognised values cause the service to fail at startup.

This is opt-in because it changes when existing `YEAR` limits reset. Enabling it, or changing the
start month, on a running deployment moves the window boundary, so the current year's counters
effectively reset when the new value takes effect.

## Sliding window rate limits

1. `RATE_LIMIT_ALGORITHM` : (default is "fixed_window")

By default a limit counts hits in fixed windows aligned to its unit, and the count starts from
zero in each window. A client can therefore send a full limit at the end of one window and
another at the start of the next: up to twice the limit in a short time.

With `sliding_window`, the hits of the previous window still count, weighted by the share of
that window the sliding window still overlaps:

```
hits = hits in the current window + hits in the previous window * (1 - elapsed share of the current window)
```

For a limit of 10 per minute, 20 seconds into a minute that follows a minute with 9 hits,
`9 * 40/60 = 6` hits are carried over and 4 more are let through. This approximates a true
sliding window by assuming that the hits of the previous window were evenly spread, and needs
one more counter read per limit.

`RATE_LIMIT_ALGORITHM` sets the algorithm of all limits. A limit can override it with
`algorithm: sliding_window` or `algorithm: fixed_window` in its
[rate limit definition](#rate-limit-definition). `algorithm` is an enumeration so that other
algorithms can be added later.

Compared to a fixed window:

- Hits that are rejected are not counted. They would otherwise count again in the next window,
  and a client that keeps sending above the limit would never be let through. With Redis this
  costs one more round trip for a rejected request. The hits of a `CONSUME` request are always
  counted.
- `DurationUntilReset` of an over limit response, and the TTL of the [local cache](#local-cache)
  entry, is the earliest time at which one more hit can be let through, not the time until the
  window ends. A request that is rejected for its `hits_addend` while a single hit still fits
  does not put the key in the local cache.
- Counters are kept for one more window, so that the next window can read them.
- `second` limits always use a fixed window, since the service's clock has a resolution of one
  second. Setting `algorithm: sliding_window` on a `second` limit is a configuration error.

With Redis, the hits of a request are counted before the limit is checked, and taken back if
the request is rejected. Until then, concurrent requests see them:

- `DurationUntilReset` and the local cache TTL ignore the hits above what the limit can have
  let through. They are too short when the counter really is that high: after `CONSUME`
  requests, or after the limit was lowered or changed from a fixed window.
- A request can be rejected, and the key put in the local cache, because of the hits of a
  concurrent request with a larger `hits_addend` that is rejected too.

The cache keys are the same for both algorithms, so the algorithm of a limit can be changed
without losing its counters. While instances with different algorithms run side by side, for
example during a rollout, the limit can behave as a fixed window.

# Memcache

Experimental Memcache support has been added as an alternative to Redis in v1.5.

To configure a Memcache instance use the following environment variables instead of the Redis variables:

1. `MEMCACHE_HOST_PORT=`: a comma separated list of hostname:port pairs for memcache nodes (mutually exclusive with `MEMCACHE_SRV`)
1. `MEMCACHE_SRV=`: an SRV record to lookup hosts from (mutually exclusive with `MEMCACHE_HOST_PORT`)
1. `MEMCACHE_SRV_REFRESH=0`: refresh the list of hosts every n seconds, if 0 no refreshing will happen, supports duration suffixes: "ns", "us" (or "µs"), "ms", "s", "m", "h".
1. `BACKEND_TYPE=memcache`
1. `CACHE_KEY_PREFIX`: a string to prepend to all cache keys
1. `MEMCACHE_MAX_IDLE_CONNS=2`: the maximum number of idle TCP connections per memcache node, `2` is the default of the underlying library
1. `MEMCACHE_TLS`: set to `"true"` to connect to the server with TLS.
1. `MEMCACHE_TLS_CLIENT_CERT`, `MEMCACHE_TLS_CLIENT_KEY`, and `MEMCACHE_TLS_CACERT` to provide files that parameterize the memcache client TLS connection configuration.
1. `MEMCACHE_TLS_SKIP_HOSTNAME_VERIFICATION` set to `"true"` will skip hostname verification in environments where the certificate has an invalid hostname.

With memcache mode increments will happen asynchronously, so it's technically possible for
a client to exceed quota briefly if multiple requests happen at exactly the same time.

Note that Memcache has a max key length of 250 characters, so operations referencing very long
descriptors will fail. Descriptors sent to Memcache should not contain whitespaces or control characters.

When using multiple memcache nodes in `MEMCACHE_HOST_PORT=`, one should provide the identical list of memcache nodes
to all ratelimiter instances to ensure that a particular cache key is always hashed to the same memcache node.

# Custom headers

Ratelimit service can be configured to return custom headers with the ratelimit information. It will populate the response_headers_to_add as part of the [RateLimitResponse](https://www.envoyproxy.io/docs/envoy/latest/api-v3/service/ratelimit/v3/rls.proto#service-ratelimit-v3-ratelimitresponse).

The following environment variables control the custom response feature:

1. `LIMIT_RESPONSE_HEADERS_ENABLED` - Enables the custom response headers
1. `LIMIT_LIMIT_HEADER` - The default value is "RateLimit-Limit", setting the environment variable will specify an alternative header name
1. `LIMIT_REMAINING_HEADER` - The default value is "RateLimit-Remaining", setting the environment variable will specify an alternative header name
1. `LIMIT_RESET_HEADER` - The default value is "RateLimit-Reset", setting the environment variable will specify an alternative header name
1. `LIMIT_PER_UNIT_HEADERS_ENABLED` - When set to `true`, returns
   `RateLimit-Limit-<Unit>` and `RateLimit-Remaining-<Unit>` headers for the
   descriptor with the lowest remaining count for each rate-limit unit (for
   example, `RateLimit-Limit-Seconds` and
   `RateLimit-Remaining-Minutes`). This can be enabled together with
   `LIMIT_RESPONSE_HEADERS_ENABLED`, which continues to add its three standard
   headers for the descriptor closest to its limit.

## RequestHeadersToAdd

The following environment variables control the custom request header feature. When enabled, Envoy injects these headers into the forwarded request before it reaches the upstream service, allowing upstream services to inspect rate limit state and make per-request routing decisions (e.g. skip a hot path when quota is exhausted) without the request being blocked.

1. `LIMIT_REQUEST_HEADERS_ENABLED` - Enables the custom request headers
1. `LIMIT_REQUEST_LIMIT_HEADER` - The default value is "RateLimit-Limit", setting the environment variable will specify an alternative header name
1. `LIMIT_REQUEST_REMAINING_HEADER` - The default value is "RateLimit-Remaining", setting the environment variable will specify an alternative header name
1. `LIMIT_REQUEST_RESET_HEADER` - The default value is "RateLimit-Reset", setting the environment variable will specify an alternative header name

# Tracing

Ratelimit service supports exporting spans in OLTP format. See [OpenTelemetry](https://opentelemetry.io/) for more information.

The following environment variables control the tracing feature:

1. `TRACING_ENABLED` - Enables the tracing feature. Only "true" and "false"(default) are allowed in this field.
1. `TRACING_EXPORTER_PROTOCOL` - Controls the protocol of exporter in tracing feature. Only "http"(default) and "grpc" are allowed in this field.
1. `TRACING_SERVICE_NAME` - Controls the service name appears in tracing span. The default value is "RateLimit".
1. `TRACING_SERVICE_NAMESPACE` - Controls the service namespace appears in tracing span. The default value is empty.
1. `TRACING_SERVICE_INSTANCE_ID` - Controls the service instance id appears in tracing span. It is recommended to put the pod name or container name in this field. The default value is a randomly generated version 4 uuid if unspecified.
1. Other fields in [OTLP Exporter Documentation](https://github.com/open-telemetry/opentelemetry-specification/blob/v1.8.0/specification/protocol/exporter.md). These section needs to be correctly configured in order to enable the exporter to export span to the correct destination.
1. `TRACING_SAMPLING_RATE` - Controls the sampling rate, defaults to 1 which means always sample. Valid range: 0.0-1.0. For high volume services, adjusting the sampling rate is recommended.
1. `OTEL_SEMCONV_STABILITY_OPT_IN` - Selects the OpenTelemetry semantic conventions used for the gRPC span attributes. By default spans follow the stable RPC conventions: `rpc.system.name`, a fully qualified `rpc.method` (`<service>/<method>`) and a string `rpc.response.status_code` (for example `OK`). The integer `rpc.grpc.status_code` is no longer emitted in any mode, so queries and alerts on it must move to `rpc.response.status_code`. Set `rpc/old` to keep `rpc.system`, `rpc.service` and the short `rpc.method`. Set `rpc/dup` to emit `rpc.system` and `rpc.service` alongside the new attributes; note that `rpc.method` stays fully qualified in this mode.

You may use the following commands to quickly setup a openTelemetry collector together with a Jaeger all-in-one binary for quickstart:

```bash
docker run --name otlp -d -p 4318 -p 4317 -v examples/otlp-collector:/tmp/otlp-collector otel/opentelemetry-collector:0.48.0 -- --config /tmp/otlp-collector/config.yaml
otelcol-contrib --config examples/otlp-collector/config.yaml

docker run -d --name jaeger -p 16686:16686 -p 14250:14250 jaegertracing/all-in-one:1.33
```

# TLS

Ratelimit supports TLS for it's gRPC endpoint.

The following environment variables control the TLS feature:

1. `GRPC_SERVER_USE_TLS` - Enables gRPC connections to server over TLS
1. `GRPC_SERVER_TLS_CERT` - Path to the file containing the server cert chain
1. `GRPC_SERVER_TLS_KEY` - Path to the file containing the server private key

Ratelimit uses [goruntime](https://github.com/lyft/goruntime) to watch the TLS certificate and key and will hot reload them on changes.

# mTLS

Ratelimit supports mTLS when Envoy sends requests to the service.

TLS must be enabled on the gRPC endpoint in order for mTLS to work see [TLS](#TLS).

The following variables can be set to enable mTLS on the Ratelimit service.

1. `GRPC_CLIENT_TLS_CACERT` - Path to the file containing the client CA certificate.
1. `GRPC_CLIENT_TLS_SAN` - (Optional) DNS Name to validate from the client cert during mTLS auth

Ratelimit uses [goruntime](https://github.com/lyft/goruntime) to watch the client CA certificate and will hot reload it on changes. New connections are verified against the reloaded CA, while established connections are kept.

Notes on the client CA reload:

1. The reloaded CA replaces the previous one immediately, so new connections with client certs signed only by the previous CA are rejected from then on. To rotate the client CA without disruption, first update `GRPC_CLIENT_TLS_CACERT` to a bundle containing both the old and the new CA, then rotate the client certs, and finally remove the old CA from the bundle.
1. The whole directory containing `GRPC_CLIENT_TLS_CACERT` is watched and read on every change, so place the CA file in a dedicated directory (e.g. a mounted Kubernetes Secret) rather than a shared one such as `/etc/ssl/certs`.

In the envoy config use, add the `transport_socket` section to the ratelimit service cluster config

```yaml
"name": "ratelimit"
"transport_socket":
  "name": "envoy.transport_sockets.tls"
  "typed_config":
    "@type": "type.googleapis.com/envoy.extensions.transport_sockets.tls.v3.UpstreamTlsContext"
    "common_tls_context":
      "tls_certificates":
        - "certificate_chain":
            "filename": "/opt/envoy/tls/ratelimit-client-cert.pem"
          "private_key":
            "filename": "/opt/envoy/tls/ratelimit-client-key.pem"
      "validation_context":
        "match_subject_alt_names":
          - "exact": "ratelimit.server.dnsname"
        "trusted_ca":
          "filename": "/opt/envoy/tls/ratelimit-server-ca.pem"
```

# Contact

- [envoy-announce](https://groups.google.com/forum/#!forum/envoy-announce): Low frequency mailing
  list where we will email announcements only.
- [envoy-users](https://groups.google.com/forum/#!forum/envoy-users): General user discussion.
  Please add `[ratelimit]` to the email subject.
- [envoy-dev](https://groups.google.com/forum/#!forum/envoy-dev): Envoy developer discussion (APIs,
  feature design, etc.). Please add `[ratelimit]` to the email subject.
- [Slack](https://envoyproxy.slack.com/): Slack, to get invited go [here](http://envoyslack.cncf.io).
  We have the IRC/XMPP gateways enabled if you prefer either of those. Once an account is created,
  connection instructions for IRC/XMPP can be found [here](https://envoyproxy.slack.com/account/gateways).
  The `#ratelimit-users` channel is used for discussions about the ratelimit service.
