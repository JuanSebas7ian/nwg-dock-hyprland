// Package vpnagent is the agent of the VPN widget (Surfshark and Proton VPN through NetworkManager). It explains where
// the traffic goes, whether anything leaks and which location fits, and PROPOSES three things only: connect to a
// location, disconnect, and run the leak test. The model proposes, code decides: every one of them waits for a click,
// is checked again against the live state, and goes through the closed set of functions in Env. It never imports or
// deletes profiles, never touches keys, passwords or tokens, and starts no process of its own (the vpn package does).
package vpnagent

import (
	"time"

	"omarchy/internal/vpn"
)

// Env is everything the agent touches outside itself, so tests replace it. There is deliberately no generic «run a
// command»: each function below is the whole of what the agent can do to the machine.
type Env struct {
	// Status and Locations are read-only views (the same JSON the panel shows).
	Status    func() vpn.M
	Locations func() vpn.M
	// The three changes (only called from a click, after validation, within a daily budget).
	Connect  func(provider, id string) (vpn.M, error)
	Down     func()
	Leaktest func() (vpn.M, error)
	Now      func() time.Time
}

func RealEnv() Env {
	p := vpn.DefaultPaths()
	return Env{
		Status:    func() vpn.M { return p.Status(false) },
		Locations: func() vpn.M { return p.Locations(false) },
		Connect:   p.Connect,
		Down:      vpn.Down,
		Leaktest:  p.Leaktest,
		Now:       time.Now,
	}
}
