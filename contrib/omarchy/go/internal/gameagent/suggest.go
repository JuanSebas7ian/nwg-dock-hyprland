package gameagent

import "omarchy/internal/agentkit"

// Views are the screens of the Game mode panel.
var Views = []string{"mode", "stats"}

var Suggested = agentkit.Set{
	"mode": {
		agentkit.S("Is it working?", "¿El modo juego está funcionando bien ahora mismo? ¿Qué está en pausa y qué sigue consumiendo?"),
		agentkit.S("What is it using?", "¿Qué consume mi equipo en este momento: CPU, memoria, GPU, temperatura y red?"),
		agentkit.S("Anything wrong?", "¿Hay algo mal en el modo juego o algo que corregir?"),
		agentkit.S("Why is the game slow?", "Si el juego va lento, ¿qué podría estar causándolo según los datos?"),
		agentkit.S("Switch it on", "Enciende el modo juego."),
	},
	"stats": {
		agentkit.S("What did I play?", "¿Qué juegos he jugado y cuánto tiempo en total y esta semana?"),
		agentkit.S("How did the last go?", "¿Cómo fue mi última sesión de juego? ¿Estuvo bien o mal y por qué?"),
		agentkit.S("Which game is heaviest?", "¿Qué juego exige más a mi equipo según las sesiones medidas?"),
		agentkit.S("Frame rates", "¿Qué fotogramas por segundo he tenido según los registros de MangoHud?"),
		agentkit.S("Any pattern?", "¿Ves algún patrón en mis sesiones, como horas o juegos con problemas?"),
	},
}
