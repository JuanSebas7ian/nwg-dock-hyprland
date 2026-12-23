package memagent

import "omarchy/internal/agentkit"

var Views = []string{"overview", "apps", "activity", "settings"}

// Suggested are the questions offered as chips on each screen of the Memory guard panel.
var Suggested = agentkit.Set{
	"overview": {
		agentkit.S("Is my memory OK?", "¿Está bien mi memoria ahora? Dime si hay algo preocupante o si todo es normal."),
		agentkit.S("Why is swap so high?", "¿Por qué el swap está tan alto y es un problema?"),
		agentkit.S("Who uses the VRAM?", "¿Qué está usando la VRAM de la GPU y es normal?"),
		agentkit.S("Top memory users", "¿Qué procesos usan más RAM ahora mismo?"),
		agentkit.S("What did the guard do?", "¿Qué ha hecho el guardián últimamente y por qué?"),
	},
	"apps": {
		agentkit.S("Why is each protected?", "¿Por qué están protegidas las apps de la lista y cuáles no lo están?"),
		agentkit.S("Biggest app", "¿Qué app usa más memoria y qué pasaría con ella si hay un pico?"),
		agentkit.S("What is in swap?", "¿Qué apps tienen mucha memoria en swap y debo preocuparme?"),
		agentkit.S("What to protect?", "¿Hay alguna app mía que convenga proteger siempre?"),
		agentkit.S("Can it pause a job?", "¿Qué trabajos de fondo puede pausar el guardián en un pico y cuáles no?"),
	},
	"activity": {
		agentkit.S("Summarize the day", "Resume lo que ha pasado hoy con la memoria según el registro."),
		agentkit.S("Why so many notices?", "¿Por qué hay tantos avisos de VRAM y debería cambiar algún ajuste?"),
		agentkit.S("Any real spike?", "¿Ha habido algún pico real de memoria hoy o solo avisos leves?"),
		agentkit.S("What did it undo?", "¿Qué aplicó el guardián y cuándo lo deshizo?"),
	},
	"settings": {
		agentkit.S("Explain the settings", "Explícame para qué sirve cada grupo de ajustes y si los valores actuales son razonables."),
		agentkit.S("What did I change?", "¿Qué ajustes he cambiado respecto a los de fábrica?"),
		agentkit.S("Warn later on VRAM", "Quiero que avise de la VRAM más tarde: propón el ajuste."),
		agentkit.S("Too sensitive?", "¿El guardián está demasiado sensible o demasiado relajado para mi uso?"),
		agentkit.S("Reset to defaults", "Propón volver todo a los valores de fábrica si he cambiado algo."),
	},
}
