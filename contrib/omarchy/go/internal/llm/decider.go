package llm

import (
	"context"
	"encoding/json"
	"net/http"
	"os/exec"
	"strings"
	"time"
)

// DeciderURL is where `decider.service` (Strands Decider 2B, 4-bit) listens.
const DeciderURL = "http://127.0.0.1:8120"

// DeciderStatus is the router model shown in the Installed tab. It is a separate
// service (typed answers on /v1/systemone), not a chat model: agents never get it.
type DeciderStatus struct {
	Service  string `json:"service"` // systemd user state: active, inactive, failed, ...
	Up       bool   `json:"up"`      // /health answered
	Model    string `json:"model,omitempty"`
	Base     string `json:"base,omitempty"`
	Device   string `json:"device,omitempty"`
	Endpoint string `json:"endpoint"`
}

type deciderHealth struct {
	Model  string `json:"model"`
	Base   string `json:"base_model"`
	Device string `json:"device"`
}

// Decider reports the router service. It never starts it and never fails.
func Decider(ctx context.Context) DeciderStatus {
	st := DeciderStatus{Endpoint: DeciderURL + "/v1/systemone", Service: "unknown"}
	cctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	if out, err := exec.CommandContext(cctx, "systemctl", "--user", "is-active", "decider.service").Output(); err == nil || len(out) > 0 {
		st.Service = strings.TrimSpace(string(out))
	}
	req, err := http.NewRequestWithContext(cctx, http.MethodGet, DeciderURL+"/health", nil)
	if err != nil {
		return st
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return st
	}
	defer resp.Body.Close()
	var h deciderHealth
	if resp.StatusCode == http.StatusOK && json.NewDecoder(resp.Body).Decode(&h) == nil {
		st.Up, st.Model, st.Base, st.Device = true, h.Model, h.Base, h.Device
	}
	return st
}
