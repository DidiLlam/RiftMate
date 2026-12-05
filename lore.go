package main

// Lore tab: each champion's official story (Riot's Universe site, with the short Data Dragon bio as a fallback)
// and, on top of it, the AI's summary of who they are tied to (enemies, allies, loves, family), searched on the web.

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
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
	Num     int          `json:"num"`
	Name    string       `json:"name"`
	En      string       `json:"en,omitempty"` // the English name, to look up its videos
	Chromas []loreChroma `json:"chromas,omitempty"`
}

type loreChroma struct {
	Name   string   `json:"name"`
	Img    string   `json:"img"`
	Colors []string `json:"colors,omitempty"`
}

type loreInfo struct {
	Key     string     `json:"key,omitempty"` // the champion's number (Data Dragon), for the chromas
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
			Key   string   `json:"key"`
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
		li := &loreInfo{Key: c.Key, Name: c.Name, Title: c.Title, Bio: loreText(c.Lore), Roles: c.Tags, Source: "ddragon"}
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
		if ((cached.Source == "universe" && age < 30*24*time.Hour) || age < 24*time.Hour) && len(cached.Skins) > 0 && cached.Key != "" {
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
			li.Skins, li.Key = dd.Skins, dd.Key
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
	if li.Key != "" {
		loreChromas(li, uloc)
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

func cdBase() string {
	if b := os.Getenv("LT_CD_BASE"); b != "" { // tests
		return b
	}
	return "https://raw.communitydragon.org"
}

// loreChromas: each skin's chromas (colour variants), from CommunityDragon (the game's own data, unpacked);
// Data Dragon only says whether a skin has them.
func loreChromas(li *loreInfo, loc string) {
	var d struct {
		Skins []struct {
			ID      int `json:"id"`
			Chromas []struct {
				Name   string   `json:"name"`
				Path   string   `json:"chromaPath"`
				Colors []string `json:"colors"`
			} `json:"chromas"`
		} `json:"skins"`
	}
	u := fmt.Sprintf("%s/latest/plugins/rcp-be-lol-game-data/global/%s/v1/champions/%s.json", cdBase(), loc, li.Key)
	r, err := loreHTTP.Get(u)
	if err != nil {
		logf("Lore: no he pogut llegir els chromes (%v)", err)
		return
	}
	defer r.Body.Close()
	if r.StatusCode != 200 || json.NewDecoder(io.LimitReader(r.Body, 8<<20)).Decode(&d) != nil {
		logf("Lore: no he pogut llegir els chromes (HTTP %d)", r.StatusCode)
		return
	}
	key := 0
	fmt.Sscan(li.Key, &key)
	by := map[int][]loreChroma{}
	for _, k := range d.Skins {
		for _, c := range k.Chromas {
			p := strings.ToLower(strings.TrimPrefix(c.Path, "/lol-game-data/assets/"))
			if p == "" {
				continue
			}
			by[k.ID-key*1000] = append(by[k.ID-key*1000], loreChroma{Name: c.Name, Img: cdBase() + "/latest/plugins/rcp-be-lol-game-data/global/default/" + p, Colors: c.Colors})
		}
	}
	for i := range li.Skins {
		li.Skins[i].Chromas = by[li.Skins[i].Num]
	}
}

// GET /api/lore/skinvid?champ=Fiora&skin=Royal Guard Fiora: a video of the skin in game, to watch it in the app.
// YouTube's own search first (no AI requests), the AI's web search if that fails; the video is checked
// (exists, can be embedded, its title names the champion) and kept.
func loreSkinVidHandler(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	champ, skin := q.Get("champ"), strings.TrimSpace(q.Get("skin"))
	reply := func(v any) { w.Header().Set("content-type", "application/json"); json.NewEncoder(w).Encode(v) }
	if champ == "" {
		reply(map[string]string{"error": "falta el campió"})
		return
	}
	if skin == "" {
		skin = champ
	}
	file := filepath.Join(loreDir(), "vid_"+loreAlnum.ReplaceAllString(strings.ToLower(skin), "")+".json")
	if b, err := os.ReadFile(file); err == nil {
		var v proVid
		if json.Unmarshal(b, &v) == nil && v.ID != "" {
			reply(v)
			return
		}
	}
	query := skin + " skin spotlight league of legends"
	if strings.EqualFold(skin, champ) {
		query = champ + " classic skin spotlight league of legends"
	}
	try := func(ids []string) (proVid, bool) {
		seen := map[string]bool{}
		for _, id := range ids {
			if seen[id] || len(seen) >= 6 {
				continue
			}
			seen[id] = true
			if v, ok := ytCheck(id, champ); ok {
				return v, true
			}
		}
		return proVid{}, false
	}
	ids := ytSearch(query)
	v, ok := try(ids)
	if !ok {
		logf("Lore: YouTube no ha donat cap vídeo per a %q (%d resultats); ho provo amb la IA", skin, len(ids))
		if c := loadConfig(); c.AIKey != "" {
			if txt, err := gemSearch(c.AIKey, "Search YouTube for a skin spotlight video (in-game showcase) of the League of Legends skin \""+skin+"\" ("+champ+"). Answer only with the real YouTube link you found, never invent one."); err == nil {
				for _, m := range ytID.FindAllStringSubmatch(txt, -1) {
					ids = append(ids, m[1])
				}
				v, ok = try(ids)
			}
		}
	}
	if !ok {
		reply(map[string]string{"error": "no he trobat cap vídeo d'aquesta skin"})
		return
	}
	if b, err := json.Marshal(v); err == nil {
		os.WriteFile(file, b, 0o644)
	}
	logf("Lore: vídeo de %s: %s", skin, v.Title)
	reply(v)
}

// GET /api/lore/factions: each champion's region (Riot's Universe site, all at once), for the map.
func loreFactionsHandler(w http.ResponseWriter, r *http.Request) {
	reply := func(v any) { w.Header().Set("content-type", "application/json"); json.NewEncoder(w).Encode(v) }
	file := filepath.Join(loreDir(), "factions.json")
	var cached struct {
		At    int64             `json:"at"`
		Champ map[string]string `json:"champ"`
	}
	if b, err := os.ReadFile(file); err == nil && json.Unmarshal(b, &cached) == nil && len(cached.Champ) > 50 && time.Since(time.Unix(cached.At, 0)) < 30*24*time.Hour {
		reply(cached)
		return
	}
	base := "https://universe-meeps.leagueoflegends.com"
	if b := os.Getenv("LT_UNIVERSE_BASE"); b != "" {
		base = b
	}
	out := map[string]string{}
	if resp, err := loreHTTP.Get(base + "/v1/en_us/search/index.json"); err == nil {
		var any0 any
		if resp.StatusCode == 200 && json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(&any0) == nil {
			// whatever the shape: every object with a champion slug and a faction slug
			var walk func(v any)
			walk = func(v any) {
				switch t := v.(type) {
				case map[string]any:
					slug, _ := t["slug"].(string)
					fac, _ := t["associated-faction-slug"].(string)
					if slug != "" && fac != "" {
						out[loreAlnum.ReplaceAllString(strings.ToLower(slug), "")] = fac
					}
					for _, x := range t {
						walk(x)
					}
				case []any:
					for _, x := range t {
						walk(x)
					}
				}
			}
			walk(any0)
		}
		resp.Body.Close()
	}
	logf("Lore: regions de %d campions de la web de Riot", len(out))
	if len(out) > 50 {
		cached.At, cached.Champ = time.Now().Unix(), out
		if b, err := json.Marshal(cached); err == nil {
			os.WriteFile(file, b, 0o644)
		}
	} else if len(cached.Champ) > 0 {
		reply(cached)
		return
	}
	reply(map[string]any{"champ": out})
}

// ---------- The Worlds anthems: the music player of the app ----------

type worldsSong struct {
	Year   int    `json:"year"`
	Title  string `json:"title"`
	Artist string `json:"artist"`
	ID     string `json:"id,omitempty"`
	Video  string `json:"video,omitempty"`
}

var worldsSongs = []worldsSong{
	{2014, "Warriors", "Imagine Dragons", "", ""},
	{2015, "Worlds Collide", "Nicki Taylor", "", ""},
	{2016, "Ignite", "Zedd", "", ""},
	{2017, "Legends Never Die", "Against The Current", "", ""},
	{2018, "RISE", "The Glitch Mob, Mako, The Word Alive", "", ""},
	{2019, "Phoenix", "Cailin Russo, Chrissy Costanza", "", ""},
	{2020, "Take Over", "Jeremy McKinnon, MAX, Henry", "", ""},
	{2021, "Burn It All Down", "PVRIS", "", ""},
	{2022, "STAR WALKIN'", "Lil Nas X", "", ""},
	{2023, "GODS", "NewJeans", "", ""},
	{2024, "Heavy Is the Crown", "Linkin Park", "", ""},
	{2025, "Sacrifice", "G.E.M.", "", ""},
	{2026, "Know My Name", "True Damage", "", ""},
}

var worldsMu sync.Mutex

// ytSearch: the video ids of a YouTube search, in order (YouTube's own page; no AI requests)
func ytSearch(query string) []string {
	req, _ := http.NewRequest("GET", ytBase()+"/results?search_query="+url.QueryEscape(query), nil)
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0 Safari/537.36")
	req.Header.Set("Accept-Language", "en-US,en;q=0.8")
	req.AddCookie(&http.Cookie{Name: "SOCS", Value: "CAI"}) // past the EU consent page
	req.AddCookie(&http.Cookie{Name: "CONSENT", Value: "YES+1"})
	resp, err := loreHTTP.Do(req)
	if err != nil {
		return nil
	}
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	resp.Body.Close()
	var ids []string
	seen := map[string]bool{}
	for _, m := range regexp.MustCompile(`"videoId":"([A-Za-z0-9_-]{11})"`).FindAllStringSubmatch(string(b), 30) {
		if !seen[m[1]] {
			seen[m[1]] = true
			ids = append(ids, m[1])
		}
	}
	return ids
}

// GET /api/worlds: the anthems with their official video (looked up once on YouTube, checked and kept)
func worldsHandler(w http.ResponseWriter, r *http.Request) {
	worldsMu.Lock()
	defer worldsMu.Unlock()
	file := filepath.Join(loreDir(), "worlds.json")
	known := map[int]worldsSong{}
	if b, err := os.ReadFile(file); err == nil {
		var old []worldsSong
		if json.Unmarshal(b, &old) == nil {
			for _, s := range old {
				if s.ID != "" {
					known[s.Year] = s
				}
			}
		}
	}
	out := make([]worldsSong, len(worldsSongs))
	var wg sync.WaitGroup
	for i, s := range worldsSongs {
		if k, ok := known[s.Year]; ok && k.Title == s.Title {
			out[i] = k
			continue
		}
		out[i] = s
		wg.Add(1)
		go func(i int, s worldsSong) {
			defer wg.Done()
			ids := ytSearch(fmt.Sprintf("%s %s Worlds %d League of Legends official music video", s.Title, s.Artist, s.Year))
			var first *proVid
			for n, id := range ids {
				if n >= 6 {
					break
				}
				v, ok := ytCheck(id, s.Title)
				if !ok {
					continue
				}
				if strings.EqualFold(v.Author, "League of Legends") { // Riot's own channel first
					first = &v
					break
				}
				if first == nil {
					vv := v
					first = &vv
				}
			}
			if first != nil {
				out[i].ID, out[i].Video = first.ID, first.Title
			}
		}(i, s)
	}
	wg.Wait()
	// the ones YouTube's search didn't give (it may answer with its consent page): one question to the AI for all
	var missing []string
	for _, x := range out {
		if x.ID == "" {
			missing = append(missing, fmt.Sprintf("%d: \"%s\" by %s", x.Year, x.Title, x.Artist))
		}
	}
	if len(missing) > 0 {
		logf("Música: YouTube no ha donat %d cançons; les busco amb la IA", len(missing))
		if c := loadConfig(); c.AIKey != "" {
			txt, err := gemSearch(c.AIKey, "Search YouTube for the official music video (League of Legends channel if possible) of these League of Legends Worlds anthems:\n"+strings.Join(missing, "\n")+"\nAnswer only with JSON, no other text: {\"2017\":\"https://www.youtube.com/watch?v=...\"}. Only real links you found, never invented.")
			if err != nil {
				logf("Música: la IA no ha pogut buscar (%v)", err)
			}
			var m map[string]string
			if f := regexp.MustCompile(`(?s)\{.*\}`).FindString(txt); f != "" {
				json.Unmarshal([]byte(f), &m)
			}
			for i := range out {
				if out[i].ID != "" {
					continue
				}
				if id := ytID.FindStringSubmatch(m[fmt.Sprint(out[i].Year)]); id != nil {
					if v, ok := ytCheck(id[1], out[i].Title); ok {
						out[i].ID, out[i].Video = v.ID, v.Title
					}
				}
			}
		}
	}
	found := 0
	for _, s := range out {
		if s.ID != "" {
			found++
		}
	}
	if len(known) < len(out) {
		logf("Música: %d de %d cançons dels Mundials trobades", found, len(out))
	}
	if b, err := json.Marshal(out); err == nil {
		os.WriteFile(file, b, 0o644)
	}
	w.Header().Set("content-type", "application/json")
	json.NewEncoder(w).Encode(out)
}

// ytSearchTitled: like ytSearch, with each video's title (YouTube's results page, no AI quota)
func ytSearchTitled(query string, max int) []proVid {
	req, _ := http.NewRequest("GET", ytBase()+"/results?search_query="+url.QueryEscape(query), nil)
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0 Safari/537.36")
	req.Header.Set("Accept-Language", "en-US,en;q=0.8")
	req.AddCookie(&http.Cookie{Name: "SOCS", Value: "CAI"})
	req.AddCookie(&http.Cookie{Name: "CONSENT", Value: "YES+1"})
	resp, err := loreHTTP.Do(req)
	if err != nil {
		return nil
	}
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	resp.Body.Close()
	var out []proVid
	seen := map[string]bool{}
	page := string(b)
	idRe := regexp.MustCompile(`"videoRenderer":\{"videoId":"([A-Za-z0-9_-]{11})"`)
	titleRe := regexp.MustCompile(`"title":\{"runs":\[\{"text":"((?:[^"\\]|\\.)*)"`)
	locs := idRe.FindAllStringSubmatchIndex(page, 40)
	for i, l := range locs {
		id := page[l[2]:l[3]]
		end := len(page)
		if i+1 < len(locs) {
			end = locs[i+1][0]
		}
		if end-l[1] > 6000 {
			end = l[1] + 6000
		}
		m := titleRe.FindStringSubmatch(page[l[1]:end])
		if m == nil || seen[id] {
			continue
		}
		seen[id] = true
		var t string
		if json.Unmarshal([]byte(`"`+m[1]+`"`), &t) != nil {
			t = m[1]
		}
		out = append(out, proVid{ID: id, Title: t})
		if len(out) >= max {
			break
		}
	}
	return out
}
