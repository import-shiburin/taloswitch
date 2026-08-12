// Package probe performs a cheap liveness check against a Talos endpoint.
//
// a TCP handshake on the apid port, not an API call: the preview pane needs an
// answer well under a second, and a dial already separates "reachable from here"
// from the failure everyone hits (wrong VPN, node down).
package probe

import (
	"net"
	"strconv"
	"strings"
	"time"
)

// mirrors constants.ApidPort; that import drags in containerd/go-cni for one int
const apidPort = 50000

type Result struct {
	Endpoint string
	Address  string
	Latency  time.Duration
	Err      error
}

func (r Result) OK() bool { return r.Err == nil }

func Dial(endpoint string, timeout time.Duration) Result {
	addr := Address(endpoint)
	res := Result{Endpoint: endpoint, Address: addr}

	start := time.Now()

	conn, err := net.DialTimeout("tcp", addr, timeout)
	if err != nil {
		res.Err = err

		return res
	}

	defer conn.Close() //nolint:errcheck

	res.Latency = time.Since(start)

	return res
}

func DialAll(endpoints []string, timeout time.Duration) []Result {
	results := make([]Result, len(endpoints))

	done := make(chan struct{}, len(endpoints))

	for i, ep := range endpoints {
		go func() {
			results[i] = Dial(ep, timeout)
			done <- struct{}{}
		}()
	}

	for range endpoints {
		<-done
	}

	return results
}

func Address(endpoint string) string {
	ep := strings.TrimSuffix(endpoint, "/")

	if i := strings.Index(ep, "://"); i >= 0 {
		ep = ep[i+3:]
	}

	if i := strings.IndexByte(ep, '/'); i >= 0 {
		ep = ep[:i]
	}

	// only succeeds with a port present; bare IPv6 fails, JoinHostPort re-brackets
	if _, _, err := net.SplitHostPort(ep); err == nil {
		return ep
	}

	return net.JoinHostPort(ep, strconv.Itoa(apidPort))
}
