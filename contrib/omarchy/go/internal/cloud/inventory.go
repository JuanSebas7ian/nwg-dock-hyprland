package cloud

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"omarchy/internal/agentkit"
)

// Inventory: a read-only look at what sits in each cloud folder, by type of content, with the signs of
// trouble and of waste that plain code can see. The findings and hints are computed HERE, never by the model:
// the model only explains them, so it cannot make a finding disappear. This is not an antivirus: it reads names,
// sizes and dates, never file contents.

// Limits bound one scan: a cloud mount can hold millions of entries.
type Limits struct {
	MaxEntries int
	Budget     time.Duration
}

var DefaultLimits = Limits{MaxEntries: 40000, Budget: 25 * time.Second}

type TypeStat struct {
	Files int   `json:"files"`
	Bytes int64 `json:"bytes"`
}
type FolderStat struct {
	Name  string `json:"name"`
	Bytes int64  `json:"bytes"`
	Files int    `json:"files"`
}
type FileStat struct {
	Rel   string `json:"rel"`
	Bytes int64  `json:"bytes"`
}
type DupGroup struct {
	Name   string `json:"name"`
	Copies int    `json:"copies"`
	Size   int64  `json:"size"`
}

type RootInv struct {
	ID         string              `json:"id"`
	Label      string              `json:"label"`
	Scanned    bool                `json:"scanned"`
	Partial    bool                `json:"partial"` // stopped at the entry or time budget: numbers are a lower bound
	Why        string              `json:"why,omitempty"`
	Files      int                 `json:"files"`
	Dirs       int                 `json:"dirs"`
	Bytes      int64               `json:"bytes"`
	Types      map[string]TypeStat `json:"types"`
	TopFolders []FolderStat        `json:"topFolders"`
	Largest    []FileStat          `json:"largest"`
	StaleFiles int                 `json:"staleFiles"` // untouched for 2+ years
	StaleBytes int64               `json:"staleBytes"`
	Empty      int                 `json:"empty"`
	Junk       int                 `json:"junk"`
	DevDirs    []string            `json:"devDirs"` // node_modules, .git, venvs… being synced
	Dups       []DupGroup          `json:"dups"`
	DupWasted  int64               `json:"dupWasted"`
	Recent24h  int                 `json:"recent24h"`
}

type Finding struct {
	Level  string `json:"level"` // critical | high | medium | info
	Kind   string `json:"kind"`
	Root   string `json:"root"`
	Rel    string `json:"rel,omitempty"`
	Detail string `json:"detail"`
}

type Inventory struct {
	At       int64     `json:"at"`
	Roots    []RootInv `json:"roots"`
	Findings []Finding `json:"findings"`
	Hints    []string  `json:"hints"`
	Scanner  string    `json:"scanner"` // what could be checked, honestly
	Error    string    `json:"error,omitempty"`
}

var categories = map[string][]string{
	"documentos":   {"pdf", "doc", "docx", "odt", "rtf", "txt", "md", "xls", "xlsx", "ods", "csv", "ppt", "pptx", "odp", "epub", "tex"},
	"imágenes":     {"jpg", "jpeg", "png", "gif", "webp", "heic", "bmp", "tif", "tiff", "svg", "raw", "cr2", "nef", "arw", "dng"},
	"video":        {"mp4", "mov", "mkv", "avi", "webm", "m4v", "wmv", "flv"},
	"audio":        {"mp3", "wav", "flac", "m4a", "aac", "ogg", "opus"},
	"comprimidos":  {"zip", "rar", "7z", "tar", "gz", "bz2", "xz", "tgz", "zst"},
	"código":       {"py", "go", "rs", "js", "ts", "java", "c", "h", "cpp", "sh", "json", "yaml", "yml", "toml", "html", "css", "ipynb", "sql", "qml", "lua"},
	"ejecutables":  {"exe", "msi", "bat", "cmd", "scr", "vbs", "ps1", "jar", "lnk", "dll", "apk", "appimage", "deb", "rpm", "pkg", "dmg", "iso", "app"},
	"datos y mods": {"db", "sqlite", "parquet", "bin", "gguf", "safetensors", "pt", "ckpt", "pkl", "h5"},
}
var catOf = func() map[string]string {
	m := map[string]string{}
	for c, es := range categories {
		for _, e := range es {
			m[e] = c
		}
	}
	return m
}()

func ext(name string) string { return strings.ToLower(strings.TrimPrefix(filepath.Ext(name), ".")) }

// Category names the kind of content a file name stands for.
func Category(name string) string {
	if c, ok := catOf[ext(name)]; ok {
		return c
	}
	return "otros"
}

var (
	ransomExt   = map[string]bool{"locked": true, "encrypted": true, "crypt": true, "crypted": true, "enc": true, "lock": true, "ransom": true, "locky": true, "cerber": true, "wncry": true, "wnry": true, "akira": true, "lockbit": true, "zepto": true, "petya": true, "crypto": true}
	ransomNote  = regexp.MustCompile(`(?i)^(readme[_ -]?(to[_ -]?)?decrypt|how[_ -]?to[_ -]?(decrypt|recover)|decrypt[_ -]?(my[_ -]?)?(files|instructions)|recover[_ -]?(your[_ -]?)?files|restore[_ -]?files)`)
	doubleExt   = regexp.MustCompile(`(?i)\.(pdf|docx?|xlsx?|pptx?|jpe?g|png|gif|txt|mp3|mp4|zip)\s*\.(exe|scr|bat|cmd|com|js|vbs|lnk|jar|ps1|msi)$`)
	macroDoc    = map[string]bool{"docm": true, "xlsm": true, "pptm": true, "dotm": true, "xlam": true}
	scriptRisky = map[string]bool{"exe": true, "scr": true, "bat": true, "cmd": true, "vbs": true, "ps1": true, "jar": true, "lnk": true, "msi": true}
	junkName    = regexp.MustCompile(`(?i)^(\.ds_store|thumbs\.db|desktop\.ini|~\$.*|.*\.tmp|.*\.part|.*\.crdownload)$`)
	devDir      = map[string]bool{"node_modules": true, ".git": true, "__pycache__": true, ".venv": true, "venv": true, "target": true, ".cache": true, ".gradle": true, "dist-newstyle": true}
)

const staleAfter = 2 * 365 * 24 * time.Hour

type dirAgg struct {
	bytes int64
	files int
}

// Scan reads one root breadth first within the limits. It never follows links, never opens a file.
func Scan(r Root, now func() time.Time, lim Limits) (RootInv, []Finding) {
	inv := RootInv{ID: r.ID, Label: r.Label, Types: map[string]TypeStat{}, TopFolders: []FolderStat{}, Largest: []FileStat{}, DevDirs: []string{}, Dups: []DupGroup{}}
	if !r.available() {
		inv.Why = "not mounted"
		return inv, nil
	}
	inv.Scanned = true
	start := now()
	var fs []Finding
	add := func(level, kind, rel, detail string) {
		if len(fs) < 60 {
			fs = append(fs, Finding{Level: level, Kind: kind, Root: r.ID, Rel: rel, Detail: detail})
		}
	}
	top := map[string]*dirAgg{}
	dupKey := map[string]*DupGroup{}
	ransomByExt := map[string]int{}
	var largest []FileStat
	visited := 0
	queue := []string{""}
walk:
	for len(queue) > 0 {
		rel := queue[0]
		queue = queue[1:]
		ents, err := os.ReadDir(filepath.Join(r.Mount, rel))
		if err != nil {
			continue
		}
		for _, e := range ents {
			if visited >= lim.MaxEntries || now().Sub(start) > lim.Budget {
				inv.Partial = true
				inv.Why = "stopped at the scan budget"
				break walk
			}
			visited++
			if e.Type()&os.ModeSymlink != 0 {
				continue
			}
			child := strings.TrimPrefix(rel+"/"+e.Name(), "/")
			if e.IsDir() {
				if devDir[e.Name()] {
					if len(inv.DevDirs) < 8 {
						inv.DevDirs = append(inv.DevDirs, child)
					}
					continue // not worth walking: it is the finding
				}
				inv.Dirs++
				queue = append(queue, child)
				continue
			}
			st, err := e.Info()
			if err != nil {
				continue
			}
			size, name := st.Size(), e.Name()
			inv.Files++
			inv.Bytes += size
			cat := Category(name)
			ts := inv.Types[cat]
			ts.Files++
			ts.Bytes += size
			inv.Types[cat] = ts
			if i := strings.Index(child, "/"); i > 0 {
				a := top[child[:i]]
				if a == nil {
					a = &dirAgg{}
					top[child[:i]] = a
				}
				a.bytes += size
				a.files++
			}
			largest = append(largest, FileStat{Rel: child, Bytes: size})
			if len(largest) > 200 {
				sort.Slice(largest, func(i, j int) bool { return largest[i].Bytes > largest[j].Bytes })
				largest = largest[:50]
			}
			mt := st.ModTime()
			if now().Sub(mt) > staleAfter {
				inv.StaleFiles++
				inv.StaleBytes += size
			}
			if now().Sub(mt) < 24*time.Hour {
				inv.Recent24h++
			}
			if size == 0 {
				inv.Empty++
			}
			if junkName.MatchString(name) {
				inv.Junk++
			}
			if size >= 1<<20 {
				k := fmt.Sprintf("%d|%s", size, strings.ToLower(name))
				g := dupKey[k]
				if g == nil {
					g = &DupGroup{Name: name, Size: size}
					dupKey[k] = g
				}
				g.Copies++
			}
			// ---- signs of trouble, by name only
			x := ext(name)
			switch {
			case doubleExt.MatchString(name):
				add("critical", "doble extensión", child, "parece un documento pero es un ejecutable o script")
			case ransomExt[x]:
				ransomByExt[x]++
			case ransomNote.MatchString(strings.TrimSuffix(name, filepath.Ext(name))) && (x == "txt" || x == "html" || x == "hta" || x == ""):
				add("critical", "nota de rescate", child, "el nombre es típico de una nota de ransomware")
			case scriptRisky[x]:
				add("high", "ejecutable o script", child, "un ."+x+" en la nube: ábrelo solo si lo subiste tú")
			case macroDoc[x]:
				add("medium", "documento con macros", child, "puede ejecutar código al abrirlo en Office")
			}
		}
	}
	for x, n := range ransomByExt {
		if n >= 10 {
			add("critical", "posible cifrado masivo", "", fmt.Sprintf("%d archivos .%s: extensión típica de ransomware", n, x))
		} else {
			add("medium", "extensión sospechosa", "", fmt.Sprintf("%d archivos .%s", n, x))
		}
	}
	if inv.Files >= 200 && float64(inv.Recent24h)/float64(inv.Files) > 0.4 {
		add("high", "cambio masivo", "", fmt.Sprintf("%d de %d archivos se modificaron en las últimas 24 h: puede ser una sincronización normal o un cifrado; revisa si lo esperabas", inv.Recent24h, inv.Files))
	}
	sort.Slice(largest, func(i, j int) bool { return largest[i].Bytes > largest[j].Bytes })
	if len(largest) > 5 {
		largest = largest[:5]
	}
	inv.Largest = largest
	for n, a := range top {
		inv.TopFolders = append(inv.TopFolders, FolderStat{Name: n, Bytes: a.bytes, Files: a.files})
	}
	sort.Slice(inv.TopFolders, func(i, j int) bool {
		if inv.TopFolders[i].Bytes != inv.TopFolders[j].Bytes {
			return inv.TopFolders[i].Bytes > inv.TopFolders[j].Bytes
		}
		return inv.TopFolders[i].Name < inv.TopFolders[j].Name
	})
	if len(inv.TopFolders) > 5 {
		inv.TopFolders = inv.TopFolders[:5]
	}
	for _, g := range dupKey {
		if g.Copies > 1 {
			inv.Dups = append(inv.Dups, *g)
			inv.DupWasted += g.Size * int64(g.Copies-1)
		}
	}
	sort.Slice(inv.Dups, func(i, j int) bool {
		a, b := inv.Dups[i], inv.Dups[j]
		if a.Size*int64(a.Copies) != b.Size*int64(b.Copies) {
			return a.Size*int64(a.Copies) > b.Size*int64(b.Copies)
		}
		return a.Name < b.Name
	})
	if len(inv.Dups) > 3 {
		inv.Dups = inv.Dups[:3]
	}
	sort.SliceStable(fs, func(i, j int) bool { return levelRank[fs[i].Level] < levelRank[fs[j].Level] })
	return inv, fs
}

var levelRank = map[string]int{"critical": 0, "high": 1, "medium": 2, "info": 3}

// hints are the optimization observations, from numbers only.
func hints(r RootInv) []string {
	var h []string
	if !r.Scanned || r.Files == 0 {
		return h
	}
	pre := r.Label + ": "
	if r.DupWasted >= 100<<20 {
		h = append(h, pre+fmt.Sprintf("%s ocupados por copias repetidas (mismo nombre y tamaño, p. ej. «%s» ×%d)", human(r.DupWasted), agentkit.Clean(r.Dups[0].Name, 50), r.Dups[0].Copies))
	}
	if len(r.DevDirs) > 0 {
		h = append(h, pre+fmt.Sprintf("hay carpetas de desarrollo sincronizándose (%s): no suelen valer la pena en la nube", agentkit.Clean(strings.Join(r.DevDirs[:min(3, len(r.DevDirs))], ", "), 120)))
	}
	if r.Bytes > 0 && float64(r.StaleBytes)/float64(r.Bytes) > 0.5 && r.StaleBytes > 1<<30 {
		h = append(h, pre+fmt.Sprintf("%.0f%% de lo guardado (%s) lleva más de 2 años sin tocarse: candidato a archivar o a un plan de almacenamiento más barato", 100*float64(r.StaleBytes)/float64(r.Bytes), human(r.StaleBytes)))
	}
	if r.Bytes > 0 {
		for _, c := range []string{"video", "datos y mods", "comprimidos"} {
			if t := r.Types[c]; float64(t.Bytes)/float64(r.Bytes) > 0.6 && t.Bytes > 1<<30 {
				h = append(h, pre+fmt.Sprintf("%.0f%% del espacio es %s (%s en %d archivos): es donde más se gana al ordenar", 100*float64(t.Bytes)/float64(r.Bytes), c, human(t.Bytes), t.Files))
			}
		}
	}
	if r.Junk >= 20 || r.Empty >= 50 {
		h = append(h, pre+fmt.Sprintf("%d archivos basura (temporales, .DS_Store…) y %d vacíos", r.Junk, r.Empty))
	}
	if r.Partial {
		h = append(h, pre+"el recorrido se cortó por tamaño: las cifras son un mínimo")
	}
	return h
}

// RunInventory scans every available root in parallel.
func (g *Agent) RunInventory(lim Limits) Inventory {
	inv := Inventory{At: g.now().Unix(), Roots: make([]RootInv, len(g.Roots)), Findings: []Finding{}, Hints: []string{}}
	var mu sync.Mutex
	var wg sync.WaitGroup
	for i, r := range g.Roots {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ri, fs := Scan(r, g.now, lim)
			mu.Lock()
			inv.Roots[i] = ri
			inv.Findings = append(inv.Findings, fs...)
			mu.Unlock()
		}()
	}
	wg.Wait()
	sort.SliceStable(inv.Findings, func(i, j int) bool {
		a, b := inv.Findings[i], inv.Findings[j]
		if a.Level != b.Level {
			return levelRank[a.Level] < levelRank[b.Level]
		}
		return a.Root+a.Rel < b.Root+b.Rel
	})
	for _, r := range inv.Roots {
		inv.Hints = append(inv.Hints, hints(r)...)
	}
	inv.Scanner = "solo nombres, tamaños y fechas; no se abre ningún archivo ni se busca malware por contenido"
	if p, err := lookPath("clamscan"); err == nil && p != "" {
		inv.Scanner += " (ClamAV está instalado: puede revisarse una carpeta a mano con clamscan)"
	}
	return inv
}

// ---- cache: scanning takes a while, so the agent only reads the last result

const inventoryTTL = 6 * time.Hour

func (g *Agent) inventoryPath() string { return filepath.Join(g.Dir, "inventory.json") }

func (g *Agent) LoadInventory() (Inventory, bool) {
	var inv Inventory
	b, err := os.ReadFile(g.inventoryPath())
	if err != nil || json.Unmarshal(b, &inv) != nil || inv.At == 0 {
		return Inventory{}, false
	}
	return inv, true
}

// Inventory returns the cached scan unless it is older than 6 h or force is set.
func (g *Agent) Inventory(force bool) Inventory {
	if inv, ok := g.LoadInventory(); ok && !force && g.now().Sub(time.Unix(inv.At, 0)) < inventoryTTL {
		return inv
	}
	inv := g.RunInventory(DefaultLimits)
	if b, err := json.Marshal(inv); err == nil {
		agentkit.WriteFile(g.inventoryPath(), b)
	}
	g.audit().Log("inventory", fmt.Sprintf("%d findings", len(inv.Findings)))
	return inv
}

// Summary is what the model reads: the findings (always all the serious ones), the mix of content, the hints.
func (inv Inventory) Summary(now time.Time) string { return inv.SummaryWith(now, nil) }

// SummaryWith is Summary where each flagged file also gets a short code (F…), so the agent can read or list it
// without ever writing a path.
func (inv Inventory) SummaryWith(now time.Time, rf *refs) string {
	var b strings.Builder
	age := now.Sub(time.Unix(inv.At, 0)).Round(time.Hour)
	fmt.Fprintf(&b, "INVENTARIO (hace %s; %s):\n", age, inv.Scanner)
	crit := 0
	for _, f := range inv.Findings {
		if f.Level == "critical" || f.Level == "high" {
			crit++
		}
	}
	if len(inv.Findings) == 0 {
		b.WriteString("  HALLAZGOS DE SEGURIDAD: ninguno\n")
	} else {
		fmt.Fprintf(&b, "  HALLAZGOS DE SEGURIDAD (%d, %d graves; menciónalos SIEMPRE, no los minimices):\n", len(inv.Findings), crit)
		for i, f := range inv.Findings {
			if i >= 12 {
				fmt.Fprintf(&b, "    … y %d más\n", len(inv.Findings)-i)
				break
			}
			loc := f.Root
			if f.Rel != "" {
				loc += "/" + agentkit.Clean(f.Rel, 70)
				if rf != nil {
					loc = rf.file(item{Root: f.Root, Rel: f.Rel}) + " «" + agentkit.Clean(filepath.Base(f.Rel), 50) + "» en " + f.Root
				}
			}
			fmt.Fprintf(&b, "    [%s] %s en %s: %s\n", f.Level, f.Kind, loc, agentkit.Clean(f.Detail, 120))
		}
	}
	for _, r := range inv.Roots {
		if !r.Scanned {
			fmt.Fprintf(&b, "  %s: no revisado (%s)\n", r.Label, r.Why)
			continue
		}
		var mix []string
		cats := make([]string, 0, len(r.Types))
		for c := range r.Types {
			cats = append(cats, c)
		}
		sort.Slice(cats, func(i, j int) bool {
			if r.Types[cats[i]].Bytes != r.Types[cats[j]].Bytes {
				return r.Types[cats[i]].Bytes > r.Types[cats[j]].Bytes
			}
			return cats[i] < cats[j]
		})
		for i, c := range cats {
			if i >= 5 {
				break
			}
			mix = append(mix, fmt.Sprintf("%s %s (%d)", c, human(r.Types[c].Bytes), r.Types[c].Files))
		}
		fmt.Fprintf(&b, "  %s: %d archivos, %s%s — %s\n", r.Label, r.Files, human(r.Bytes), map[bool]string{true: " (parcial)", false: ""}[r.Partial], strings.Join(mix, ", "))
		var tf []string
		for _, f := range r.TopFolders {
			tf = append(tf, fmt.Sprintf("«%s» %s", agentkit.Clean(f.Name, 40), human(f.Bytes)))
		}
		if len(tf) > 0 {
			fmt.Fprintf(&b, "    carpetas más pesadas: %s\n", strings.Join(tf, ", "))
		}
	}
	for _, h := range inv.Hints {
		b.WriteString("  OPTIMIZACIÓN: " + agentkit.Clean(h, 220) + "\n")
	}
	return b.String()
}
