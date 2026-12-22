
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
	ID               string   `pb:"1"`
	WakeWord         string   `pb:"2"`
	TrainedLanguages []string `pb:"3"`
	ModelType        string   `pb:"4"`
	ModelSize        uint32   `pb:"5"`
	ModelHash        string   `pb:"6"`
	URL              string   `pb:"7"`
func (SubscribeHomeAssistantStateResponse) ID() uint16   { return 39 }
func (HomeAssistantStateResponse) ID() uint16            { return 40 }
	40: func() Message { return &HomeAssistantStateResponse{} },
