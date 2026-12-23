package vpnagent

import (
	"context"
	"errors"
	"testing"
	"time"

	"omarchy/internal/agentkit"
	"omarchy/internal/vpn"
)

var t0 = time.Date(2026, 12, 23, 18, 0, 0, 0, time.UTC)

func ss(id, cc, country, city string, load int) map[string]any {
	return map[string]any{"id": id, "cc": cc, "country": country, "city": city, "region": "The Americas", "load": load, "provider": "surfshark"}
}

type fx struct {
	t        *testing.T
	ag       *Agent
	now      time.Time
	status   vpn.M
	surf     []any
	proton   []any
	ready    bool
	connects []string
	downs    int
	leaks    int
	connErr  error
	leakErr  error
	replies  []string
	prompts  []string
	// what a successful connect does to the state
	onConnect func(provider, id string)
}

func (x *fx) disconnected() {
	x.status = vpn.M{"connected": false, "current": nil, "ipv6Leak": false,
		"ip":    map[string]any{"ipv4": map[string]any{"ip": "203.0.113.9", "country": "Colombia", "organization": "ISP Home"}},
		"last":  map[string]any{"id": "co-bog.prod.surfshark.com", "provider": "surfshark"},
		"setup": map[string]any{"surfsharkKey": map[string]any{"verified": true}},
		"apps":  map[string]any{"surfshark": map[string]any{"installed": true, "running": false}, "proton": map[string]any{"installed": true, "running": false}}}
}

func (x *fx) connectedTo(id, country, city string, load int) {
	x.disconnected()
	x.status["connected"] = true
	x.status["current"] = map[string]any{"provider": "surfshark", "name": "Surfshark " + city, "location": ss(id, "", country, city, load)}
	x.status["ip"] = map[string]any{"ipv4": map[string]any{"ip": "198.51.100.7", "country": country, "organization": "Datacamp"}}
}

func newFx(t *testing.T, replies ...string) *fx {
	x := &fx{t: t, now: t0, ready: true, replies: replies}
	x.surf = []any{
		ss("co-bog.prod.surfshark.com", "CO", "Colombia", "Bogota", 23),
		ss("br-sao.prod.surfshark.com", "BR", "Brazil", "Sao Paulo", 40),
		ss("us-nyc.prod.surfshark.com", "US", "United States", "New York", 85),
		ss("us-mia.prod.surfshark.com", "US", "United States", "Miami", 30),
		ss("us-lax.prod.surfshark.com", "US", "United States", "Los Angeles", 78),
	}
	x.proton = []any{map[string]any{"id": "11111111-2222-3333-4444-555555555555", "country": "Netherlands", "city": "Nl #12", "provider": "proton"}}
	x.disconnected()
	env := Env{
		Status: func() vpn.M { return x.status },
		Locations: func() vpn.M {
			return vpn.M{"surfshark": x.surf, "proton": x.proton, "surfsharkReady": x.ready}
		},
		Connect: func(p, id string) (vpn.M, error) {
			x.connects = append(x.connects, p+" "+id)
			if x.connErr != nil {
				return nil, x.connErr
			}
			if x.onConnect != nil {
				x.onConnect(p, id)
			}
			return vpn.M{"ok": true}, nil
		},
		Down:     func() { x.downs++ },
		Leaktest: func() (vpn.M, error) { x.leaks++; return vpn.M{"ok": true}, x.leakErr },
		Now:      func() time.Time { return x.now },
	}
	x.ag = &Agent{Env: env, Dir: t.TempDir(), Cfg: agentkit.WidgetCfg{MaxAsksPerDay: 50}}
	x.ag.Call = func(_ context.Context, msgs []agentkit.Message) (string, error) {
		x.prompts = append(x.prompts, msgs[len(msgs)-1].Content)
		if len(x.replies) == 0 {
			return "", errors.New("no scripted reply")
		}
		r := x.replies[0]
		x.replies = x.replies[1:]
		return r, nil
	}
	return x
}

func (x *fx) code(country, city string) string {
	s, err := x.ag.Env.Take()
	if err != nil {
		x.t.Fatal(err)
	}
	for _, l := range s.Locs {
		if l.Country == country && l.City == city {
			return l.Code
		}
	}
	x.t.Fatalf("no location %s %s", country, city)
	return ""
}

// setLoad changes the load of a listed Surfshark server (the state of a location is part of the list, not of the status).
func (x *fx) setLoad(id string, load int) {
	for i, v := range x.surf {
		m := v.(map[string]any)
		if m["id"] == id {
			m["load"] = load
			x.surf[i] = m
		}
	}
}
