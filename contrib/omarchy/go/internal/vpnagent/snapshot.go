package vpnagent

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"omarchy/internal/agentkit"
)

func clean(s string, n int) string { return agentkit.Clean(s, n) }

// Loc is one place the VPN can connect to. Code is what the model sees (L1, L2…): it never sees or writes a host or a uuid.
type Loc struct {
	Code     string `json:"code"`
	ID       string `json:"id"`
	Provider string `json:"provider"` // surfshark | proton
	Country  string `json:"country"`
	City     string `json:"city"`
	Region   string `json:"region"`
	Load     int    `json:"load"` // percent, -1 when unknown
	Current  bool   `json:"current"`
	Last     bool   `json:"last"`
}

func (l Loc) Name() string {
	n := l.Country
	if l.City != "" && l.City != l.Country {
		n = l.City + ", " + l.Country
	}
	return clean(n, 60)
}

type App struct {
	Installed bool `json:"installed"`
	Running   bool `json:"running"`
}

type Snapshot struct {
	Connected      bool           `json:"connected"`
	Provider       string         `json:"provider"`
	CurID          string         `json:"currentId"`
	CurName        string         `json:"currentName"` // profile name when it is not one of the listed locations
	IPCountry      string         `json:"ipCountry"`
	IPOrg          string         `json:"ipOrg"`
	HasIPv4        bool           `json:"hasIpv4"`
	IPv6Leak       bool           `json:"ipv6Leak"`
	Apps           map[string]App `json:"apps"`
	SurfsharkReady bool           `json:"surfsharkReady"`
	KeyVerified    bool           `json:"keyVerified"`
	Locs           []Loc          `json:"locations"`
	Now            time.Time      `json:"-"`
}

var (
	idRe   = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{1,80}$`)
	codeRe = regexp.MustCompile(`^L(\d{1,3})$`)
)

type rawLoc struct {
	ID       string `json:"id"`
	Country  string `json:"country"`
	City     string `json:"city"`
	Region   string `json:"region"`
	Load     *int   `json:"load"`
	Provider string `json:"provider"`
}

type rawStatus struct {
	Connected bool `json:"connected"`
	Current   *struct {
		Provider string  `json:"provider"`
		Name     string  `json:"name"`
		Location *rawLoc `json:"location"`
	} `json:"current"`
	IP struct {
		V4 *struct {
			Country string `json:"country"`
			Org     string `json:"organization"`
			IP      string `json:"ip"`
		} `json:"ipv4"`
	} `json:"ip"`
	IPv6Leak bool `json:"ipv6Leak"`
	Last     struct {
		ID       string `json:"id"`
		Provider string `json:"provider"`
	} `json:"last"`
	Setup struct {
		SurfsharkKey *struct {
			Verified bool `json:"verified"`
		} `json:"surfsharkKey"`
	} `json:"setup"`
	Apps map[string]App `json:"apps"`
}

type rawLocations struct {
	Surfshark      []rawLoc `json:"surfshark"`
	Proton         []rawLoc `json:"proton"`
	SurfsharkReady bool     `json:"surfsharkReady"`
}

func remarshal(in any, out any) error {
	b, err := json.Marshal(in)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, out)
}

// Take reads the live state. Codes are assigned in a fixed order (Proton profiles, then Surfshark by country and city)
// so the same machine state gives the same codes.
func (e Env) Take() (Snapshot, error) {
	if e.Status == nil || e.Locations == nil {
		return Snapshot{}, errors.New("no VPN backend")
	}
	var st rawStatus
	var lc rawLocations
	if err := remarshal(e.Status(), &st); err != nil {
		return Snapshot{}, fmt.Errorf("could not read the VPN state: %w", err)
	}
	if err := remarshal(e.Locations(), &lc); err != nil {
		return Snapshot{}, fmt.Errorf("could not read the locations: %w", err)
	}
	s := Snapshot{Connected: st.Connected, IPv6Leak: st.IPv6Leak, Apps: st.Apps, SurfsharkReady: lc.SurfsharkReady, Now: e.Now()}
	if s.Apps == nil {
		s.Apps = map[string]App{}
	}
	if st.Setup.SurfsharkKey != nil {
		s.KeyVerified = st.Setup.SurfsharkKey.Verified
	}
	if st.IP.V4 != nil {
		s.HasIPv4 = st.IP.V4.IP != ""
		s.IPCountry, s.IPOrg = clean(st.IP.V4.Country, 40), clean(st.IP.V4.Org, 60)
	}
	if st.Connected && st.Current != nil {
		s.Provider = st.Current.Provider
		s.CurName = clean(st.Current.Name, 60)
		if st.Current.Location != nil {
			s.CurID = st.Current.Location.ID
		}
	}
	add := func(r rawLoc, prov string) {
		if !idRe.MatchString(r.ID) {
			return // a hostile name or an odd id never becomes a code
		}
		l := Loc{ID: r.ID, Provider: prov, Country: clean(r.Country, 40), City: clean(r.City, 40), Region: clean(r.Region, 40), Load: -1}
		if r.Load != nil && *r.Load >= 0 && *r.Load <= 100 {
			l.Load = *r.Load
		}
		l.Current = s.Connected && r.ID == s.CurID
		l.Last = r.ID == st.Last.ID && prov == st.Last.Provider
		s.Locs = append(s.Locs, l)
	}
	for _, r := range lc.Proton {
		add(r, "proton")
	}
	ss := append([]rawLoc(nil), lc.Surfshark...)
	sort.SliceStable(ss, func(i, j int) bool {
		if ss[i].Country != ss[j].Country {
			return ss[i].Country < ss[j].Country
		}
		return ss[i].City < ss[j].City
	})
	for _, r := range ss {
		add(r, "surfshark")
	}
	if len(s.Locs) > 400 {
		s.Locs = s.Locs[:400]
	}
	for i := range s.Locs {
		s.Locs[i].Code = "L" + strconv.Itoa(i+1)
	}
	if s.Connected && s.Provider == "" {
		s.Provider = "other"
	}
	return s, nil
}

// ByCode finds a location by its code; ByID by provider and id (what a stored action carries).
func (s Snapshot) ByCode(code string) (Loc, bool) {
	m := codeRe.FindStringSubmatch(strings.ToUpper(strings.TrimSpace(code)))
	if m == nil {
		return Loc{}, false
	}
	i, _ := strconv.Atoi(m[1])
	if i < 1 || i > len(s.Locs) {
		return Loc{}, false
	}
	return s.Locs[i-1], true
}

func (s Snapshot) ByID(provider, id string) (Loc, bool) {
	for _, l := range s.Locs {
		if l.Provider == provider && l.ID == id {
			return l, true
		}
	}
	return Loc{}, false
}

func (s Snapshot) Current() (Loc, bool) {
	if !s.Connected {
		return Loc{}, false
	}
	for _, l := range s.Locs {
		if l.Current {
			return l, true
		}
	}
	return Loc{}, false
}

func (s Snapshot) LastLoc() (Loc, bool) {
	for _, l := range s.Locs {
		if l.Last {
			return l, true
		}
	}
	return Loc{}, false
}

func yn(b bool, y, n string) string {
	if b {
		return y
	}
	return n
}

// Text is what the model reads (inside <datos>). No IP address, no key, no uuid or host: countries, cities, loads.
func (s Snapshot) Text() string {
	var b strings.Builder
	b.WriteString("VPN (Surfshark y Proton VPN por NetworkManager)\n")
	if s.Connected {
		if l, ok := s.Current(); ok {
			fmt.Fprintf(&b, "Estado: CONECTADO a %s %s (%s)", l.Code, l.Name(), l.Provider)
			if l.Load >= 0 {
				fmt.Fprintf(&b, ", carga del servidor %d %%", l.Load)
			}
			b.WriteString("\n")
		} else {
			fmt.Fprintf(&b, "Estado: CONECTADO por un perfil que no está en la lista (%s)\n", yn(s.CurName != "", s.CurName, s.Provider))
		}
	} else {
		b.WriteString("Estado: DESCONECTADO (el tráfico sale directo por tu proveedor de internet)\n")
	}
	if s.HasIPv4 {
		fmt.Fprintf(&b, "IP pública vista desde fuera: país %s, operador %s\n", yn(s.IPCountry != "", s.IPCountry, "?"), yn(s.IPOrg != "", s.IPOrg, "?"))
	} else {
		b.WriteString("IP pública: no se pudo comprobar\n")
	}
	if s.Connected {
		fmt.Fprintf(&b, "Fuga de IPv6: %s\n", yn(s.IPv6Leak, "SÍ (IPv6 sale por la red normal con la VPN activa)", "no"))
	}
	var apps []string
	for _, id := range []string{"surfshark", "proton"} {
		if a, ok := s.Apps[id]; ok {
			apps = append(apps, fmt.Sprintf("%s %s%s", id, yn(a.Installed, "instalada", "no instalada"), yn(a.Running, " y ABIERTA", "")))
		}
	}
	if len(apps) > 0 {
		b.WriteString("Apps oficiales: " + strings.Join(apps, "; ") + "\n")
	}
	fmt.Fprintf(&b, "Surfshark en este PC: %s\n", yn(s.SurfsharkReady && s.KeyVerified, "lista (par de claves registrado y verificado)", yn(s.SurfsharkReady, "par de claves creado pero SIN verificar", "sin configurar")))
	if l, ok := s.LastLoc(); ok {
		fmt.Fprintf(&b, "Última ubicación usada: %s %s (%s)\n", l.Code, l.Name(), l.Provider)
	}
	b.WriteString("UBICACIONES (código · proveedor · país · ciudad · carga del servidor):\n")
	for _, l := range s.Locs {
		fmt.Fprintf(&b, "%s %s · %s · %s", l.Code, l.Provider, l.Country, yn(l.City != "", l.City, "—"))
		if l.Load >= 0 {
			fmt.Fprintf(&b, " · %d%%", l.Load)
		}
		b.WriteString("\n")
	}
	return b.String()
}
