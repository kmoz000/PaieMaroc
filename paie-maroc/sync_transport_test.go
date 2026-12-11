package main

import "testing"

func TestCheckSyncTransport(t *testing.T) {
	t.Parallel()
	allowed := []struct {
		endpoint string
		wg       bool
	}{
		{"http://192.168.1.20:8080", false}, {"http://10.8.0.2", false}, {"http://172.16.3.4:9000", false},
		{"http://100.70.1.2", false}, {"http://[fd00::12]:8080", false}, {"http://localhost:8080", false},
		{"https://paie.example.ma", false}, {"http://203.0.113.10:8080", true},
	}
	for _, c := range allowed {
		if err := checkSyncTransport(c.endpoint, c.wg); err != nil {
			t.Errorf("%s (wg=%v) refused: %v", c.endpoint, c.wg, err)
		}
	}
	for _, endpoint := range []string{"http://203.0.113.10:8080", "http://8.8.8.8", "ftp://10.0.0.1", "http://"} {
		if err := checkSyncTransport(endpoint, false); err == nil {
			t.Errorf("%s accepted over clear text", endpoint)
		}
	}
}
