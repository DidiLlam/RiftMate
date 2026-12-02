package main

// Lore tab: each champion's official story (Riot's Universe site, with the short Data Dragon bio as a fallback)
// and, on top of it, the AI's summary of who they are tied to (enemies, allies, loves, family), searched on the web.

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

type loreRel struct {
	Slug  string `json:"slug"`
	Name  string `json:"name"`
	Title string `json:"title,omitempty"`
}

type loreSkin struct {
	Num  int    `json:"num"`
	Name string `json:"name"`
	En   string `json:"en,omitempty"` // the English name, to look up its videos
}

type loreInfo struct {
	Name    string     `json:"name"`
	Title   string     `json:"title"`
	Quote   string     `json:"quote,omitempty"`
	QuoteBy string     `json:"quote_by,omitempty"`
	Faction string     `json:"faction,omitempty"`
	Races   []string   `json:"races,omitempty"`
	Roles   []string   `json:"roles,omitempty"`
	Bio     []string   `json:"bio"` // paragraphs
	Related []loreRel  `json:"related,omitempty"`
	Skins   []loreSkin `json:"skins,omitempty"`
	Source  string     `json:"source"`
	URL     string     `json:"url,omitempty"`
	At      int64      `json:"at"`
	Error   string     `json:"error,omitempty"`
}

type loreLink struct {
	Champ string `json:"champ"`
	Kind  string `json:"kind"` // enemic, aliat, amor, família, rival, mestre, deixeble...
	Text  string `json:"text"`
}

type loreLinks struct {
	Links []loreLink `json:"links"`
	At    int64      `json:"at"`
	Error string     `json:"error,omitempty"`
}

var (
	loreMu    sync.Mutex
	loreBusy  = map[string]bool{}
	loreHTTP  = &http.Client{Timeout: 20 * time.Second}
	loreAlnum = regexp.MustCompile(`[^a-z0-9]`)
	loreTags  = regexp.MustCompile(`<[^>]+>`)
)

func loreDir() string {
	d := filepath.Join(filepath.Dir(dataDir()), "lore")
	os.MkdirAll(d, 0o755)
	return d
}

func loreLoc(lang string) (universe, dd string) {
	if lang == "en" {
		return "en_us", "en_US"
	}
	return "es_es", "es_ES" // Riot has no Catalan: Spanish for Catalan and Spanish
}

// the Universe site's slug: the name in lowercase letters ("Kai'Sa" kaisa, "Dr. Mundo" drmundo, "Nunu & Willump" nunu)
func loreSlugs(name, id string) []string {
	out, seen := []string{}, map[string]bool{}
	add := func(s string) {
		s = loreAlnum.ReplaceAllString(strings.ToLower(s), "")
		if s != "" && !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	add(name)
	add(strings.Fields(name + " x")[0])
	add(id)
	if strings.EqualFold(id, "MonkeyKing") {
		add("wukong")
	}
	return out
}

func loreText(html string) []string {
	html = strings.NewReplacer("</p>", "\n", "<br>", "\n", "<br/>", "\n", "<br />", "\n", "&nbsp;", " ", "&amp;", "&", "&quot;", "\"", "&#39;", "'", "&lt;", "<", "&gt;", ">").Replace(html)
	html = loreTags.ReplaceAllString(html, "")
	var out []string
	for _, p := range strings.Split(html, "\n") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func loreUniverse(slug, loc string) (*loreInfo, error) {
	base := "https://universe-meeps.leagueoflegends.com"
	if b := os.Getenv("LT_UNIVERSE_BASE"); b != "" { // tests
		base = b
	}
	u := fmt.Sprintf("%s/v1/%s/champions/%s/index.json", base, loc, slug)
	r, err := loreHTTP.Get(u)
	if err != nil {
		return nil, err
	}
	defer r.Body.Close()
	if r.StatusCode != 200 {
		return nil, fmt.Errorf("HTTP %d", r.StatusCode)
	}
	b, _ := io.ReadAll(io.LimitReader(r.Body, 4<<20))
	var d struct {
		Champion struct {
			Name    string `json:"name"`
			Title   string `json:"title"`
			Faction string `json:"associated-faction-slug"`
			Races   []struct {
				Name string `json:"name"`
			} `json:"races"`
			Roles []struct {
				Name string `json:"name"`
			} `json:"roles"`
			Biography struct {
				Full    string `json:"full"`
				Short   string `json:"short"`
				Quote   string `json:"quote"`
				QuoteBy string `json:"quote-author"`
			} `json:"biography"`
		} `json:"champion"`
		Related []struct {
			Slug  string `json:"slug"`
			Name  string `json:"name"`
			Title string `json:"title"`
		} `json:"related-champions"`
	}
	if err := json.Unmarshal(b, &d); err != nil {
		return nil, err
	}
	c := d.Champion
	bio := loreText(c.Biography.Full)
	if len(bio) == 0 {
		bio = loreText(c.Biography.Short)
	}
	if c.Name == "" || len(bio) == 0 {
		return nil, fmt.Errorf("sense biografia")
	}
	li := &loreInfo{Name: c.Name, Title: c.Title, Quote: strings.TrimSpace(loreTags.ReplaceAllString(c.Biography.Quote, "")), QuoteBy: c.Biography.QuoteBy,
		Faction: c.Faction, Bio: bio, Source: "universe", URL: fmt.Sprintf("https://universe.leagueoflegends.com/%s%s/champion/%s/", loc[:3], strings.ToUpper(loc[3:]), slug)}
	for _, x := range c.Races {
		li.Races = append(li.Races, x.Name)
	}
	for _, x := range c.Roles {
		li.Roles = append(li.Roles, x.Name)
	}
	for _, x := range d.Related {
		if x.Slug != "" && x.Slug != slug {
			li.Related = append(li.Related, loreRel{Slug: x.Slug, Name: x.Name, Title: x.Title})
		}
	}
	return li, nil
}

// the short bio of Data Dragon, when the Universe site doesn't answer
func loreDD(id, loc string) (*loreInfo, error) {
	var vs []string
	if err := ddGet("/api/versions.json", &vs); err != nil || len(vs) == 0 {
		return nil, fmt.Errorf("versions: %v", err)
	}
	var d struct {
		Data map[string]struct {
			Name  string   `json:"name"`
			Title string   `json:"title"`
			Lore  string   `json:"lore"`
			Tags  []string `json:"tags"`
			Skins []struct {
				Num  int    `json:"num"`
				Name string `json:"name"`
			} `json:"skins"`
		} `json:"data"`
	}
	if err := ddGet(fmt.Sprintf("/cdn/%s/data/%s/champion/%s.json", vs[0], loc, id), &d); err != nil {
		return nil, err
	}
	for _, c := range d.Data {
		li := &loreInfo{Name: c.Name, Title: c.Title, Bio: loreText(c.Lore), Roles: c.Tags, Source: "ddragon"}
		for _, k := range c.Skins {
			if k.Name == "default" {
				k.Name = c.Name
			}
			li.Skins = append(li.Skins, loreSkin{Num: k.Num, Name: k.Name})
		}
		return li, nil
	}
	return nil, fmt.Errorf("no trobat")
}

// GET /api/lore?name=Kai'Sa&id=Kaisa&lang=ca|es|en
func loreHandler(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	name, id, lang := q.Get("name"), q.Get("id"), q.Get("lang")
	reply := func(v any) { w.Header().Set("content-type", "application/json"); json.NewEncoder(w).Encode(v) }
	if name == "" {
		reply(loreInfo{Error: "falta el campió"})
		return
	}
	if id == "" {
		id = name
	}
	uloc, dloc := loreLoc(lang)
	file := filepath.Join(loreDir(), uloc+"_"+loreAlnum.ReplaceAllString(strings.ToLower(id), "")+".json")
	var cached loreInfo
	if b, err := os.ReadFile(file); err == nil && json.Unmarshal(b, &cached) == nil && len(cached.Bio) > 0 {
		// the official story barely changes: a month; the short fallback, a day (the Universe site may answer later)
		age := time.Since(time.Unix(cached.At, 0))
		if ((cached.Source == "universe" && age < 30*24*time.Hour) || age < 24*time.Hour) && len(cached.Skins) > 0 {
			reply(cached)
			return
		}
	}
	var li *loreInfo
	var err error
	for _, s := range loreSlugs(name, id) {
		if li, err = loreUniverse(s, uloc); err == nil {
			break
		}
	}
	if li != nil { // the skins come from Data Dragon
		if dd, err := loreDD(id, dloc); err == nil {
			li.Skins = dd.Skins
		}
	}
	if li == nil {
		logf("Lore: la web de Riot no respon per a %s (%v); faig servir la biografia curta", name, err)
		if li, err = loreDD(id, dloc); err != nil {
			if len(cached.Bio) > 0 {
				reply(cached)
				return
			}
			reply(loreInfo{Error: "no he pogut llegir la història (" + err.Error() + ")"})
			return
		}
	}
	if dloc != "en_US" && len(li.Skins) > 0 {
		if en, err := loreDD(id, "en_US"); err == nil {
			names := map[int]string{}
			for _, k := range en.Skins {
				names[k.Num] = k.Name
			}
			for i := range li.Skins {
				li.Skins[i].En = names[li.Skins[i].Num]
			}
		}
	}
	li.At = time.Now().Unix()
	if b, err := json.Marshal(li); err == nil {
		os.WriteFile(file, b, 0o644)
	}
	reply(li)
}

// GET /api/lore/links?name=Kai'Sa&lang=ca[&related=Kassadin,Malzahar]: the AI's summary of the champion's ties,
// searched on the web (official lore first). Kept for good once found: the lore doesn't change every week.
func loreLinksHandler(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	name, lang := q.Get("name"), q.Get("lang")
	reply := func(v loreLinks) { w.Header().Set("content-type", "application/json"); json.NewEncoder(w).Encode(v) }
	if name == "" {
		reply(loreLinks{Error: "falta el campió"})
		return
	}
	if lang != "es" && lang != "en" {
		lang = "ca"
	}
	file := filepath.Join(loreDir(), "links_"+lang+"_"+loreAlnum.ReplaceAllString(strings.ToLower(name), "")+".json")
	if b, err := os.ReadFile(file); err == nil {
		var c loreLinks
		if json.Unmarshal(b, &c) == nil && len(c.Links) > 0 {
			reply(c)
			return
		}
	}
	c := loadConfig()
	if c.AIKey == "" {
		reply(loreLinks{Error: "Per explicar les relacions cal la clau de la IA (Ajustos)."})
		return
	}
	loreMu.Lock()
	if loreBusy[file] {
		loreMu.Unlock()
		reply(loreLinks{Error: "busy"})
		return
	}
	loreBusy[file] = true
	loreMu.Unlock()
	defer func() { loreMu.Lock(); delete(loreBusy, file); loreMu.Unlock() }()
	language := map[string]string{"ca": "català", "es": "castellano", "en": "English"}[lang]
	kinds := map[string]string{"ca": "enemic, rival, aliat, amor, família, mestre, deixeble, amic", "es": "enemigo, rival, aliado, amor, familia, maestro, discípulo, amigo", "en": "enemy, rival, ally, love, family, mentor, student, friend"}[lang]
	hint := ""
	if rel := strings.TrimSpace(q.Get("related")); rel != "" {
		hint = "\nRiot's official site lists these related champions: " + rel + "."
	}
	prompt := fmt.Sprintf(`League of Legends lore. Search the web for the official lore of the champion %s (universe.leagueoflegends.com, the official League of Legends wiki) and list the champions they are tied to in the CURRENT official lore: enemies, rivals, allies, loves, family, mentors, students, friends.%s
Rules: only ties stated in official lore (bios, short stories, comics, cinematics); no fan theories, no ties from alternate universes (skins). If a tie is only hinted, say so. Most important first, at most 10.
Answer ONLY with JSON, no markdown: {"links":[{"champ":"exact champion name","kind":"one of: %s","text":"one or two sentences in %s explaining the tie"}]}`, name, hint, kinds, language)
	out, err := gemSearch(c.AIKey, prompt)
	if err != nil {
		msg := "no he pogut preguntar a la IA (" + err.Error() + ")"
		if err == errQuota {
			msg = "la IA no té més peticions avui; torna-ho a provar demà"
		}
		reply(loreLinks{Error: msg})
		return
	}
	var res loreLinks
	if m := regexp.MustCompile(`(?s)\{.*\}`).FindString(out); m != "" {
		json.Unmarshal([]byte(m), &res)
	}
	if len(res.Links) == 0 {
		logf("Lore: la IA no ha donat relacions per a %s: %.200s", name, out)
		reply(loreLinks{Error: "la IA no ha trobat relacions clares"})
		return
	}
	res.At = time.Now().Unix()
	if b, err := json.Marshal(res); err == nil {
		os.WriteFile(file, b, 0o644)
	}
	logf("Lore: relacions de %s (%d)", name, len(res.Links))
	reply(res)
}
