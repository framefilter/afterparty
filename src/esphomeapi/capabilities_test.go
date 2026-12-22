package esphomeapi

import "testing"

// sendspinDevice: ein Gerät mit Sendspin-Client, das den Pairing-Token ausgibt (API 1.15).
type sendspinDevice struct{ fakeDevice }

func (d *sendspinDevice) DeviceInfo() DeviceInfoResponse {
	di := d.fakeDevice.DeviceInfo()
	di.VoiceAssistantFeatureFlags = VoiceFeatureVoiceAssistant
	return di
}
func (d *sendspinDevice) Capabilities() DeviceCapabilitiesResponse {
	return DeviceCapabilitiesResponse{VoiceAssistant: VoiceAssistantCapabilities{FeatureFlags: VoiceFeatureVoiceAssistant},
		Sendspin: SendspinCapabilities{FeatureFlags: SendspinFeaturePairingToken, ClientID: "abc"}}
}
func (d *sendspinDevice) SendspinPairingToken() SendspinPairingTokenResponse {
	return SendspinPairingTokenResponse{Status: SendspinTokenOK, Token: "geheim"}
}

func ask[T any](t *testing.T, c *testClient, m Message, want uint16) T {
	t.Helper()
	c.write(m)
	typ, b := c.read(t)
	var r T
	if typ != want {
		t.Fatalf("Typ %d, erwartet %d", typ, want)
	}
	if err := Unmarshal(b, &r); err != nil {
		t.Fatal(err)
	}
	return r
}

// API 1.15: Fähigkeiten und Pairing-Token des Sendspin-Clients für Home Assistant (esphome/sendspin.py).
func TestCapabilitiesAndPairingToken(t *testing.T) {
	_, _, addr := startServer(t, testPSK, nil)
	c, err := dialTest(t, addr, testPSK)
	if err != nil {
		t.Fatal(err)
	}
	h := ask[HelloResponse](t, c, &HelloRequest{APIVersionMajor: 1, APIVersionMinor: 15}, 2)
	if h.APIVersionMajor != 1 || h.APIVersionMinor < 15 {
		t.Fatalf("API %d.%d", h.APIVersionMajor, h.APIVersionMinor)
	}
	// Gerät ohne Sendspin: Fähigkeiten aus der Geräteinfo, Token abgelehnt
	if r := ask[DeviceCapabilitiesResponse](t, c, &DeviceCapabilitiesRequest{}, 150); r.Sendspin.FeatureFlags != 0 {
		t.Fatalf("%+v", r)
	}
	if r := ask[SendspinPairingTokenResponse](t, c, &SendspinPairingTokenRequest{}, 160); r.Status != SendspinTokenDisabled || r.Token != "" {
		t.Fatalf("%+v", r)
	}

	s, err := NewServer("testlautsprecher", "020000000001", testPSK, &sendspinDevice{})
	if err != nil {
		t.Fatal(err)
	}
	addr2 := serve(t, s)
	c2, err := dialTest(t, addr2, testPSK)
	if err != nil {
		t.Fatal(err)
	}
	r := ask[DeviceCapabilitiesResponse](t, c2, &DeviceCapabilitiesRequest{}, 150)
	if r.Sendspin.FeatureFlags != SendspinFeaturePairingToken || r.Sendspin.ClientID != "abc" ||
		r.VoiceAssistant.FeatureFlags != VoiceFeatureVoiceAssistant {
		t.Fatalf("%+v", r)
	}
	if tok := ask[SendspinPairingTokenResponse](t, c2, &SendspinPairingTokenRequest{}, 160); tok.Status != SendspinTokenOK || tok.Token != "geheim" {
		t.Fatalf("%+v", tok)
	}
}
