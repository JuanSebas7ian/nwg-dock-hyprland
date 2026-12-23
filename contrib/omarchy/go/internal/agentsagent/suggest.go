package agentsagent

import "omarchy/internal/agentkit"

var Views = []string{"overview", "limits", "usage", "setup"}

// Suggested are the questions offered as chips on each screen of the Agents panel.
var Suggested = agentkit.Set{
	"overview": {
		agentkit.S("How am I doing?", "¿Cómo voy con los límites de mis agentes y hay algo de lo que preocuparme?"),
		agentkit.S("Which agent now?", "¿Qué agente me conviene usar ahora según lo que me queda de cada uno?"),
		agentkit.S("Anything to fix?", "¿Hay algo que arreglar o configurar en mis agentes?"),
		agentkit.S("Refresh the data", "Actualiza los datos de uso."),
	},
	"limits": {
		agentkit.S("What resets soon?", "¿Qué límites se restablecen pronto y cuánto me queda hasta entonces?"),
		agentkit.S("Am I ahead of pace?", "¿Voy por encima del ritmo en algún límite y qué debería hacer?"),
		agentkit.S("Explain the windows", "¿Qué diferencia hay entre el límite de sesión y el semanal?"),
		agentkit.S("When will it run out?", "Al ritmo actual, ¿algún límite se agotará antes de restablecerse?"),
	},
	"usage": {
		agentkit.S("Where does it go?", "¿Dónde se va la mayor parte de mi uso: qué agente y qué modelo?"),
		agentkit.S("Today so far", "¿Cuánto he usado hoy y con qué agentes?"),
		agentkit.S("Local or cloud?", "¿Cuánto de mi trabajo ha ido a modelos locales frente a la nube?"),
		agentkit.S("Cheaper way?", "¿Qué tareas podría pasar a un modelo local para gastar menos cuota?"),
	},
	"setup": {
		agentkit.S("Default agent?", "¿Qué agente debería ser el predeterminado y por qué?"),
		agentkit.S("Who needs to sign in?", "¿Qué agentes necesitan iniciar sesión otra vez?"),
		agentkit.S("Set the best default", "Propón como agente predeterminado el que más me convenga ahora."),
		agentkit.S("What is not ready?", "¿Qué agentes no están listos y por qué?"),
	},
}
