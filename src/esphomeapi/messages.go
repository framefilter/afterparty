package esphomeapi

// Nachrichten der ESPHome-API, soweit der Lautsprecher sie braucht. Nummern und Felder wie in ESPHomes api.proto
// (MIT-Lizenz); Namen der Go-Felder folgen den Feldnamen dort.

// Message: eine Nachricht mit ihrer Typnummer im Protokoll.
type Message interface{ ID() uint16 }

type HelloRequest struct {
	ClientInfo      string `pb:"1"`
	APIVersionMajor uint32 `pb:"2"`
	APIVersionMinor uint32 `pb:"3"`
}
type HelloResponse struct {
	APIVersionMajor uint32 `pb:"1"`
	APIVersionMinor uint32 `pb:"2"`
	ServerInfo      string `pb:"3"`
	Name            string `pb:"4"`
}
type AuthenticationRequest struct {
	Password string `pb:"1"`
}
type AuthenticationResponse struct {
	InvalidPassword bool `pb:"1"`
}
type DisconnectRequest struct{}
type DisconnectResponse struct{}
type PingRequest struct{}
type PingResponse struct{}
type DeviceInfoRequest struct{}
type DeviceInfoResponse struct {
	Name                       string `pb:"2"`
	MACAddress                 string `pb:"3"`
	ESPHomeVersion             string `pb:"4"`
	CompilationTime            string `pb:"5"`
	Model                      string `pb:"6"`
	ProjectName                string `pb:"8"`
	ProjectVersion             string `pb:"9"`
	WebserverPort              uint32 `pb:"10"`
	Manufacturer               string `pb:"12"`
	FriendlyName               string `pb:"13"`
	SuggestedArea              string `pb:"16"`
	VoiceAssistantFeatureFlags uint32 `pb:"17"`
	APIEncryptionSupported     bool   `pb:"19"`
	APIEncryptionProvisionable bool   `pb:"26"` // ohne Schlüssel: koppelbar über den Null-Schlüssel
}
type ListEntitiesRequest struct{}
type ListEntitiesDoneResponse struct{}
type SubscribeStatesRequest struct{}
type SubscribeLogsRequest struct {
	Level      uint32 `pb:"1"`
	DumpConfig bool   `pb:"2"`
}

// SubscribeLogsResponse: one line of the device's log.
type SubscribeLogsResponse struct {
	Level   uint32 `pb:"1"`
	Message string `pb:"3"`
}
type SubscribeHomeassistantServicesRequest struct{}
type SubscribeHomeAssistantStatesRequest struct{}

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
type GetTimeRequest struct{}
type GetTimeResponse struct {
	EpochSeconds uint32 `pb:"1,fixed"`
}

// Kategorie einer Entität
const (
	CategoryNone       = 0
	CategoryConfig     = 1
	CategoryDiagnostic = 2
)

type ListEntitiesBinarySensorResponse struct {
	ObjectID          string `pb:"1"`
	Key               uint32 `pb:"2,fixed"`
	Name              string `pb:"3"`
	DeviceClass       string `pb:"5"`
	DisabledByDefault bool   `pb:"7"`
	Icon              string `pb:"8"`
	EntityCategory    uint32 `pb:"9"`
}
type BinarySensorStateResponse struct {
	Key          uint32 `pb:"1,fixed"`
	State        bool   `pb:"2"`
	MissingState bool   `pb:"3"`
}

// Farbmodi des Lichts
const (
	ColorModeOnOff      = 1
	ColorModeBrightness = 3
	ColorModeRGB        = 35
)

type ListEntitiesLightResponse struct {
	ObjectID            string   `pb:"1"`
	Key                 uint32   `pb:"2,fixed"`
	Name                string   `pb:"3"`
	SupportedColorModes []uint32 `pb:"12,packed"`
	Effects             []string `pb:"11"`
	DisabledByDefault   bool     `pb:"13"`
	Icon                string   `pb:"14"`
	EntityCategory      uint32   `pb:"15"`
}
type LightStateResponse struct {
	Key             uint32  `pb:"1,fixed"`
	State           bool    `pb:"2"`
	Brightness      float32 `pb:"3"`
	ColorMode       uint32  `pb:"11"`
	ColorBrightness float32 `pb:"10"`
	Red             float32 `pb:"4"`
	Green           float32 `pb:"5"`
	Blue            float32 `pb:"6"`
	Effect          string  `pb:"9"`
}
type LightCommandRequest struct {
	Key                uint32  `pb:"1,fixed"`
	HasState           bool    `pb:"2"`
	State              bool    `pb:"3"`
	HasBrightness      bool    `pb:"4"`
	Brightness         float32 `pb:"5"`
	HasColorMode       bool    `pb:"22"`
	ColorMode          uint32  `pb:"23"`
	HasColorBrightness bool    `pb:"20"`
	ColorBrightness    float32 `pb:"21"`
	HasRGB             bool    `pb:"6"`
	Red                float32 `pb:"7"`
	Green              float32 `pb:"8"`
	Blue               float32 `pb:"9"`
	HasTransition      bool    `pb:"14"`
	TransitionLength   uint32  `pb:"15"`
	HasFlash           bool    `pb:"16"`
	FlashLength        uint32  `pb:"17"`
	HasEffect          bool    `pb:"18"`
	Effect             string  `pb:"19"`
}

// Messart eines Sensors
const (
	StateClassNone        = 0
	StateClassMeasurement = 1
)

type ListEntitiesSensorResponse struct {
	ObjectID          string `pb:"1"`
	Key               uint32 `pb:"2,fixed"`
	Name              string `pb:"3"`
	Icon              string `pb:"5"`
	UnitOfMeasurement string `pb:"6"`
	AccuracyDecimals  int32  `pb:"7"`
	DeviceClass       string `pb:"9"`
	StateClass        uint32 `pb:"10"`
	DisabledByDefault bool   `pb:"12"`
	EntityCategory    uint32 `pb:"13"`
}
type SensorStateResponse struct {
	Key          uint32  `pb:"1,fixed"`
	State        float32 `pb:"2"`
	MissingState bool    `pb:"3"`
}
type ListEntitiesSwitchResponse struct {
	ObjectID          string `pb:"1"`
	Key               uint32 `pb:"2,fixed"`
	Name              string `pb:"3"`
	Icon              string `pb:"5"`
	AssumedState      bool   `pb:"6"`
	DisabledByDefault bool   `pb:"7"`
	EntityCategory    uint32 `pb:"8"`
	DeviceClass       string `pb:"9"`
}
type SwitchStateResponse struct {
	Key   uint32 `pb:"1,fixed"`
	State bool   `pb:"2"`
}
type SwitchCommandRequest struct {
	Key   uint32 `pb:"1,fixed"`
	State bool   `pb:"2"`
}
type ListEntitiesTextSensorResponse struct {
	ObjectID          string `pb:"1"`
	Key               uint32 `pb:"2,fixed"`
	Name              string `pb:"3"`
	Icon              string `pb:"5"`
	DisabledByDefault bool   `pb:"6"`
	EntityCategory    uint32 `pb:"7"`
	DeviceClass       string `pb:"8"`
}
type TextSensorStateResponse struct {
	Key          uint32 `pb:"1,fixed"`
	State        string `pb:"2"`
	MissingState bool   `pb:"3"`
}

// Darstellung einer Zahl
const (
	NumberModeAuto   = 0
	NumberModeBox    = 1
	NumberModeSlider = 2
)

type ListEntitiesNumberResponse struct {
	ObjectID          string  `pb:"1"`
	Key               uint32  `pb:"2,fixed"`
	Name              string  `pb:"3"`
	Icon              string  `pb:"5"`
	MinValue          float32 `pb:"6"`
	MaxValue          float32 `pb:"7"`
	Step              float32 `pb:"8"`
	DisabledByDefault bool    `pb:"9"`
	EntityCategory    uint32  `pb:"10"`
	UnitOfMeasurement string  `pb:"11"`
	Mode              uint32  `pb:"12"`
	DeviceClass       string  `pb:"13"`
}
type NumberStateResponse struct {
	Key          uint32  `pb:"1,fixed"`
	State        float32 `pb:"2"`
	MissingState bool    `pb:"3"`
}
type NumberCommandRequest struct {
	Key   uint32  `pb:"1,fixed"`
	State float32 `pb:"2"`
}
type ListEntitiesSelectResponse struct {
	ObjectID          string   `pb:"1"`
	Key               uint32   `pb:"2,fixed"`
	Name              string   `pb:"3"`
	Icon              string   `pb:"5"`
	Options           []string `pb:"6"`
	DisabledByDefault bool     `pb:"7"`
	EntityCategory    uint32   `pb:"8"`
}
type SelectStateResponse struct {
	Key          uint32 `pb:"1,fixed"`
	State        string `pb:"2"`
	MissingState bool   `pb:"3"`
}
type SelectCommandRequest struct {
	Key   uint32 `pb:"1,fixed"`
	State string `pb:"2"`
}

// Ereignis (Tastendruck): nur vom Gerät, ohne Zustand.
type ListEntitiesEventResponse struct {
	ObjectID          string   `pb:"1"`
	Key               uint32   `pb:"2,fixed"`
	Name              string   `pb:"3"`
	Icon              string   `pb:"5"`
	DisabledByDefault bool     `pb:"6"`
	EntityCategory    uint32   `pb:"7"`
	DeviceClass       string   `pb:"8"`
	EventTypes        []string `pb:"9"`
}
type EventResponse struct {
	Key       uint32 `pb:"1,fixed"`
	EventType string `pb:"2"`
}
type ListEntitiesButtonResponse struct {
	ObjectID          string `pb:"1"`
	Key               uint32 `pb:"2,fixed"`
	Name              string `pb:"3"`
	Icon              string `pb:"5"`
	DisabledByDefault bool   `pb:"6"`
	EntityCategory    uint32 `pb:"7"`
	DeviceClass       string `pb:"8"`
}
type ButtonCommandRequest struct {
	Key uint32 `pb:"1,fixed"`
}

// Update-Entität (Firmware): Home Assistant zeigt Versionen und Text, Install und Prüfen kommen als Befehl
type ListEntitiesUpdateResponse struct {
	ObjectID          string `pb:"1"`
	Key               uint32 `pb:"2,fixed"`
	Name              string `pb:"3"`
	Icon              string `pb:"5"`
	DisabledByDefault bool   `pb:"6"`
	EntityCategory    uint32 `pb:"7"`
	DeviceClass       string `pb:"8"`
}
type UpdateStateResponse struct {
	Key            uint32  `pb:"1,fixed"`
	MissingState   bool    `pb:"2"`
	InProgress     bool    `pb:"3"`
	HasProgress    bool    `pb:"4"`
	Progress       float32 `pb:"5"`
	CurrentVersion string  `pb:"6"`
	LatestVersion  string  `pb:"7"`
	Title          string  `pb:"8"`
	ReleaseSummary string  `pb:"9"`
	ReleaseURL     string  `pb:"10"`
}
type UpdateCommandRequest struct {
	Key     uint32 `pb:"1,fixed"`
	Command uint32 `pb:"2"`
}

// Befehle der Update-Entität
const (
	UpdateCommandNone    = 0
	UpdateCommandInstall = 1
	UpdateCommandCheck   = 2
)

// Zustände und Befehle des Medienspielers
const (
	MediaStateIdle    = 1
	MediaStatePlaying = 2
	MediaStatePaused  = 3

	MediaCommandPlay       = 0
	MediaCommandPause      = 1
	MediaCommandStop       = 2
	MediaCommandMute       = 3
	MediaCommandUnmute     = 4
	MediaCommandToggle     = 5
	MediaCommandVolumeUp   = 6
	MediaCommandVolumeDown = 7
	MediaCommandTurnOn     = 12
	MediaCommandTurnOff    = 13

	FormatPurposeDefault      = 0
	FormatPurposeAnnouncement = 1
)

// Fähigkeiten des Medienspielers (feature_flags, wie MediaPlayerEntityFeature in Home Assistant)
const (
	MediaFeaturePause      = 1 << 0
	MediaFeatureVolumeSet  = 1 << 2
	MediaFeatureVolumeMute = 1 << 3
	MediaFeatureTurnOn     = 1 << 7
	MediaFeatureTurnOff    = 1 << 8
	MediaFeaturePlayMedia  = 1 << 9
	MediaFeatureVolumeStep = 1 << 10
	MediaFeatureStop       = 1 << 12
	MediaFeaturePlay       = 1 << 14
	MediaFeatureBrowse     = 1 << 17
	MediaFeatureAnnounce   = 1 << 20
)

type MediaPlayerSupportedFormat struct {
	Format      string `pb:"1"`
	SampleRate  uint32 `pb:"2"`
	NumChannels uint32 `pb:"3"`
	Purpose     uint32 `pb:"4"`
	SampleBytes uint32 `pb:"5"`
}
type ListEntitiesMediaPlayerResponse struct {
	ObjectID          string                       `pb:"1"`
	Key               uint32                       `pb:"2,fixed"`
	Name              string                       `pb:"3"`
	Icon              string                       `pb:"5"`
	DisabledByDefault bool                         `pb:"6"`
	EntityCategory    uint32                       `pb:"7"`
	SupportsPause     bool                         `pb:"8"`
	SupportedFormats  []MediaPlayerSupportedFormat `pb:"9"`
	FeatureFlags      uint32                       `pb:"11"`
}
type MediaPlayerStateResponse struct {
	Key    uint32  `pb:"1,fixed"`
	State  uint32  `pb:"2"`
	Volume float32 `pb:"3"`
	Muted  bool    `pb:"4"`
}
type MediaPlayerCommandRequest struct {
	Key             uint32  `pb:"1,fixed"`
	HasCommand      bool    `pb:"2"`
	Command         uint32  `pb:"3"`
	HasVolume       bool    `pb:"4"`
	Volume          float32 `pb:"5"`
	HasMediaURL     bool    `pb:"6"`
	MediaURL        string  `pb:"7"`
	HasAnnouncement bool    `pb:"8"`
	Announcement    bool    `pb:"9"`
}

// Sprachassistent: Fähigkeiten (voice_assistant_feature_flags), Abo-Flags, Anfrage-Flags, Ereignisse
const (
	VoiceFeatureVoiceAssistant    = 1 << 0
	VoiceFeatureSpeaker           = 1 << 1
	VoiceFeatureAPIAudio          = 1 << 2
	VoiceFeatureTimers            = 1 << 3
	VoiceFeatureAnnounce          = 1 << 4
	VoiceFeatureStartConversation = 1 << 5

	VoiceSubscribeAPIAudio = 1

	VoiceRequestUseVAD      = 1
	VoiceRequestUseWakeWord = 2

	VoiceEventError          = 0
	VoiceEventRunStart       = 1
	VoiceEventRunEnd         = 2
	VoiceEventSTTStart       = 3
	VoiceEventSTTEnd         = 4
	VoiceEventIntentStart    = 5
	VoiceEventIntentEnd      = 6
	VoiceEventTTSStart       = 7
	VoiceEventTTSEnd         = 8
	VoiceEventSTTVADStart    = 11
	VoiceEventSTTVADEnd      = 12
	VoiceEventIntentProgress = 100

	TimerStarted   = 0
	TimerUpdated   = 1
	TimerCancelled = 2
	TimerFinished  = 3
)

type SubscribeVoiceAssistantRequest struct {
	Subscribe bool   `pb:"1"`
	Flags     uint32 `pb:"2"`
}
type VoiceAssistantAudioSettings struct {
	NoiseSuppressionLevel uint32  `pb:"1"`
	AutoGain              uint32  `pb:"2"`
	VolumeMultiplier      float32 `pb:"3"`
}
type VoiceAssistantRequest struct {
	Start          bool                         `pb:"1"`
	ConversationID string                       `pb:"2"`
	Flags          uint32                       `pb:"3"`
	AudioSettings  *VoiceAssistantAudioSettings `pb:"4"`
	WakeWordPhrase string                       `pb:"5"`
}
type VoiceAssistantResponse struct {
	Port  uint32 `pb:"1"`
	Error bool   `pb:"2"`
}
type VoiceAssistantEventData struct {
	Name  string `pb:"1"`
	Value string `pb:"2"`
}
type VoiceAssistantEventResponse struct {
	EventType uint32                    `pb:"1"`
	Data      []VoiceAssistantEventData `pb:"2"`
}
type VoiceAssistantAudio struct {
	Data []byte `pb:"1"`
	End  bool   `pb:"2"`
}
type VoiceAssistantTimerEventResponse struct {
	EventType    uint32 `pb:"1"`
	TimerID      string `pb:"2"`
	Name         string `pb:"3"`
	TotalSeconds uint32 `pb:"4"`
	SecondsLeft  uint32 `pb:"5"`
	IsActive     bool   `pb:"6"`
}
type VoiceAssistantAnnounceRequest struct {
	MediaID            string `pb:"1"`
	Text               string `pb:"2"`
	PreannounceMediaID string `pb:"3"`
	StartConversation  bool   `pb:"4"`
}
type VoiceAssistantAnnounceFinished struct {
	Success bool `pb:"1"`
}
type VoiceAssistantWakeWord struct {
	ID               string   `pb:"1"`
	WakeWord         string   `pb:"2"`
	TrainedLanguages []string `pb:"3"`
}
type VoiceAssistantExternalWakeWord struct {
	ID               string   `pb:"1"`
	WakeWord         string   `pb:"2"`
	TrainedLanguages []string `pb:"3"`
	ModelType        string   `pb:"4"`
	ModelSize        uint32   `pb:"5"`
	ModelHash        string   `pb:"6"`
	URL              string   `pb:"7"`
}
type VoiceAssistantConfigurationRequest struct {
	ExternalWakeWords []VoiceAssistantExternalWakeWord `pb:"1"`
}
type VoiceAssistantConfigurationResponse struct {
	AvailableWakeWords []VoiceAssistantWakeWord `pb:"1"`
	ActiveWakeWords    []string                 `pb:"2"`
	MaxActiveWakeWords uint32                   `pb:"3"`
}
type VoiceAssistantSetConfiguration struct {
	ActiveWakeWords []string `pb:"1"`
}

func (HelloRequest) ID() uint16                          { return 1 }
func (HelloResponse) ID() uint16                         { return 2 }
func (AuthenticationRequest) ID() uint16                 { return 3 }
func (AuthenticationResponse) ID() uint16                { return 4 }
func (DisconnectRequest) ID() uint16                     { return 5 }
func (DisconnectResponse) ID() uint16                    { return 6 }
func (PingRequest) ID() uint16                           { return 7 }
func (PingResponse) ID() uint16                          { return 8 }
func (DeviceInfoRequest) ID() uint16                     { return 9 }
func (DeviceInfoResponse) ID() uint16                    { return 10 }
func (ListEntitiesRequest) ID() uint16                   { return 11 }
func (ListEntitiesBinarySensorResponse) ID() uint16      { return 12 }
func (ListEntitiesLightResponse) ID() uint16             { return 15 }
func (ListEntitiesSensorResponse) ID() uint16            { return 16 }
func (ListEntitiesSwitchResponse) ID() uint16            { return 17 }
func (ListEntitiesTextSensorResponse) ID() uint16        { return 18 }
func (ListEntitiesDoneResponse) ID() uint16              { return 19 }
func (SubscribeStatesRequest) ID() uint16                { return 20 }
func (BinarySensorStateResponse) ID() uint16             { return 21 }
func (LightStateResponse) ID() uint16                    { return 24 }
func (SensorStateResponse) ID() uint16                   { return 25 }
func (SwitchStateResponse) ID() uint16                   { return 26 }
func (TextSensorStateResponse) ID() uint16               { return 27 }
func (SubscribeLogsRequest) ID() uint16                  { return 28 }
func (SubscribeLogsResponse) ID() uint16                 { return 29 }
func (LightCommandRequest) ID() uint16                   { return 32 }
func (SwitchCommandRequest) ID() uint16                  { return 33 }
func (SubscribeHomeassistantServicesRequest) ID() uint16 { return 34 }
func (GetTimeRequest) ID() uint16                        { return 36 }
func (GetTimeResponse) ID() uint16                       { return 37 }
func (SubscribeHomeAssistantStatesRequest) ID() uint16   { return 38 }
func (SubscribeHomeAssistantStateResponse) ID() uint16   { return 39 }
func (HomeAssistantStateResponse) ID() uint16            { return 40 }
func (ListEntitiesNumberResponse) ID() uint16            { return 49 }
func (NumberStateResponse) ID() uint16                   { return 50 }
func (NumberCommandRequest) ID() uint16                  { return 51 }
func (ListEntitiesSelectResponse) ID() uint16            { return 52 }
func (SelectStateResponse) ID() uint16                   { return 53 }
func (SelectCommandRequest) ID() uint16                  { return 54 }
func (ListEntitiesButtonResponse) ID() uint16            { return 61 }
func (ButtonCommandRequest) ID() uint16                  { return 62 }
func (ListEntitiesMediaPlayerResponse) ID() uint16       { return 63 }
func (MediaPlayerStateResponse) ID() uint16              { return 64 }
func (MediaPlayerCommandRequest) ID() uint16             { return 65 }
func (SubscribeVoiceAssistantRequest) ID() uint16        { return 89 }
func (VoiceAssistantRequest) ID() uint16                 { return 90 }
func (VoiceAssistantResponse) ID() uint16                { return 91 }
func (VoiceAssistantEventResponse) ID() uint16           { return 92 }
func (VoiceAssistantAudio) ID() uint16                   { return 106 }
func (ListEntitiesEventResponse) ID() uint16             { return 107 }
func (EventResponse) ID() uint16                         { return 108 }
func (ListEntitiesUpdateResponse) ID() uint16            { return 116 }
func (UpdateStateResponse) ID() uint16                   { return 117 }
func (UpdateCommandRequest) ID() uint16                  { return 118 }
func (VoiceAssistantTimerEventResponse) ID() uint16      { return 115 }
func (VoiceAssistantAnnounceRequest) ID() uint16         { return 119 }
func (VoiceAssistantAnnounceFinished) ID() uint16        { return 120 }
func (VoiceAssistantConfigurationRequest) ID() uint16    { return 121 }
func (VoiceAssistantConfigurationResponse) ID() uint16   { return 122 }
func (VoiceAssistantSetConfiguration) ID() uint16        { return 123 }
func (DeviceCapabilitiesRequest) ID() uint16             { return 149 }
func (DeviceCapabilitiesResponse) ID() uint16            { return 150 }
func (NoiseEncryptionSetKeyRequest) ID() uint16          { return 124 }
func (NoiseEncryptionSetKeyResponse) ID() uint16         { return 125 }
func (SendspinPairingTokenRequest) ID() uint16           { return 159 }
func (SendspinPairingTokenResponse) ID() uint16          { return 160 }

// Fähigkeiten (API 1.15): Home Assistant fragt sie nach dem Verbinden ab. Die Sprachfunktionen stehen zusätzlich
// weiter in der Geräteinfo (Feld 17), aus der Home Assistant 2026.12 sie liest.
type DeviceCapabilitiesRequest struct{}
type VoiceAssistantCapabilities struct {
	FeatureFlags uint32 `pb:"1"`
}
type SendspinCapabilities struct {
	FeatureFlags uint32 `pb:"1"`
	ClientID     string `pb:"2"` // leer, bis der Sendspin-Client einmal lief; Home Assistant fragt dann später erneut
}
type DeviceCapabilitiesResponse struct {
	VoiceAssistant VoiceAssistantCapabilities `pb:"2"`
	Sendspin       SendspinCapabilities       `pb:"6"`
}

// SendspinFeaturePairingToken: das Gerät gibt den Pairing-Token seines Sendspin-Clients aus (SendspinPairingToken…)
const SendspinFeaturePairingToken = 1 << 0

// Pairing-Token des Sendspin-Clients: Home Assistant reicht ihn an den Sendspin-Server (Music Assistant) weiter, der
// damit ohne Bestätigung koppelt. Ein dauerhaftes Geheimnis: nie protokollieren.
// NoiseEncryptionSetKeyRequest: Home Assistant gibt dem Gerät seinen Schlüssel (Base64 von 32 Byte; leer: zurücknehmen).
type NoiseEncryptionSetKeyRequest struct {
	Key []byte `pb:"1"`
}
type NoiseEncryptionSetKeyResponse struct {
	Success bool `pb:"1"`
}

type SendspinPairingTokenRequest struct{}
type SendspinPairingTokenResponse struct {
	Status uint32 `pb:"1"` // SendspinToken…
	Token  string `pb:"2"`
}

const (
	SendspinTokenNotReady           = 0 // Client läuft (noch) nicht
	SendspinTokenOK                 = 1
	SendspinTokenEncryptionRequired = 2 // Verbindung ohne Schlüssel (hier nie: vor dem Koppeln gibt es keine Antwort)
	SendspinTokenDisabled           = 3 // kein Sendspin-Client, der koppelt
	SendspinTokenFailed             = 4
)

// incoming: Nachrichten, die vom Client kommen dürfen (andere werden übersprungen).
var incoming = map[uint16]func() Message{
	1: func() Message { return &HelloRequest{} }, 3: func() Message { return &AuthenticationRequest{} },
	5: func() Message { return &DisconnectRequest{} }, 6: func() Message { return &DisconnectResponse{} },
	7: func() Message { return &PingRequest{} }, 8: func() Message { return &PingResponse{} },
	9: func() Message { return &DeviceInfoRequest{} }, 11: func() Message { return &ListEntitiesRequest{} },
	20: func() Message { return &SubscribeStatesRequest{} }, 28: func() Message { return &SubscribeLogsRequest{} },
	32: func() Message { return &LightCommandRequest{} }, 33: func() Message { return &SwitchCommandRequest{} },
	34: func() Message { return &SubscribeHomeassistantServicesRequest{} },
	37: func() Message { return &GetTimeResponse{} },
	38: func() Message { return &SubscribeHomeAssistantStatesRequest{} },
	40: func() Message { return &HomeAssistantStateResponse{} },
	51: func() Message { return &NumberCommandRequest{} }, 54: func() Message { return &SelectCommandRequest{} },
	62: func() Message { return &ButtonCommandRequest{} }, 65: func() Message { return &MediaPlayerCommandRequest{} },
	89:  func() Message { return &SubscribeVoiceAssistantRequest{} },
	91:  func() Message { return &VoiceAssistantResponse{} },
	92:  func() Message { return &VoiceAssistantEventResponse{} },
	106: func() Message { return &VoiceAssistantAudio{} },
	115: func() Message { return &VoiceAssistantTimerEventResponse{} },
	118: func() Message { return &UpdateCommandRequest{} },
	119: func() Message { return &VoiceAssistantAnnounceRequest{} },
	121: func() Message { return &VoiceAssistantConfigurationRequest{} },
	123: func() Message { return &VoiceAssistantSetConfiguration{} },
	124: func() Message { return &NoiseEncryptionSetKeyRequest{} },
	149: func() Message { return &DeviceCapabilitiesRequest{} },
	159: func() Message { return &SendspinPairingTokenRequest{} },
}
