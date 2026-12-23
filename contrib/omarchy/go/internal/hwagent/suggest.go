package hwagent

import "omarchy/internal/agentkit"

// Views lists every screen of the Hardware panel that has an Ask field (its tab ids).
var Views = []string{"summary", "cpu", "gpu", "storage", "drivers", "devices", "security"}

// Suggested are the questions offered as chips on each screen, to validate the machine with the local model.
var Suggested = agentkit.Set{
	"summary": {
		agentkit.S("Is everything OK?", "¿Está todo bien en mi equipo? Dame un veredicto corto con lo más importante a atender."),
		agentkit.S("My full specs", "¿Cuáles son las especificaciones completas de mi PC?"),
		agentkit.S("Security verdict", "¿Cómo está la seguridad de mi equipo? Menciona primero lo más grave."),
		agentkit.S("Updates waiting?", "¿Hay actualizaciones de drivers o firmware pendientes y cuáles son delicadas?"),
		agentkit.S("Why is there an alert?", "¿Por qué hay alertas en el panel? Explícame cada una, la más grave primero, y dime cuáles se arreglan solas y cuáles debo arreglar yo."),
	},
	"cpu": {
		agentkit.S("Which CPU?", "¿Qué CPU tengo, cuántos núcleos e hilos y a qué frecuencia máxima llega?"),
		agentkit.S("Is it vulnerable?", "¿Mi CPU es vulnerable a algún ataque de ejecución especulativa y cómo se corrige?"),
		agentkit.S("Microcode up to date?", "¿El microcódigo de la CPU está al día y cargado?"),
		agentkit.S("Cooling healthy?", "¿La refrigeración y las temperaturas de mi CPU son normales?"),
		agentkit.S("How much RAM?", "¿Cuánta memoria RAM y swap tengo?"),
	},
	"gpu": {
		agentkit.S("Which GPUs?", "¿Qué tarjetas gráficas tengo y cuánta VRAM tiene la NVIDIA?"),
		agentkit.S("Driver status", "¿El driver de NVIDIA está al día y cargado correctamente con mi kernel?"),
		agentkit.S("CUDA ready?", "¿CUDA y cuDNN están listos para mis modelos locales?"),
		agentkit.S("New driver safe?", "Si sale un driver nuevo de NVIDIA, ¿es seguro actualizarlo ahora? Valida primero la compatibilidad."),
		agentkit.S("Full PCIe speed?", "¿La GPU funciona a su velocidad PCIe completa?"),
	},
	"storage": {
		agentkit.S("Disk health", "¿Cómo está la salud de mis discos NVMe según SMART?"),
		agentkit.S("Which disks?", "¿Qué discos tengo, de qué marca y capacidad?"),
		agentkit.S("Any disk worn?", "¿Algún disco está muy desgastado y debería ir pensando en cambiarlo?"),
		agentkit.S("Disk firmware", "¿Hay firmware nuevo para mis discos?"),
		agentkit.S("Is it encrypted?", "¿Mi disco del sistema está cifrado y cómo se desbloquea?"),
	},
	"drivers": {
		agentkit.S("What is pending?", "¿Qué actualizaciones de drivers y firmware hay pendientes y cuáles pesan más?"),
		agentkit.S("Validate now", "Valida los drivers y el firmware ahora y dime si algo falla."),
		agentkit.S("Is it safe to update?", "¿Es seguro actualizar ahora? Revisa la compatibilidad antes de decidir."),
		agentkit.S("BIOS news", "¿Hay una BIOS más nueva y qué corrige? Recuerda que se instala a mano."),
		agentkit.S("What changed lately?", "¿Qué versiones de drivers o firmware cambiaron recientemente?"),
		agentkit.S("Firmware from fwupd", "¿Hay firmware pendiente de fwupd para mis periféricos?"),
	},
	"devices": {
		agentkit.S("Connected devices", "¿Qué dispositivos USB y Bluetooth tengo conectados?"),
		agentkit.S("Any new USB?", "¿Ha aparecido algún dispositivo USB nuevo que no reconozca?"),
		agentkit.S("Batteries", "¿Cómo están las baterías de mi teclado y mi mouse?"),
		agentkit.S("Bluetooth exposed?", "¿Mi Bluetooth está visible o emparejable cuando no debería?"),
		agentkit.S("Webcam and mic", "¿Funcionan bien mi webcam y mi micrófono?"),
	},
	"security": {
		agentkit.S("Full verdict", "Dame un veredicto completo de seguridad de mi equipo con lo más grave primero."),
		agentkit.S("Deep scan", "Haz una revisión profunda de seguridad, incluida la integridad de los paquetes críticos."),
		agentkit.S("What can be fixed?", "Explícame cada hallazgo de seguridad: cuáles arregla el piloto automático solo y cuáles debo arreglar yo, y cómo."),
		agentkit.S("Accepted risks", "¿Qué riesgos tengo aceptados y siguen siendo razonables?"),
		agentkit.S("Firmware security", "¿Cómo está la seguridad del firmware: Secure Boot, TPM y mitigaciones de la CPU?"),
		agentkit.S("What did autopilot do?", "¿Qué ha arreglado el piloto automático por su cuenta y qué me sugiere hacer?"),
	},
}
