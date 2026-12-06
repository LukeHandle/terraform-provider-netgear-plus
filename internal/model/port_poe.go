package model

// PortConfig holds per-port switching configuration managed over HTTP/CGI.
type PortConfig struct {
	Port        int
	Name        string
	Enabled     bool
	SpeedCode   int
	FlowControl bool
	IngressRate string
	EgressRate  string
}

// PoEPortConfig holds per-port PoE configuration.
type PoEPortConfig struct {
	Port           int
	Enabled        bool
	Priority       string // low, high, critical
	PowerMode      string // 802.3af, legacy, pre-802.3at, 802.3at
	PowerLimitType string // none, class, user
	PowerLimit     float64
	DetectionType  string // legacy, ieee802, 4pt_8023af_legacy
}
