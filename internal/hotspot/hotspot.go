package hotspot

// Status represents the current state of the Windows Mobile Hotspot.
type Status struct {
	Supported   bool   `json:"supported"`
	Success     bool   `json:"success"`
	IsOn        bool   `json:"is_on"`
	State       string `json:"state"`
	ProfileName string `json:"profile_name"`
	SSID        string `json:"ssid"`
	Passphrase  string `json:"passphrase"`
	Band        string `json:"band"`
	ClientCount int    `json:"client_count"`
	MaxClients  int    `json:"max_clients"`
	Error       string `json:"error,omitempty"`
}

// Config represents parameters to update the hotspot.
type Config struct {
	SSID     string `json:"ssid"`
	Password string `json:"password"`
}
