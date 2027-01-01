package hwagent

import (
	"encoding/json"
	"fmt"
	"strings"

	"omarchy/internal/agentkit"
)

// PanelAlert is one alert that the Summary screen is showing (computed by the panel's own service, passed in so the
// agent explains what the user is looking at instead of guessing).
type PanelAlert struct {
	ID     string `json:"id"`
	Level  string `json:"level"`
	Title  string `json:"title"`
	Detail string `json:"detail"`
	Tab    string `json:"tab"`
}

// ParseAlerts reads the panel's list: at most 12, every text cleaned and clipped (alert text comes from files and devices).
func ParseAlerts(raw string) []PanelAlert {
	var in []PanelAlert
	if len(raw) > 8000 || json.Unmarshal([]byte(raw), &in) != nil {
		return nil
	}
	var out []PanelAlert
	for _, a := range in {
		if len(out) >= 12 {
			break
		}
		out = append(out, PanelAlert{ID: agentkit.Clean(a.ID, 80), Level: agentkit.Clean(a.Level, 8), Title: agentkit.Clean(a.Title, 120), Detail: agentkit.Clean(a.Detail, 200), Tab: agentkit.Clean(a.Tab, 20)})
	}
	return out
}

// alertHelp: what each kind of alert means, who can fix it and how. Fixed text written by us, never by the model.
func alertHelp(id string) string {
	code := strings.TrimPrefix(id, "hwcheck-")
	switch {
	case code == "UP06":
		return "Un servicio falló. Se puede resolver desde aquí con resolve{ref:hwcheck-UP06}: abre una terminal con su registro y pregunta antes de reiniciarlo."
	case code == "CF02":
		return "Quedó un archivo .pacnew/.pacsave: pacman dejó la configuración nueva de un paquete al lado de la tuya. Es leve. Se puede resolver desde aquí con resolve{ref:hwcheck-CF02}: abre una terminal, muestra las diferencias (diff) y, si el usuario acepta, conserva su archivo y borra el .pacnew (necesita root: pide la contraseña con sudo). El piloto automático no lo hace."
	case code == "CF05":
		return "Informativo: un parámetro de módulo no aplica tal cual; no requiere acción si el valor ya está en la línea de arranque."
	case strings.HasPrefix(code, "HW"), strings.HasPrefix(code, "UP"), strings.HasPrefix(code, "CF"):
		return "Aviso de la validación de drivers (omarchy-hwcheck, código " + code + "): se resuelve con lo que diga el título; puedes pedir scan{validate} para ver el detalle."
	case id == "cpu-hot" || id == "cpu-warm":
		return "CPU caliente: mira el refrigerador, el ventilador de la bomba y qué proceso la carga; no se arregla desde aquí."
	case id == "pump":
		return "La bomba del refrigerador líquido no gira: revisa el cable AIO_PUMP antes de usar el PC con carga."
	case id == "ram":
		return "Mucha RAM en uso: cierra algo o busca una fuga; omarchy-memguard ya vigila los picos."
	case id == "disk-free":
		return "Poco espacio en el disco del sistema: libera caché o archivos grandes (los snapshots de snapper retienen espacio)."
	case strings.HasPrefix(id, "smart-"):
		return "El disco informa un aviso SMART: haz copia de seguridad ahora y revisa la pestaña Disks."
	case strings.HasPrefix(id, "wear-"):
		return "Desgaste alto de un SSD: planea reemplazarlo; no es urgente si hay copias."
	case strings.HasPrefix(id, "nvidia-"):
		return "El driver NVIDIA reporta un problema: no actualices a ciegas; revisa la pestaña GPU y la validación."
	case id == "cuda":
		return "CUDA no responde: suele arreglarse tras reiniciar o si el driver y el kernel no coinciden."
	case id == "bt-missing":
		return "No hay adaptador Bluetooth: bt-guardian intenta recuperarlo; tras usar Windows hace falta cortar la energía del PC."
	case strings.HasPrefix(id, "battery-"):
		return "Batería baja de un dispositivo inalámbrico: cárgalo."
	}
	return ""
}

// alertsText is the block the model reads for "what is wrong right now on the Summary screen".
func alertsText(as []PanelAlert) string {
	var b strings.Builder
	if len(as) == 0 {
		b.WriteString("ALERTAS EN LA PANTALLA: el panel no envió ninguna (o no hay).\n")
		return b.String()
	}
	fmt.Fprintf(&b, "ALERTAS QUE EL USUARIO VE EN EL PANEL (%d):\n", len(as))
	for _, a := range as {
		fmt.Fprintf(&b, "  [%s] id=%s %s — %s (pestaña %s)\n", a.Level, a.ID, a.Title, a.Detail, a.Tab)
		if h := alertHelp(a.ID); h != "" {
			fmt.Fprintf(&b, "      Qué es y cómo se arregla: %s\n", h)
		}
	}
	return b.String()
}
