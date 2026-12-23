package spotify

import "omarchy/internal/agentkit"

// Views lists every screen of the Spotify panel that has an Ask field (its tab ids, plus an open playlist/album).
var Views = []string{"recent", "playlists", "albums", "liked", "top", "taste", "search", "lyrics", "playlist"}

// Suggested are the questions offered as chips on each screen: validate your library and taste with the local model.
// The DJ answers from what is shown and only proposes library changes (likes, playlists) for a click.
var Suggested = agentkit.Set{
	"recent": {
		agentkit.S("What have I been playing?", "¿Qué he estado escuchando últimamente? Hazme un resumen de mi ánimo musical."),
		agentkit.S("More like the last one", "Ponme algo parecido a lo último que escuché."),
		agentkit.S("Something new", "Recomiéndame 3 canciones nuevas según lo que más escucho, sin repetir las recientes."),
		agentkit.S("Repeats?", "¿Estoy repitiendo mucho los mismos artistas esta semana?"),
		agentkit.S("What is it about?", "¿De qué trata la canción que suena? Explícamelo con su letra, sin copiarla."),
	},
	"playlists": {
		agentkit.S("Which list for studying?", "¿Cuál de mis listas me sirve mejor para estudiar con concentración?"),
		agentkit.S("Any list too long?", "¿Tengo listas demasiado largas o mezcladas que convendría separar?"),
		agentkit.S("Make a study list", "Propón una lista nueva para estudiar con 10 canciones de mis gustos."),
		agentkit.S("Overlap between lists", "¿Hay canciones repetidas entre mis listas?"),
	},
	"albums": {
		agentkit.S("Album for tonight", "¿Qué álbum de mi biblioteca me recomiendas escuchar completo esta noche?"),
		agentkit.S("Forgotten albums", "¿Qué álbumes guardados casi no escucho?"),
		agentkit.S("Similar to my favourite", "Busca un álbum parecido a mi favorito que no tenga guardado."),
	},
	"liked": {
		agentkit.S("What do my likes say?", "¿Qué géneros dominan mis canciones que me gustan?"),
		agentkit.S("Mood playlist", "Propón una lista tranquila con canciones de mis me gusta."),
		agentkit.S("Gaps in my taste", "¿Qué estilo cercano a mis gustos casi no tengo guardado?"),
		agentkit.S("Play my likes", "Pon a sonar mis canciones favoritas en orden aleatorio."),
	},
	"top": {
		agentkit.S("Who is my top artist?", "¿Cuál es mi artista más escuchado en cada periodo y cómo cambió?"),
		agentkit.S("What is rising?", "¿Qué géneros o artistas están subiendo en mis escuchas?"),
		agentkit.S("Based on my top", "Recomiéndame 3 artistas nuevos según mi top."),
	},
	"taste": {
		agentkit.S("Describe my taste", "Describe mi gusto musical en pocas líneas según mi perfil de géneros."),
		agentkit.S("Recommend 70/20/10", "Recomiéndame música con el reparto 70 % lo que me gusta, 20 % cercano y 10 % nuevo."),
		agentkit.S("Study vs workout", "¿Qué géneros de mi perfil me convienen para estudiar y cuáles para entrenar?"),
		agentkit.S("Is my taste varied?", "¿Mi gusto es variado o estoy encerrado en una sola familia de géneros?"),
	},
	"search": {
		agentkit.S("Chill jazz", "Busca jazz tranquilo para estudiar y muéstrame 3 resultados."),
		agentkit.S("Instrumental focus", "Busca música instrumental para concentrarme y muéstrame 3 opciones."),
		agentkit.S("Like what I know", "Busca algo parecido a lo que más escucho, pero que no tenga en mi biblioteca."),
	},
	"lyrics": {
		agentkit.S("What is it about?", "¿De qué trata la canción que suena? Explícamelo con su letra, sin copiarla."),
		agentkit.S("What mood?", "¿Qué ánimo transmite la letra de la canción que suena?"),
		agentkit.S("Which language?", "¿En qué idioma está la canción que suena y qué dice en español, en resumen?"),
		agentkit.S("Similar topic", "Busca una canción con un tema parecido al de la que suena y dime cuál es."),
	},
	"playlist": {
		agentkit.S("Summarise this list", "Resume esta lista: de qué trata, qué géneros tiene y qué ánimo transmite."),
		agentkit.S("Does it fit studying?", "¿Esta lista sirve para estudiar o tiene canciones que distraen?"),
		agentkit.S("Add something similar", "Sugiéreme 3 canciones parecidas que podría añadir a esta lista."),
		agentkit.S("Mood of the lyrics", "¿Qué ánimo transmiten las letras de las primeras canciones de esta lista?"),
	},
}
