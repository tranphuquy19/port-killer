package main

// ProcessInfo is the cross-platform JSON shape returned by FindProcessesOnPort.
// Fields a given OS can't supply are left at their zero value (cwd/age can be
// empty on Windows without admin, etc.).
type ProcessInfo struct {
	PID        int    `json:"pid"`
	Port       int    `json:"port"`
	Protocol   string `json:"protocol"` // tcp, tcp6, udp, udp6
	Address    string `json:"address"`
	State      string `json:"state"` // LISTEN, ESTABLISHED, … (TCP only)
	Command    string `json:"command"`
	Cmdline    string `json:"cmdline"`
	Cwd        string `json:"cwd"`
	Exe        string `json:"exe"`
	User       string `json:"user"`
	UID        int    `json:"uid"`
	StartedAt  int64  `json:"startedAt"` // unix seconds
	AgeSeconds int64  `json:"ageSeconds"`
}
