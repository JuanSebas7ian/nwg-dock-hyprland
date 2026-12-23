package cloud

import "omarchy/internal/agentkit"

// Views lists every screen of the Cloud panel that has an Ask field (the panel's tab ids).
var Views = []string{"overview", "drive", "icloud", "photos", "dropbox"}

// Suggested are the questions offered as chips on each screen. They are for validating things with the local model:
// the agent answers from what it can see (status, doctor, inventory, file contents) and only proposes changes.
var Suggested = agentkit.Set{
	"overview": {
		agentkit.S("Are my clouds OK?", "¿Están bien todas mis nubes? Dime si alguna tiene problemas de sesión, conexión o espacio."),
		agentkit.S("Anything suspicious?", "¿Hay algo sospechoso o fuera de lo normal en mis archivos de la nube? Dame un veredicto corto."),
		agentkit.S("Am I organised?", "¿Estoy usando bien mis nubes? Dime si hay desorden, copias repetidas o archivos que no he tocado en años."),
		agentkit.S("Where is my space?", "¿Dónde se me va el espacio en la nube y qué tipo de archivos pesan más?"),
		agentkit.S("What needs a click?", "¿Hay algo que deba arreglar yo con un clic, como reconectar una cuenta o montar un servicio?"),
	},
	"drive": {
		agentkit.S("Is Drive healthy?", "¿Google Drive está montado, con sesión iniciada y sincronizando bien?"),
		agentkit.S("Biggest folders", "¿Cuáles son las carpetas más pesadas de mi Google Drive?"),
		agentkit.S("Find a document", "Busca en Drive un documento importante, por ejemplo mi contrato o un recibo, y dime dónde está."),
		agentkit.S("Untouched for years", "¿Qué parte de mi Drive no he tocado en más de dos años?"),
		agentkit.S("Summarise a README", "Busca un README en mi Drive y dime de qué trata en una frase."),
	},
	"icloud": {
		agentkit.S("Session left?", "¿Cuántos días le quedan a la sesión de iCloud antes de pedirme el código otra vez?"),
		agentkit.S("What is in this folder?", "¿Qué hay en la carpeta de iCloud que estoy viendo y para qué sirve cada cosa?"),
		agentkit.S("What is only in the cloud?", "¿Qué archivos de iCloud están solo en la nube y cuáles ya están en este equipo?"),
		agentkit.S("Summarise a document", "Lee un documento de esta carpeta de iCloud y resúmelo en pocas líneas."),
		agentkit.S("Is it healthy?", "¿iCloud Drive está montado y funcionando bien, o hay algún error?"),
	},
	"photos": {
		agentkit.S("Are photos uploading?", "¿Mis fotos se están subiendo a Google Fotos o hay algo atascado?"),
		agentkit.S("Why did it fail?", "Si Google Fotos falla, ¿cuál es la causa y qué puedo hacer?"),
		agentkit.S("How many are pending?", "¿Cuántas fotos y videos faltan por llegar a Google Fotos y cuánto tardará aproximadamente?"),
		agentkit.S("Quota left?", "¿Me queda espacio en Google Fotos o la cuota está cerca de llenarse?"),
	},
	"dropbox": {
		agentkit.S("Is Dropbox in sync?", "¿Dropbox está en ejecución, vinculado y sincronizado, o hay algún problema?"),
		agentkit.S("Any risky scripts?", "¿Hay scripts o ejecutables en mi Dropbox que debería revisar? Explícame qué hace cada uno."),
		agentkit.S("Space used", "¿Cuánto espacio uso en Dropbox y de qué tipo son mis archivos?"),
		agentkit.S("Find duplicates", "¿Tengo copias repetidas en Dropbox que valga la pena limpiar?"),
	},
}
