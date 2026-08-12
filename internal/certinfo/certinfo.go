// Package certinfo reads the client certificate in a talosconfig context.
//
// talos stores the PEM text base64-encoded, so `crt` decodes twice.
package certinfo

import (
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"fmt"
	"math"
	"time"
)

// normal for SideroV1 contexts, not a fault
var ErrNoCertificate = errors.New("context has no client certificate")

type Info struct {
	CommonName string
	Roles      []string
	NotBefore  time.Time
	NotAfter   time.Time
}

func Parse(b64 string) (*Info, error) {
	if b64 == "" {
		return nil, ErrNoCertificate
	}

	pemBytes, err := base64.StdEncoding.DecodeString(b64)
	if err != nil {
		return nil, fmt.Errorf("decoding base64: %w", err)
	}

	block, _ := pem.Decode(pemBytes)
	if block == nil {
		return nil, errors.New("certificate is not a valid PEM block")
	}

	crt, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("parsing certificate: %w", err)
	}

	return &Info{
		CommonName: crt.Subject.CommonName,
		Roles:      crt.Subject.Organization,
		NotBefore:  crt.NotBefore,
		NotAfter:   crt.NotAfter,
	}, nil
}

func (i *Info) Remaining(now time.Time) time.Duration {
	return i.NotAfter.Sub(now)
}

func (i *Info) Expired(now time.Time) bool {
	return i.Remaining(now) <= 0
}

func (i *Info) ExpiryText(now time.Time) string {
	stamp := i.NotAfter.Format("2006-01-02")

	if i.Expired(now) {
		return fmt.Sprintf("EXPIRED %s ago (%s)", humanDuration(-i.Remaining(now)), stamp)
	}

	return fmt.Sprintf("expires in %s (%s)", humanDuration(i.Remaining(now)), stamp)
}

// thresholds match `talosctl config info`
func humanDuration(d time.Duration) string {
	switch days := int(math.Round(d.Hours() / 24)); {
	case days >= 365:
		return plural(days/365, "year")
	case days >= 60:
		return plural(days/30, "month")
	case days >= 2:
		return plural(days, "day")
	case d >= time.Hour:
		return plural(int(d.Hours()), "hour")
	case d >= time.Minute:
		return plural(int(d.Minutes()), "minute")
	default:
		return "less than a minute"
	}
}

func plural(n int, unit string) string {
	if n == 1 {
		return fmt.Sprintf("1 %s", unit)
	}

	return fmt.Sprintf("%d %ss", n, unit)
}
