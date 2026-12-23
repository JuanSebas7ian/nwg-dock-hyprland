package iphoneagent

import "omarchy/internal/agentkit"

// Views are the tabs of the iPhone panel.
var Views = []string{"overview", "photos", "free", "space", "files", "backup", "mirror", "connect"}

// Suggested are the questions offered as chips on each tab. None of them asks for a deletion: the agent has none to offer.
var Suggested = agentkit.Set{
	"overview": {
		agentkit.S("How are my devices?", "¿Cómo están mis dispositivos? Dime respaldos, fotos pendientes y espacio."),
		agentkit.S("What needs attention?", "¿Qué debería atender primero en mis dispositivos?"),
		agentkit.S("Am I backed up?", "¿Mis fotos y mis datos están a salvo? ¿Cuándo fue el último respaldo?"),
		agentkit.S("Back up now", "Haz un respaldo ahora."),
	},
	"photos": {
		agentkit.S("New photos?", "¿Hay fotos nuevas sin importar?"),
		agentkit.S("Import now", "Importa las fotos nuevas ahora."),
		agentkit.S("Are photos in Google Photos?", "¿Mis fotos importadas ya están en Google Fotos?"),
		agentkit.S("Auto-import", "¿Está activada la importación automática y me conviene?"),
	},
	"free": {
		agentkit.S("How much can I free?", "¿Cuánto espacio puedo liberar de forma segura y cómo lo hago?"),
		agentkit.S("Is it really safe?", "¿Por qué dice que esas fotos son seguras para liberar espacio? ¿Qué se comprobó?"),
		agentkit.S("Check what is safe", "Revisa qué fotos ya están a salvo para liberar espacio."),
		agentkit.S("iCloud Photos?", "¿Tengo Fotos de iCloud activado y qué pasa con ellas si libero espacio en el dispositivo?"),
	},
	"space": {
		agentkit.S("What fills my device?", "¿Qué ocupa más espacio en mi dispositivo aparte de las fotos?"),
		agentkit.S("Heaviest apps", "¿Qué apps pesan más y cuáles puedo revisar?"),
		agentkit.S("WhatsApp weight", "¿Cuánto ocupa WhatsApp y cómo lo reduzco sin perder lo importante?"),
		agentkit.S("Plan to free space", "Dame un plan corto para liberar espacio sin perder nada."),
	},
	"files": {
		agentkit.S("What is this tab?", "¿Qué puedo hacer en la pestaña de archivos de apps?"),
		agentkit.S("Apps with files", "¿Qué apps tienen archivos accesibles desde el PC?"),
		agentkit.S("How to copy files", "¿Cómo copio archivos desde una app del iPhone a este PC?"),
	},
	"backup": {
		agentkit.S("When was the last backup?", "¿Cuándo fue el último respaldo de cada dispositivo y salió bien?"),
		agentkit.S("Are backups encrypted?", "¿Mis respaldos están cifrados y qué significa eso?"),
		agentkit.S("Send to Drive", "Copia el último respaldo a Google Drive."),
		agentkit.S("Every 7 days", "Activa el respaldo automático cada 7 días."),
		agentkit.S("Is Drive up to date?", "¿La copia en Google Drive está al día con el respaldo local?"),
	},
	"mirror": {
		agentkit.S("What is AirPlay here?", "¿Qué hace el espejo de pantalla y cómo lo uso desde el iPhone?"),
		agentkit.S("Turn on AirPlay", "Enciende el AirPlay."),
		agentkit.S("Not showing up?", "El iPhone no encuentra el PC para el espejo de pantalla: ¿qué reviso?"),
	},
	"connect": {
		agentkit.S("Will it connect?", "¿Mi iPhone está conectado y de confianza?"),
		agentkit.S("Not trusted?", "El PC no confía o no ve mi iPhone: ¿qué hago?"),
		agentkit.S("Phone link", "¿Qué diferencia hay entre el cable, KDE Connect y AirPlay?"),
		agentkit.S("Why so slow?", "¿Por qué podría ir lento el respaldo o la importación?"),
	},
}
