
// SubscribeHomeAssistantStateResponse: das Gerät abonniert den Zustand einer Entität von Home Assistant (Antwort auf
// SubscribeHomeAssistantStatesRequest, eine je Entität); Home Assistant schickt ihn und jede Änderung als
// HomeAssistantStateResponse.
type SubscribeHomeAssistantStateResponse struct {
	EntityID  string `pb:"1"`
	Attribute string `pb:"2"`
	Once      bool   `pb:"3"`
}
type HomeAssistantStateResponse struct {
	EntityID  string `pb:"1"`
	State     string `pb:"2"`
	Attribute string `pb:"3"`
}
func (SubscribeHomeAssistantStateResponse) ID() uint16   { return 39 }
func (HomeAssistantStateResponse) ID() uint16            { return 40 }
	40: func() Message { return &HomeAssistantStateResponse{} },
