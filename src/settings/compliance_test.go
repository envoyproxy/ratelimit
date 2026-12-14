package settings

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseCompliancePolicy(t *testing.T) {
	for _, in := range []string{"", "pqc", "cnsa-1.0", "cnsa-2.0"} {
		got, err := parseCompliancePolicy(in)
		require.NoError(t, err)
		assert.Equal(t, in, got)
	}
	_, err := parseCompliancePolicy("cnsa")
	assert.ErrorContains(t, err, "unknown COMPLIANCE_POLICY")
}

func TestApplyCompliancePolicy(t *testing.T) {
	cases := map[string][]tls.CurveID{
		"pqc":      {tls.X25519MLKEM768, tls.MLKEM1024},
		"cnsa-1.0": {tls.MLKEM1024, tls.CurveP384},
		"cnsa-2.0": {tls.MLKEM1024},
	}
	for policy, curves := range cases {
		cfg := &tls.Config{}
		applyCompliancePolicy(policy, cfg)
		assert.Equal(t, curves, cfg.CurvePreferences, policy)
	}
	cfg := &tls.Config{}
	applyCompliancePolicy("", cfg)
	assert.Equal(t, &tls.Config{}, cfg)
}

// TestNewSettingsCompliancePolicy checks that the mode reaches both the gRPC server Envoy
// connects to and the client connection to Envoy Gateway's xDS server.
func TestNewSettingsCompliancePolicy(t *testing.T) {
	dir := t.TempDir()
	certFile, keyFile := writeKeyPair(t, dir)
	t.Setenv("COMPLIANCE_POLICY", "cnsa-2.0")
	t.Setenv("GRPC_SERVER_USE_TLS", "true")
	t.Setenv("GRPC_SERVER_TLS_CERT", certFile)
	t.Setenv("GRPC_SERVER_TLS_KEY", keyFile)
	t.Setenv("CONFIG_GRPC_XDS_SERVER_USE_TLS", "true")
	t.Setenv("CONFIG_GRPC_XDS_CLIENT_TLS_CERT", certFile)
	t.Setenv("CONFIG_GRPC_XDS_CLIENT_TLS_KEY", keyFile)

	s := NewSettings()
	for _, cfg := range []*tls.Config{s.GrpcServerTlsConfig, s.ConfigGrpcXdsTlsConfig} {
		require.NotNil(t, cfg)
		assert.Equal(t, []tls.CurveID{tls.MLKEM1024}, cfg.CurvePreferences)
		assert.Equal(t, uint16(tls.VersionTLS13), cfg.MinVersion)
	}

	t.Setenv("COMPLIANCE_POLICY", "cnsa-3.0")
	assert.Panics(t, func() { NewSettings() })
}

func writeKeyPair(t *testing.T, dir string) (string, string) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P384(), rand.Reader)
	require.NoError(t, err)
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "ratelimit"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	require.NoError(t, err)
	keyDER, err := x509.MarshalPKCS8PrivateKey(key)
	require.NoError(t, err)
	certFile, keyFile := filepath.Join(dir, "tls.crt"), filepath.Join(dir, "tls.key")
	require.NoError(t, os.WriteFile(certFile, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o600))
	require.NoError(t, os.WriteFile(keyFile, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER}), 0o600))
	return certFile, keyFile
}
