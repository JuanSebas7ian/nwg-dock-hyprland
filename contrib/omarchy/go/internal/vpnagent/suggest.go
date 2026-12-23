package vpnagent

import "omarchy/internal/agentkit"

// Views are the screens of the VPN panel (screens/<Name>Screen.qml).
var Views = []string{"home", "locations", "details", "accounts"}

var Suggested = agentkit.Set{
	"home": {
		agentkit.S("Am I protected?", "¿Estoy protegido ahora mismo? ¿La VPN está activa y no se escapa nada?"),
		agentkit.S("Where is my traffic?", "¿Por qué país sale mi tráfico ahora y a qué proveedor ve mi IP?"),
		agentkit.S("Anything wrong?", "¿Hay algo raro o que corregir en mi VPN?"),
		agentkit.S("Connect me", "Conéctame a la mejor ubicación para uso general."),
	},
	"locations": {
		agentkit.S("Best for speed", "¿Qué ubicación me conviene para la mejor velocidad según la carga de los servidores?"),
		agentkit.S("Closest locations", "¿Qué ubicaciones cercanas a Colombia hay disponibles y cuál es la menos cargada?"),
		agentkit.S("Lightest server", "¿Cuál es el servidor menos cargado de toda la lista?"),
		agentkit.S("Surfshark or Proton?", "¿Qué diferencia hay entre usar una ubicación de Surfshark y una de Proton aquí?"),
	},
	"details": {
		agentkit.S("Explain the details", "Explícame en palabras sencillas los datos de esta conexión."),
		agentkit.S("Is the DNS safe?", "¿El DNS y el IPv6 pasan por el túnel o hay riesgo de fuga?"),
		agentkit.S("Test for leaks", "Ejecuta la prueba de fugas."),
		agentkit.S("Why so slow?", "¿Por qué podría ir lenta mi conexión por la VPN y qué puedo probar?"),
	},
	"accounts": {
		agentkit.S("What is set up?", "¿Qué tengo configurado de Surfshark y de Proton y qué falta?"),
		agentkit.S("Two apps at once?", "¿Hay riesgo de usar las apps oficiales y este panel a la vez?"),
		agentkit.S("How to add Proton", "¿Cómo añado servidores de Proton VPN Free a este panel?"),
		agentkit.S("Is Surfshark ready?", "¿Surfshark está listo en este PC o falta algún paso?"),
	},
}
