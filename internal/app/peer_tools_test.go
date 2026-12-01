package app

import (
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/desktoppair"
)

func TestDesktopPeerTakeoverSelectsOnlyOneOnlineExactDevice(t *testing.T) {
	status := desktoppair.Status{Online: true, Devices: []desktoppair.Device{
		{ID: "one", Name: "Studio", Online: true},
		{ID: "two", Name: "Studio"},
		{ID: "sub", Name: "Studio Lab", Online: true},
		{ID: "other", Name: "Travel", Online: true},
	}}
	for _, tt := range []struct{ id, name, want, failure string }{
		{"", "", "", "bad_request"},
		{"", "studio", "", "conflict"},
		{"one", "studio", "one", ""},
		{"one", "Travel", "", "not_found"},
		{"two", "", "", "offline"},
		{"", "Lab", "", "not_found"},
		{"", "Studio Lab", "sub", ""},
	} {
		device, err := takeoverDevice(status, tt.id, tt.name)
		if tt.failure != "" {
			if device.ID != "" || desktoppair.Code(err) != tt.failure {
				t.Errorf("resolve %q %q: got %q, %v", tt.id, tt.name, device.ID, err)
			}
		} else if err != nil || device.ID != tt.want {
			t.Errorf("resolve %q %q: got %q, %v", tt.id, tt.name, device.ID, err)
		}
	}
	if _, err := takeoverDevice(desktoppair.Status{State: "connecting"}, "", "Studio"); desktoppair.Code(err) != "connecting" {
		t.Fatalf("connection state lost: %v", err)
	}
}
