package web_test

import (
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/fleet"
	fleetapp "github.com/riyanhossain/clientoutreach/internal/fleet/app"
	"github.com/riyanhossain/clientoutreach/internal/fleet/web"
)

// A bot shares a network with the fleet and can forge Host and Origin, so
// the main screen judges a request by its source address first.
func TestMainScreenRefusesBotAddresses(t *testing.T) {
	app := &fakeApp{slots: []fleetapp.Slot{live(1, "Accounting firm leads", nil)}, samples: map[string][]fleet.Sample{},
		bot: netip.MustParseAddr("172.21.0.3")}
	h := web.New(app, clock.NewFake(now), web.Keys{}, nil)

	tests := []struct {
		name, remote, path string
		want               int
	}{
		{"a bot", "172.21.0.3:40000", "/", http.StatusForbidden},
		{"a bot as an IPv4-mapped IPv6 address", "[::ffff:172.21.0.3]:40000", "/", http.StatusForbidden},
		{"a bot asking /healthz", "172.21.0.3:40000", "/healthz", http.StatusForbidden},
		{"a bot posting a control", "172.21.0.3:40000", "/pause-all", http.StatusForbidden},
		{"an unreadable source", "nonsense", "/", http.StatusForbidden},
		{"loopback", "127.0.0.1:40000", "/", http.StatusOK},
		{"an unknown address", "172.21.0.1:40000", "/", http.StatusOK},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			method := http.MethodGet
			if tt.path == "/pause-all" {
				method = http.MethodPost
			}
			req := httptest.NewRequest(method, "http://127.0.0.1:7878"+tt.path, nil)
			req.RemoteAddr = tt.remote
			req.Header.Set("Origin", "http://127.0.0.1:7878")
			rec := httptest.NewRecorder()
			calls := len(app.callLog())

			h.ServeHTTP(rec, req)

			if rec.Code != tt.want {
				t.Errorf("%s %s from %s = %d, want %d", method, tt.path, tt.remote, rec.Code, tt.want)
			}
			if tt.want == http.StatusForbidden && len(app.callLog()) > calls {
				t.Errorf("a refused request reached the fleet: %v", app.callLog()[calls:])
			}
		})
	}
}
