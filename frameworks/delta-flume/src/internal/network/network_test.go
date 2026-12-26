package network

import "testing"

func TestPrivateHost(t *testing.T) {
	for host, want := range map[string]bool{
		"127.0.0.1": true, "::1": true, "10.1.2.3": true, "192.168.1.5": true, "100.64.3.2": true, "fd7a:115c:a1e0::9": true, "::ffff:10.0.0.1": true,
		"localhost": true, "mini": true, "mini.tail1234.ts.net": true, "mini.local.": true,
		"8.8.8.8": false, "100.128.0.1": false, "0.0.0.0": false, "bark.example": false, "ts.net.example": false, "evilts.net": false,
	} {
		if got := PrivateHost(host); got != want {
			t.Errorf("%s: got %v, want %v", host, got, want)
		}
	}
}

func TestLoopback(t *testing.T) {
	for host, want := range map[string]bool{"127.0.0.1": true, "::1": true, "localhost": true, "100.64.0.1": false, "mini.example.ts.net": false} {
		if got := Loopback(host); got != want {
			t.Errorf("%s: got %t", host, got)
		}
	}
}
