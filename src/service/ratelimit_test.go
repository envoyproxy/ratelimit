package ratelimit

import (
	"context"
	"os"
	"sync"
	"testing"

	ratelimitv3 "github.com/envoyproxy/go-control-plane/envoy/extensions/common/ratelimit/v3"
	pb "github.com/envoyproxy/go-control-plane/envoy/service/ratelimit/v3"
	"github.com/google/go-cmp/cmp"
	gostats "github.com/lyft/gostats"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/testing/protocmp"
	"google.golang.org/protobuf/types/known/structpb"
	"google.golang.org/protobuf/types/known/wrapperspb"

	"github.com/envoyproxy/ratelimit/src/config"
	mock_stats "github.com/envoyproxy/ratelimit/test/mocks/stats"
)

func TestRatelimitToMetadata(t *testing.T) {
	cases := []struct {
		name              string
		req               *pb.RateLimitRequest
		passedDescriptors []int
		limitsToCheck     []*config.RateLimit
		quotaMode         bool
		expected          string
	}{
		{
			name: "Single descriptor with single entry, no quota violations",
			req: &pb.RateLimitRequest{
				Domain: "fake-domain",
				Descriptors: []*ratelimitv3.RateLimitDescriptor{
					{
						Entries: []*ratelimitv3.RateLimitDescriptor_Entry{
							{
								Key:   "key1",
								Value: "val1",
							},
						},
					},
				},
			},
			passedDescriptors: nil,
			limitsToCheck:     []*config.RateLimit{nil},
			expected: `{
    "descriptors": [
        {
            "entries": [
                "key1=val1"
            ]
        }
    ],
    "domain": "fake-domain"
}`,
		},
		{
			name: "Single descriptor with quota mode violation",
			req: &pb.RateLimitRequest{
				Domain: "quota-domain",
				Descriptors: []*ratelimitv3.RateLimitDescriptor{
					{
						Entries: []*ratelimitv3.RateLimitDescriptor_Entry{
							{
								Key:   "quota_key",
								Value: "quota_val",
							},
						},
					},
				},
			},
			passedDescriptors: []int{0},
			limitsToCheck: []*config.RateLimit{
				{
					QuotaMode: true,
					Metadata: &structpb.Struct{
						Fields: map[string]*structpb.Value{
							"name": structpb.NewStringValue("service_1"),
						},
					},
				},
			},
			quotaMode: true,
			expected: `{
    "descriptors": [
        {
            "entries": [
                "quota_key=quota_val"
            ]
        }
    ],
    "domain": "quota-domain",
    "metadata": {
        "name": "service_1"
    },
    "passedBackends": []
}`,
		},
		{
			name: "Multiple descriptors with mixed quota violations",
			req: &pb.RateLimitRequest{
				Domain: "mixed-domain",
				Descriptors: []*ratelimitv3.RateLimitDescriptor{
					{
						Entries: []*ratelimitv3.RateLimitDescriptor_Entry{
							{
								Key:   "regular_key",
								Value: "regular_val",
							},
						},
					},
					{
						Entries: []*ratelimitv3.RateLimitDescriptor_Entry{
							{
								Key:   "quota_key",
								Value: "quota_val",
							},
						},
					},
					{
						Entries: []*ratelimitv3.RateLimitDescriptor_Entry{
							{
								Key:   "another_quota",
								Value: "another_val",
							},
						},
					},
				},
			},
			passedDescriptors: []int{1, 2},
			quotaMode:         true,
			limitsToCheck: []*config.RateLimit{
				{
					QuotaMode: false,
					Metadata: &structpb.Struct{
						Fields: map[string]*structpb.Value{
							"name": structpb.NewStringValue("service_1"),
						},
					},
				},
				{
					QuotaMode: true,
					Metadata: &structpb.Struct{
						Fields: map[string]*structpb.Value{
							"name": structpb.NewStringValue("service_2"),
						},
					},
				},
				{
					QuotaMode: true,
					Metadata: &structpb.Struct{
						Fields: map[string]*structpb.Value{
							"name": structpb.NewStringValue("service_3"),
						},
					},
				},
			},
			expected: `{
    "descriptors": [
        {
            "entries": [
                "regular_key=regular_val"
            ]
        },
        {
            "entries": [
                "quota_key=quota_val"
            ]
        },
        {
            "entries": [
                "another_quota=another_val"
            ]
        }
    ],
    "domain": "mixed-domain",
    "metadata": {
        "name": "service_2"
    },
    "passedBackends": []
}`,
		},
		{
			name: "Request with hits addend",
			req: &pb.RateLimitRequest{
				Domain:     "addend-domain",
				HitsAddend: 5,
				Descriptors: []*ratelimitv3.RateLimitDescriptor{
					{
						Entries: []*ratelimitv3.RateLimitDescriptor_Entry{
							{
								Key:   "test_key",
								Value: "test_val",
							},
						},
					},
				},
			},
			passedDescriptors: []int{0},
			quotaMode:         true,
			limitsToCheck: []*config.RateLimit{
				{
					QuotaMode: true,
				},
			},
			expected: `{
    "descriptors": [
        {
            "entries": [
                "test_key=test_val"
            ]
        }
    ],
    "domain": "addend-domain",
    "hitsAddend": 5,
    "passedBackends": []
}`,
		},
		{
			name: "Quota mode passed backends deduped by group",
			req: &pb.RateLimitRequest{
				Domain: "quota-domain",
				Descriptors: []*ratelimitv3.RateLimitDescriptor{
					{
						Entries: []*ratelimitv3.RateLimitDescriptor_Entry{
							{Key: "backend_name", Value: "ns/be"},
							{Key: "model_name_override", Value: "gpt-4o-mini"},
							{Key: "rule-0-x-api-key|premium-match-0", Value: "rule-0-x-api-key|premium-match-0"},
						},
					},
					{
						Entries: []*ratelimitv3.RateLimitDescriptor_Entry{
							{Key: "backend_name", Value: "ns/be"},
							{Key: "model_name_override", Value: "gpt-4o-mini"},
							{Key: "rule-1-match--1", Value: "rule-1-match--1"},
						},
					},
					{
						Entries: []*ratelimitv3.RateLimitDescriptor_Entry{
							{Key: "backend_name", Value: "ns/be"},
							{Key: "model_name_override", Value: "gpt-5-mini"},
							{Key: "rule-1-match--1", Value: "rule-1-match--1"},
						},
					},
				},
			},
			passedDescriptors: []int{0, 1, 2},
			quotaMode:         true,
			limitsToCheck: []*config.RateLimit{
				{QuotaMode: true},
				{QuotaMode: true},
				{QuotaMode: true},
			},
			expected: `{
    "descriptors": [
        {
            "entries": [
                "backend_name=ns/be",
                "model_name_override=gpt-4o-mini",
                "rule-0-x-api-key|premium-match-0=rule-0-x-api-key|premium-match-0"
            ]
        },
        {
            "entries": [
                "backend_name=ns/be",
                "model_name_override=gpt-4o-mini",
                "rule-1-match--1=rule-1-match--1"
            ]
        },
        {
            "entries": [
                "backend_name=ns/be",
                "model_name_override=gpt-5-mini",
                "rule-1-match--1=rule-1-match--1"
            ]
        }
    ],
    "domain": "quota-domain",
    "passedBackends": [
        {
            "backend_name": "ns/be",
            "model_name_override": "gpt-4o-mini"
        },
        {
            "backend_name": "ns/be",
            "model_name_override": "gpt-5-mini"
        }
    ]
}`,
		},
		{
			name: "Passed backends omitted when not quota mode",
			req: &pb.RateLimitRequest{
				Domain: "regular-domain",
				Descriptors: []*ratelimitv3.RateLimitDescriptor{
					{
						Entries: []*ratelimitv3.RateLimitDescriptor_Entry{
							{Key: "backend_name", Value: "ns/be"},
							{Key: "model_name_override", Value: "gpt-4o-mini"},
						},
					},
				},
			},
			passedDescriptors: []int{0},
			quotaMode:         false,
			limitsToCheck:     []*config.RateLimit{nil},
			expected: `{
    "descriptors": [
        {
            "entries": [
                "backend_name=ns/be",
                "model_name_override=gpt-4o-mini"
            ]
        }
    ],
    "domain": "regular-domain"
}`,
		},
		{
			name: "Quota mode backend only pair",
			req: &pb.RateLimitRequest{
				Domain: "quota-domain",
				Descriptors: []*ratelimitv3.RateLimitDescriptor{
					{
						Entries: []*ratelimitv3.RateLimitDescriptor_Entry{
							{Key: "backend_name", Value: "ns/be"},
						},
					},
				},
			},
			passedDescriptors: []int{0},
			quotaMode:         true,
			limitsToCheck:     []*config.RateLimit{{QuotaMode: true}},
			expected: `{
    "descriptors": [
        {
            "entries": [
                "backend_name=ns/be"
            ]
        }
    ],
    "domain": "quota-domain",
    "passedBackends": [
        {
            "backend_name": "ns/be",
            "model_name_override": ""
        }
    ]
}`,
		},
		{
			name: "Quota mode skips descriptors without backend or model",
			req: &pb.RateLimitRequest{
				Domain: "quota-domain",
				Descriptors: []*ratelimitv3.RateLimitDescriptor{
					{
						Entries: []*ratelimitv3.RateLimitDescriptor_Entry{
							{Key: "quota_key", Value: "quota_val"},
						},
					},
				},
			},
			passedDescriptors: []int{0},
			quotaMode:         true,
			limitsToCheck:     []*config.RateLimit{{QuotaMode: true}},
			expected: `{
    "descriptors": [
        {
            "entries": [
                "quota_key=quota_val"
            ]
        }
    ],
    "domain": "quota-domain",
    "passedBackends": []
}`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := ratelimitToMetadata(tc.req, tc.passedDescriptors, tc.limitsToCheck, tc.quotaMode)
			expected := &structpb.Struct{}
			err := protojson.Unmarshal([]byte(tc.expected), expected)
			require.NoError(t, err)

			if diff := cmp.Diff(got, expected, protocmp.Transform()); diff != "" {
				t.Errorf("diff: %s", diff)
			}
		})
	}
}

func TestQuotaGroupKey(t *testing.T) {
	entry := func(k, v string) *ratelimitv3.RateLimitDescriptor_Entry {
		return &ratelimitv3.RateLimitDescriptor_Entry{Key: k, Value: v}
	}

	cases := []struct {
		name     string
		entries  []*ratelimitv3.RateLimitDescriptor_Entry
		expected string
	}{
		{
			name: "backend and model identify the group",
			entries: []*ratelimitv3.RateLimitDescriptor_Entry{
				entry("backend_name", "ns/be"),
				entry("model_name_override", "gpt-4o-mini"),
				entry("rule-0-x-api-key|premium-match-0", "rule-0-x-api-key|premium-match-0"),
			},
			expected: "ns/be|gpt-4o-mini",
		},
		{
			name: "default bucket shares the group with a tenant rule",
			entries: []*ratelimitv3.RateLimitDescriptor_Entry{
				entry("backend_name", "ns/be"),
				entry("model_name_override", "gpt-4o-mini"),
				entry("rule-1-match--1", "rule-1-match--1"),
			},
			expected: "ns/be|gpt-4o-mini",
		},
		{
			name: "different model is a different group",
			entries: []*ratelimitv3.RateLimitDescriptor_Entry{
				entry("backend_name", "ns/be"),
				entry("model_name_override", "gpt-5-mini"),
				entry("rule-1-match--1", "rule-1-match--1"),
			},
			expected: "ns/be|gpt-5-mini",
		},
		{
			name: "backend only",
			entries: []*ratelimitv3.RateLimitDescriptor_Entry{
				entry("backend_name", "ns/be"),
			},
			expected: "ns/be|",
		},
		{
			name: "no backend or model falls back to full entry list",
			entries: []*ratelimitv3.RateLimitDescriptor_Entry{
				entry("quota_key", "quota_val"),
			},
			expected: "quota_key=quota_val;",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := quotaGroupKey(&ratelimitv3.RateLimitDescriptor{Entries: tc.entries})
			require.Equal(t, tc.expected, got)
		})
	}
}

// stubConfigEvent is a minimal ConfigUpdateEvent that always returns a no-op config
// with no error, allowing SetConfig to proceed to the settings-reading section.
type stubConfigEvent struct{}

func (s stubConfigEvent) GetConfig() (config.RateLimitConfig, any) {
	return &stubRLConfig{}, nil
}

// stubRLConfig satisfies config.RateLimitConfig with no-op methods.
type stubRLConfig struct{}

func (s *stubRLConfig) Dump() string { return "" }
func (s *stubRLConfig) GetLimit(_ context.Context, _ string, _ *ratelimitv3.RateLimitDescriptor) *config.RateLimit {
	return nil
}
func (s *stubRLConfig) IsEmptyDomains() bool { return false }

func newMinimalService(t *testing.T) *service {
	t.Helper()
	store := gostats.NewStore(gostats.NewNullSink(), false)
	mgr := mock_stats.NewMockStatManager(store)
	return &service{
		configLock: sync.RWMutex{},
		stats:      mgr.NewServiceStats(),
	}
}

// TestResponseHeadersEnabledResetToFalseOnHotReload verifies that customHeadersEnabled
// is unconditionally assigned on every SetConfig call, not only set to true.
// Without the fix, the flag is only ever set to true and never cleared, so a
// hot-reload that turns off LIMIT_RESPONSE_HEADERS_ENABLED has no effect.
func TestResponseHeadersEnabledResetToFalseOnHotReload(t *testing.T) {
	// Start with the feature enabled.
	os.Setenv("LIMIT_RESPONSE_HEADERS_ENABLED", "true")
	defer os.Unsetenv("LIMIT_RESPONSE_HEADERS_ENABLED")

	svc := newMinimalService(t)

	// First load: env var ON → flag must become true.
	svc.SetConfig(stubConfigEvent{}, false)
	assert.True(t, svc.customHeadersEnabled, "customHeadersEnabled should be true after initial load with env var on")

	// Operator turns off the env var; next hot-reload must clear the flag.
	os.Unsetenv("LIMIT_RESPONSE_HEADERS_ENABLED")
	svc.SetConfig(stubConfigEvent{}, false)

	// Bug: without the fix, this assertion fails because the if-only guard never
	// resets the field to false.
	assert.False(t, svc.customHeadersEnabled, "customHeadersEnabled should be false after reload with env var off")
}

// TestRequestHeadersEnabledResetToFalseOnHotReload verifies that requestHeadersEnabled
// is unconditionally assigned on every SetConfig call, not only set to true.
// Without the fix, the flag is only ever set to true and never cleared, so a
// hot-reload that turns off LIMIT_REQUEST_HEADERS_ENABLED has no effect.
func TestRequestHeadersEnabledResetToFalseOnHotReload(t *testing.T) {
	// Start with the feature enabled.
	os.Setenv("LIMIT_REQUEST_HEADERS_ENABLED", "true")
	defer os.Unsetenv("LIMIT_REQUEST_HEADERS_ENABLED")

	svc := newMinimalService(t)

	// First load: env var ON → flag must become true.
	svc.SetConfig(stubConfigEvent{}, false)
	assert.True(t, svc.requestHeadersEnabled, "requestHeadersEnabled should be true after initial load with env var on")

	// Operator turns off the env var; next hot-reload must clear the flag.
	os.Unsetenv("LIMIT_REQUEST_HEADERS_ENABLED")
	svc.SetConfig(stubConfigEvent{}, false)

	// Bug: without the fix, this assertion fails because the if-only guard never
	// resets the field to false.
	assert.False(t, svc.requestHeadersEnabled, "requestHeadersEnabled should be false after reload with env var off")
}

type multiplierHeaderClock int64

func (c multiplierHeaderClock) UnixNow() int64 { return int64(c) }

func TestUnitMultiplierResetHeaders(t *testing.T) {
	svc := &service{
		customHeaderClock:        multiplierHeaderClock(2222),
		customHeaderResetHeader:  "RateLimit-Reset",
		requestHeaderResetHeader: "X-Request-RateLimit-Reset",
	}
	status := &pb.RateLimitResponse_DescriptorStatus{
		CurrentLimit: &pb.RateLimitResponse_RateLimit{
			Unit:           pb.RateLimitResponse_RateLimit_MINUTE,
			UnitMultiplier: wrapperspb.UInt32(10),
		},
	}
	assert.Equal(t, "178", svc.rateLimitResetHeader(status).Value)
	assert.Equal(t, "178", svc.rateLimitRequestResetHeader(status).Value)
}

func TestUnitMultiplierPerUnitHeaders(t *testing.T) {
	statuses := []*pb.RateLimitResponse_DescriptorStatus{
		{CurrentLimit: &pb.RateLimitResponse_RateLimit{Unit: pb.RateLimitResponse_RateLimit_SECOND, RequestsPerUnit: 10}, LimitRemaining: 5},
		{CurrentLimit: &pb.RateLimitResponse_RateLimit{Unit: pb.RateLimitResponse_RateLimit_SECOND, UnitMultiplier: wrapperspb.UInt32(30), RequestsPerUnit: 100}, LimitRemaining: 4},
		{CurrentLimit: &pb.RateLimitResponse_RateLimit{Unit: pb.RateLimitResponse_RateLimit_SECOND, UnitMultiplier: wrapperspb.UInt32(1), RequestsPerUnit: 20}, LimitRemaining: 6},
		{CurrentLimit: &pb.RateLimitResponse_RateLimit{Unit: pb.RateLimitResponse_RateLimit_SECOND, UnitMultiplier: wrapperspb.UInt32(30), RequestsPerUnit: 200}, LimitRemaining: 3},
	}
	values := func() map[string]string {
		headers := (&service{}).perUnitHeaders(statuses)
		result := make(map[string]string, len(headers))
		for _, header := range headers {
			result[header.Key] = header.Value
		}
		return result
	}
	assert.Equal(t, map[string]string{
		"RateLimit-Limit-Seconds":        "10",
		"RateLimit-Remaining-Seconds":    "5",
		"RateLimit-Limit-30-Seconds":     "200",
		"RateLimit-Remaining-30-Seconds": "3",
	}, values())

	// Changing the closest one-unit descriptor does not hide the
	// independent 30-second window.
	statuses[0].LimitRemaining = 2
	assert.Equal(t, map[string]string{
		"RateLimit-Limit-Seconds":        "10",
		"RateLimit-Remaining-Seconds":    "2",
		"RateLimit-Limit-30-Seconds":     "200",
		"RateLimit-Remaining-30-Seconds": "3",
	}, values())
}
