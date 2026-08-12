package probe

import "testing"

func TestAddress(t *testing.T) {
	tests := []struct {
		name     string
		endpoint string
		want     string
	}{
		{"bare host gets apid port", "talos.example.com", "talos.example.com:50000"},
		{"explicit port is kept", "talos.example.com:443", "talos.example.com:443"},
		{"ipv4", "10.0.0.1", "10.0.0.1:50000"},
		{"ipv4 with port", "10.0.0.1:50001", "10.0.0.1:50001"},
		{"ipv6 is bracketed", "fd00::1", "[fd00::1]:50000"},
		{"bracketed ipv6 with port", "[fd00::1]:50000", "[fd00::1]:50000"},
		{"https scheme is stripped", "https://talos.example.com", "talos.example.com:50000"},
		{"scheme and port", "https://talos.example.com:443", "talos.example.com:443"},
		{"path is dropped", "https://omni.example.com/cluster", "omni.example.com:50000"},
		{"trailing slash", "https://talos.example.com/", "talos.example.com:50000"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Address(tt.endpoint); got != tt.want {
				t.Errorf("Address(%q) = %q, want %q", tt.endpoint, got, tt.want)
			}
		})
	}
}
