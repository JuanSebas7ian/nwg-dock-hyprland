package aiagent

import "omarchy/internal/agentkit"

var Views = []string{"installed", "llama", "ollama", "lmstudio", "hf", "pi", "settings"}

// Suggested are the questions offered as chips on each screen of the Local AI panel.
var Suggested = agentkit.Set{
	"installed": {
		agentkit.S("What do I have?", "¿Qué modelos tengo instalados y para qué sirve cada uno?"),
		agentkit.S("Which is best for agents?", "¿Cuál de mis modelos conviene más para agentes de código y por qué?"),
		agentkit.S("What fits the GPU?", "¿Cuáles de mis modelos caben enteros en la GPU y cuáles no?"),
		agentkit.S("Disk space", "¿Cuánto espacio ocupan mis modelos y cuánto me queda en el disco?"),
		agentkit.S("Anything to fix?", "¿Hay algo que arreglar o mejorar en mi Local AI?"),
	},
	"llama": {
		agentkit.S("What is loaded?", "¿Qué modelo está cargado ahora en la GPU y cuánta VRAM usa?"),
		agentkit.S("Why is it slow?", "¿Por qué mi modelo por defecto va despacio y se puede mejorar?"),
		agentkit.S("Load the fastest", "Propón cargar el modelo más rápido que quepa entero en la GPU."),
		agentkit.S("Explain the context", "¿Qué contexto usa cada modelo y por qué el autoajuste elige ese?"),
		agentkit.S("When does it unload?", "¿Cuándo descarga el servidor un modelo y puedo cambiarlo?"),
	},
	"ollama": {
		agentkit.S("What is in Ollama?", "¿Qué modelos hay en Ollama y cuáles reutiliza el servidor llama.cpp?"),
		agentkit.S("llama.cpp or Ollama?", "¿Me conviene más llama.cpp u Ollama para mis agentes?"),
		agentkit.S("Find a small coder", "Busca en Ollama un modelo pequeño bueno para programar."),
		agentkit.S("Embeddings", "¿Qué modelo de embeddings tengo y cuánta VRAM usa?"),
	},
	"lmstudio": {
		agentkit.S("Do I need LM Studio?", "¿Necesito LM Studio si ya tengo llama.cpp y Ollama?"),
		agentkit.S("Is it installed?", "¿Está instalado LM Studio y su servidor encendido?"),
		agentkit.S("Same models?", "¿Puedo reutilizar mis modelos GGUF en LM Studio?"),
	},
	"hf": {
		agentkit.S("Best that fits", "Busca en Hugging Face un modelo de código bueno que quepa entero en mi GPU."),
		agentkit.S("Which quantization?", "¿Qué cuantización me conviene descargar para una GPU de 12 GB?"),
		agentkit.S("Small and fast", "Busca un modelo pequeño y rápido para tareas sencillas."),
		agentkit.S("With vision", "Busca un modelo con visión que pueda usar en local."),
		agentkit.S("What is GGUF?", "¿Qué significan Q4_K_M, Q6_K y UD en los nombres de los archivos?"),
	},
	"pi": {
		agentkit.S("Which model for Pi?", "¿Qué modelo local me conviene más para Pi y por qué?"),
		agentkit.S("Prompt size", "¿Por qué importa el tamaño del prompt de un agente con un modelo local?"),
		agentkit.S("Pi or opencode?", "¿Cuándo usar Pi y cuándo opencode con mis modelos?"),
	},
	"settings": {
		agentkit.S("Explain the settings", "Explícame los ajustes de Local AI y si los valores actuales son razonables."),
		agentkit.S("Unload sooner", "Propón que el servidor descargue el modelo antes cuando no se usa."),
		agentkit.S("What does autoTune do?", "¿Qué hace el autoajuste y conviene dejarlo encendido?"),
		agentkit.S("More context?", "¿Puedo aumentar el contexto de mi modelo por defecto sin quedarme sin VRAM?"),
		agentkit.S("Is a restart needed?", "¿Hay ajustes pendientes que requieran reiniciar el servidor?"),
	},
}
