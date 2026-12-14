package settings

import (
	"crypto/tls"
	"fmt"
	"strings"
)

// TLS modes set through COMPLIANCE_POLICY, for post-quantum key exchange and the NSA CNSA suites.
// A control plane that restricts the proxies and its xDS server the same way sets the same mode
// here, so both sides of each connection still agree.
const (
	compliancePQC   = "pqc"
	complianceCNSA1 = "cnsa-1.0"
	complianceCNSA2 = "cnsa-2.0"
)

func parseCompliancePolicy(s string) (string, error) {
	switch p := strings.TrimSpace(s); p {
	case "", compliancePQC, complianceCNSA1, complianceCNSA2:
		return p, nil
	default:
		return "", fmt.Errorf("unknown COMPLIANCE_POLICY %q: use one of %q, %q or %q", s, compliancePQC, complianceCNSA1, complianceCNSA2)
	}
}

// applyCompliancePolicy limits a TLS config to what the mode allows. Go's crypto/tls supports
// MLKEM1024 but doesn't offer it by default, so it is listed explicitly.
func applyCompliancePolicy(policy string, cfg *tls.Config) {
	if cfg == nil {
		return
	}
	switch policy {
	case compliancePQC:
		cfg.MinVersion = tls.VersionTLS13
		cfg.CurvePreferences = []tls.CurveID{tls.X25519MLKEM768, tls.MLKEM1024}
	case complianceCNSA1:
		if cfg.MinVersion < tls.VersionTLS12 {
			cfg.MinVersion = tls.VersionTLS12
		}
		cfg.CurvePreferences = []tls.CurveID{tls.MLKEM1024, tls.CurveP384}
		// Only applies to TLS 1.2; Go doesn't let TLS 1.3 suites be configured.
		cfg.CipherSuites = []uint16{
			tls.TLS_ECDHE_ECDSA_WITH_AES_256_GCM_SHA384,
			tls.TLS_ECDHE_RSA_WITH_AES_256_GCM_SHA384,
		}
	case complianceCNSA2:
		cfg.MinVersion = tls.VersionTLS13
		cfg.CurvePreferences = []tls.CurveID{tls.MLKEM1024}
	}
}
