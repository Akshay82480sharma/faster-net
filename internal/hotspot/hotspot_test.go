package hotspot

import (
	"testing"
)

func TestHotspotGetStatus(t *testing.T) {
	st, err := GetStatus(true)
	if err != nil {
		t.Fatalf("GetStatus failed: %v", err)
	}
	if !st.Supported {
		t.Logf("Hotspot not supported or Wi-Fi Direct unavailable: %v", st.Error)
		return
	}
	t.Logf("Hotspot Status: State=%s, IsOn=%v, SSID=%s, Profile=%s", st.State, st.IsOn, st.SSID, st.ProfileName)
}
