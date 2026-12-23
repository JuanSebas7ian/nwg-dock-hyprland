package calagent

import "omarchy/internal/agentkit"

// Views are the screens of the calendar panel.
var Views = []string{"month", "agenda", "new", "event"}

// Suggested are the questions offered as chips on each screen. None asks for a deletion or a change to an existing
// event: the agent has no such action.
var Suggested = agentkit.Set{
	"month": {
		agentkit.S("What is today?", "¿Qué tengo hoy?"),
		agentkit.S("Tomorrow?", "¿Qué tengo mañana?"),
		agentkit.S("Is my week heavy?", "¿Cómo viene mi semana? ¿Hay días muy cargados?"),
		agentkit.S("Any clashes?", "¿Tengo eventos que se solapen?"),
		agentkit.S("When am I free?", "¿Cuándo tengo tiempo libre esta semana?"),
	},
	"agenda": {
		agentkit.S("Next up", "¿Cuál es mi próximo evento?"),
		agentkit.S("Summarise my week", "Resúmeme mi semana en pocas líneas."),
		agentkit.S("Busiest day", "¿Cuál es mi día más cargado de los próximos 14 días?"),
		agentkit.S("A free afternoon?", "¿Qué tarde de esta semana está más libre?"),
	},
	"new": {
		agentkit.S("Best time for 1 h", "¿Cuál es el mejor hueco de una hora esta semana?"),
		agentkit.S("Free slots tomorrow", "¿Qué horas libres tengo mañana?"),
		agentkit.S("Does 3 pm clash?", "¿Se cruzaría un evento mañana a las 15:00 con algo?"),
		agentkit.S("Refresh the calendar", "Actualiza el calendario ahora."),
	},
	"event": {
		agentkit.S("What is around it?", "¿Qué hay antes y después de este evento?"),
		agentkit.S("Does it clash?", "¿Este evento choca con algo?"),
		agentkit.S("Free time that day", "¿Qué tiempo libre tengo ese día?"),
	},
}
