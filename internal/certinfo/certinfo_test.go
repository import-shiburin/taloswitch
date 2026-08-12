package certinfo

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"math/big"
	"testing"
	"time"
)

func makeCert(t *testing.T, notBefore, notAfter time.Time, cn string, orgs []string) string {
	t.Helper()

	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}

	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: cn, Organization: orgs},
		NotBefore:    notBefore,
		NotAfter:     notAfter,
	}

	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, pub, priv)
	if err != nil {
		t.Fatal(err)
	}

	pemBytes := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})

	return base64.StdEncoding.EncodeToString(pemBytes)
}

func TestParse(t *testing.T) {
	notBefore := time.Date(2026, 8, 1, 0, 0, 0, 0, time.UTC)
	notAfter := time.Date(2027, 7, 16, 0, 0, 0, 0, time.UTC)

	info, err := Parse(makeCert(t, notBefore, notAfter, "os:admin", []string{"os:admin"}))
	if err != nil {
		t.Fatal(err)
	}

	if !info.NotAfter.Equal(notAfter) {
		t.Errorf("NotAfter = %v, want %v", info.NotAfter, notAfter)
	}

	if len(info.Roles) != 1 || info.Roles[0] != "os:admin" {
		t.Errorf("Roles = %v, want [os:admin]", info.Roles)
	}

	if info.CommonName != "os:admin" {
		t.Errorf("CommonName = %q, want os:admin", info.CommonName)
	}
}

func TestParseRejectsGarbage(t *testing.T) {
	tests := []struct {
		name string
		in   string
	}{
		{"empty", ""},
		{"not base64", "!!!not base64!!!"},
		{"base64 but not PEM", base64.StdEncoding.EncodeToString([]byte("hello"))},
		{"PEM but not a certificate", base64.StdEncoding.EncodeToString(
			pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: []byte("junk")}))},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := Parse(tt.in); err == nil {
				t.Error("expected an error")
			}
		})
	}

	if _, err := Parse(""); !errors.Is(err, ErrNoCertificate) {
		t.Errorf("empty input error = %v, want ErrNoCertificate", err)
	}
}

func TestExpiryText(t *testing.T) {
	now := time.Date(2026, 8, 12, 0, 0, 0, 0, time.UTC)

	tests := []struct {
		name     string
		notAfter time.Time
		want     string
	}{
		{"eleven months", now.AddDate(0, 11, 4), "expires in 11 months (2027-07-16)"},
		{"one year", now.AddDate(1, 0, 0), "expires in 1 year (2027-08-12)"},
		{"days", now.AddDate(0, 0, 5), "expires in 5 days (2026-08-17)"},
		{"hours", now.Add(5 * time.Hour), "expires in 5 hours (2026-08-12)"},
		{"expired", now.AddDate(0, 0, -3), "EXPIRED 3 days ago (2026-08-09)"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			info := &Info{NotAfter: tt.notAfter}

			if got := info.ExpiryText(now); got != tt.want {
				t.Errorf("ExpiryText = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestExpired(t *testing.T) {
	now := time.Date(2026, 8, 12, 0, 0, 0, 0, time.UTC)

	if (&Info{NotAfter: now.Add(time.Hour)}).Expired(now) {
		t.Error("a certificate valid for another hour reported as expired")
	}

	if !(&Info{NotAfter: now.Add(-time.Hour)}).Expired(now) {
		t.Error("an hour-old expiry reported as valid")
	}
}
