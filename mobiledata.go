package main

// What the phone app shows besides the champion select: your rank, the day, your games and their reports, your
// guides, the shared Best plays, your friends and the study link. The app asks through the relay
// ({"a":"get","w":"home"}); the answer goes back on "<topic>-s": in the message itself when it's small, as a file
// (an ntfy attachment, kept 3 hours) when it isn't.

import (
	"bytes"
	"compress/gzip"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

// the reports of your games (newest first), as maps
func mobileReports(n int) []map[string]any {
	out := []map[string]any{}
	for _, raw := range history() {
		var r map[string]any
		if json.Unmarshal(raw, &r) != nil || r["error"] != nil {
			continue
		}
		out = append(out, r)
		if n > 0 && len(out) >= n {
			break
		}
	}
	return out
}

// mobileSummary: one game in a few fields (the list)
func mobileSummary(r map[string]any) map[string]any {
	s := map[string]any{}
	for _, k := range []string{"date", "champion", "opponent", "result", "kda", "role", "duration", "kp", "acct", "queue_id"} {
		if v, ok := r[k]; ok {
			s[k] = v
		}
	}
	if cr, ok := r["cs_rate"].(map[string]any); ok {
		s["csm"] = cr["final"]
	}
	if lp, ok := r["lp"].(map[string]any); ok {
		s["lp"] = map[string]any{"delta": lp["delta"], "queue": lp["queue"]}
	}
	if n := loadNotes()[fmt.Sprint(r["date"])]; n != "" {
		s["note"] = n
	}
	s["id"] = ddIDByName(fmt.Sprint(r["champion"]))
	s["oid"] = ddIDByName(fmt.Sprint(r["opponent"]))
	return s
}

func localGet(path string) []byte {
	r, err := (&http.Client{Timeout: 60 * time.Second}).Get(fmt.Sprintf("http://127.0.0.1:%d%s", port, path))
	if err != nil {
		return nil
	}
	defer r.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(r.Body, 8<<20))
	return b
}

// the guide of a champion for the phone: the Challengers' numbers and build (Data Dragon id) and the AI guide
// already made on the computer (the newest patch)
func mobileGuide(champ string) map[string]any {
	out := map[string]any{"champ": champ}
	b := loadBench()
	for ch, gs := range b.Games {
		if strings.EqualFold(ch, champ) && len(gs) >= 5 {
			out["bench"] = summarize(ch, gs)
		}
	}
	dir := filepath.Join(filepath.Dir(profileFile("x")), "guies")
	if es, err := os.ReadDir(dir); err == nil {
		var best string
		var bestT time.Time
		for _, e := range es {
			if strings.HasPrefix(strings.ToLower(e.Name()), strings.ToLower(champ)+"-") {
				if fi, err := e.Info(); err == nil && fi.ModTime().After(bestT) {
					best, bestT = e.Name(), fi.ModTime()
				}
			}
		}
		if best != "" {
			if g, err := os.ReadFile(filepath.Join(dir, best)); err == nil {
				out["ai"] = json.RawMessage(g)
			}
		}
	}
	out["vids"] = mobileVids(champ)
	// a champion you've never opened on the PC: the guide is made now, the same way (the AI, from Riot's kit)
	if out["ai"] == nil && loadConfig().AIKey != "" {
		if kit := champKit(champ); kit != "" {
			name := champ
			championByKey(1)
			ddChampMu.Lock()
			for _, c := range ddChamps {
				if strings.EqualFold(c.ID, champ) {
					name = c.Name
				}
			}
			ddChampMu.Unlock()
			body, _ := json.Marshal(map[string]string{"Champ": champ, "Name": name, "Patch": dataDragonVersion(), "Kit": kit})
			cl := &http.Client{Timeout: 65 * time.Second}
			if r, err := cl.Post(fmt.Sprintf("http://127.0.0.1:%d/api/guideai", port), "application/json", bytes.NewReader(body)); err == nil {
				g, _ := io.ReadAll(io.LimitReader(r.Body, 1<<20))
				r.Body.Close()
				if json.Valid(g) {
					out["ai"] = json.RawMessage(g)
					logf("App del mòbil: guia de %s feta per al mòbil", name)
				}
			}
		}
	}
	return out
}

// mobileData: the answer to one question of the app
func mobileData(w, q string) any {
	switch w {
	case "home":
		reps := mobileReports(120)
		games := []map[string]any{}
		lp := []map[string]any{}
		for i, r := range reps {
			if i < 12 {
				games = append(games, mobileSummary(r))
			}
			if l, ok := r["lp"].(map[string]any); ok && l["queue"] == "RANKED_SOLO_5x5" && len(lp) < 60 {
				lp = append(lp, map[string]any{"date": r["date"], "d": l["delta"], "acct": r["acct"]})
			}
		}
		// the rank asks Riot: never more than 15 s (the phone gives up at 45)
		rc := make(chan []byte, 1)
		go func() { rc <- rankJSON(false) }()
		var rk []byte
		select {
		case rk = <-rc:
		case <-time.After(15 * time.Second):
			logf("App del mòbil: Riot triga a donar el rang; envio la resta")
		}
		if !json.Valid(rk) {
			rk = []byte("null")
		}
		return map[string]any{"rank": json.RawMessage(rk), "games": games, "lp": lp, "today": time.Now().Format("2006-01-02"), "keys": mobileKeys()}
	case "meta": // the top of your server, by position (the PC reads it; the phone only shows it)
		pos := q
		if pos == "" {
			pos = "MIDDLE"
		}
		return json.RawMessage(localGet("/api/meta?pos=" + pos))
	case "matches": // the history as on the PC (every queue, a scoreboard each), and the LP of each Solo/Duo game
		start, _ := strconv.Atoi(q)
		raw, err := matchesJSON(start, 10)
		if err != nil {
			return map[string]any{"error": err.Error()}
		}
		lp, rep := map[string]any{}, map[string]any{}
		for _, r := range mobileReports(200) {
			mp, _ := r["map"].(map[string]any)
			id, _ := mp["match_id"].(string)
			if id == "" {
				continue
			}
			rep[id] = r["date"]
			if l, ok := r["lp"].(map[string]any); ok {
				lp[id] = l["delta"]
			}
		}
		out := map[string]any{"m": json.RawMessage(raw), "lp": lp, "rep": rep, "ver": dataDragonVersion(), "keys": mobileKeys()}
		if start == 0 { // the top of the page: your rank and the LP of your last Solo/Duo games (the chart)
			series := []map[string]any{}
			for _, r := range mobileReports(200) {
				if l, ok := r["lp"].(map[string]any); ok && l["queue"] == "RANKED_SOLO_5x5" && len(series) < 15 {
					series = append(series, map[string]any{"date": r["date"], "c": r["champion"], "d": l["delta"], "acct": r["acct"]})
				}
			}
			out["series"] = series
			if rk := rankJSON(false); json.Valid(rk) {
				out["rank"] = json.RawMessage(rk)
			}
		}
		return out
	case "board": // one game's scoreboard with every player's rank (as when you open it on the PC)
		b, err := ranksForMatch(q)
		if err != nil {
			return map[string]any{"error": err.Error()}
		}
		return json.RawMessage(b)
	case "hist":
		out := []map[string]any{}
		for _, r := range mobileReports(80) {
			out = append(out, mobileSummary(r))
		}
		return out
	case "report":
		for _, r := range mobileReports(0) {
			if r["date"] == q {
				r["note"] = loadNotes()[q]
				return r
			}
		}
		return map[string]any{"error": "no trobo aquesta partida"}
	case "guides": // your champions: the ones you're learning and the ones you play most
		seen, list := map[string]bool{}, []string{}
		add := func(c string) {
			if c != "" && !seen[strings.ToLower(c)] {
				seen[strings.ToLower(c)] = true
				list = append(list, c)
			}
		}
		for _, c := range learnList() {
			add(c)
		}
		cnt := map[string]int{}
		for _, r := range mobileReports(150) {
			if c := ddIDByName(fmt.Sprint(r["champion"])); c != "" {
				cnt[c]++
			}
		}
		type kv struct {
			c string
			n int
		}
		var kvs []kv
		for c, n := range cnt {
			kvs = append(kvs, kv{c, n})
		}
		sort.Slice(kvs, func(i, j int) bool { return kvs[i].n > kvs[j].n })
		for _, x := range kvs {
			add(x.c)
		}
		if len(list) > 16 {
			list = list[:16]
		}
		return map[string]any{"champs": list}
	case "guide":
		return mobileGuide(q)
	case "friends":
		var f map[string]any
		json.Unmarshal(orJSON(localGet("/api/friends")), &f)
		if f == nil {
			f = map[string]any{}
		}
		f["live"] = friendsLive()
		return f
	case "plays": // your own best plays (the ones over the bar), and the shared ranking if you take part
		var mine struct {
			Pending int    `json:"pending"`
			Plays   []Play `json:"plays"`
			On      bool   `json:"on"`
		}
		json.Unmarshal(localGet("/api/plays"), &mine)
		for i := range mine.Plays {
			mine.Plays[i].Champ = ddIDByName(mine.Plays[i].Champ)
		}
		out := map[string]any{"mine": mine.Plays, "pending": mine.Pending, "on": mine.On, "ranking": json.RawMessage(orJSON(localGet("/api/ranking")))}
		// the videos are watched straight from Google Drive: the shared folder, and the Google key that reads it
		// (a key only for the Drive API; it goes end-to-end encrypted, to your own phone)
		if pc := playsLoadCfg(); pc.DriveFolder != "" && pc.DriveKey != "" {
			out["drive"] = map[string]string{"folder": pc.DriveFolder, "key": pc.DriveKey}
		}
		return out
	case "ranking":
		return json.RawMessage(orJSON(localGet("/api/ranking")))
	case "study":
		c := studyLoad()
		if len(c.Code) == 8 {
			return map[string]any{"url": studyPage + "#" + c.Code, "code": c.Code[:4] + "-" + c.Code[4:]}
		}
		return map[string]any{"url": studyPage}
	}
	return map[string]any{"error": "no sé què és " + w}
}

func orJSON(b []byte) []byte {
	if len(b) == 0 || !json.Valid(b) {
		return []byte(`{"error":"l'ordinador no ho ha pogut llegir"}`)
	}
	return b
}

// qpSendData: the answer on "<topic>-s"; big ones as a file
// qpSendData: the answer to the phone, gzip'd and in pieces small enough to be plain relay messages (no
// attachments: one thing less that can fail on the way, and the phone reads them as they come)
func qpSendData(topic, w, id string, v any) {
	body, _ := json.Marshal(v)
	var zb bytes.Buffer
	zw := gzip.NewWriter(&zb)
	zw.Write(body)
	zw.Close()
	enc := base64.StdEncoding.EncodeToString(zb.Bytes())
	const piece = 3200
	n := (len(enc) + piece - 1) / piece
	if n == 0 {
		n = 1
	}
	t0 := time.Now()
	if mqttUp.Load() { // MQTT takes it in one message; by ntfy as well only if the phone came that way
		msg, _ := json.Marshal(map[string]any{"t": "data", "w": w, "id": id, "z": 1, "i": 0, "n": 1, "c": enc})
		if mqttSend(topic, "s", msg) == nil {
			logf("App del mòbil: %s enviat per MQTT (%d KB, %d ms)", w, len(body)/1024, time.Since(t0).Milliseconds())
			if phoneVia() == "mqtt" {
				return
			}
		}
	}
	for i := 0; i < n; i++ {
		part := enc[i*piece : min(len(enc), (i+1)*piece)]
		msg, _ := json.Marshal(map[string]any{"t": "data", "w": w, "id": id, "z": 1, "i": i, "n": n, "c": part})
		if err := qpPost(topic+"-s", msg); err != nil {
			logf("App del mòbil: no he pogut enviar %s (tros %d de %d: %v)", w, i+1, n, err)
			return
		}
	}
	logf("App del mòbil: %s enviat (%d KB, %d trossos, %d ms)", w, len(body)/1024, n, time.Since(t0).Milliseconds())
}

// qpPost: one message to the relay; waits and retries once if it says "too many" (ntfy's per-visitor limit)
func qpPost(topic string, msg []byte) error {
	if time.Now().Unix()-relayFullAt.Load() < 600 { // ntfy said "no more today" a moment ago: don't insist
		return fmt.Errorf("HTTP 429")
	}
	cl := &http.Client{Timeout: 30 * time.Second}
	for try := 0; ; try++ {
		r, err := cl.Post(duoBase()+"/"+topic, "text/plain", bytes.NewReader(msg))
		if err != nil {
			return err
		}
		io.Copy(io.Discard, r.Body)
		r.Body.Close()
		if r.StatusCode == 200 {
			return nil
		}
		// the burst limit says to wait a few seconds; the daily one, hours: only the first is worth waiting for
		if ra, _ := strconv.Atoi(r.Header.Get("Retry-After")); r.StatusCode == 429 && try == 0 && ra > 0 && ra <= 10 {
			time.Sleep(time.Duration(ra) * time.Second)
			continue
		}
		relayRefused(r.StatusCode, "la resposta")
		return fmt.Errorf("HTTP %d", r.StatusCode)
	}
}

// ddIDByName: Data Dragon's id of a champion from its name ("Kai'Sa" -> "Kaisa", "LeBlanc" -> "Leblanc"), or ""
func ddIDByName(name string) string {
	norm := func(x string) string {
		var b strings.Builder
		for _, r := range strings.ToLower(x) {
			if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
				b.WriteRune(r)
			}
		}
		return b.String()
	}
	n := norm(name)
	if n == "" {
		return ""
	}
	championByKey(1)
	ddChampMu.Lock()
	defer ddChampMu.Unlock()
	for _, c := range ddChamps {
		if norm(c.Name) == n || norm(c.ID) == n {
			return c.ID
		}
	}
	return ""
}

// ---- your friends right now (the League client's friend list) and a notification when one finishes a game ----

type lcuFriend struct {
	GameName     string `json:"gameName"`
	GameTag      string `json:"gameTag"`
	Availability string `json:"availability"`
	Lol          struct {
		GameStatus    string `json:"gameStatus"`
		ChampionID    string `json:"championId"`
		GameQueueType string `json:"gameQueueType"`
		TimeStamp     string `json:"timeStamp"`
	} `json:"lol"`
}

// friendsLive: the friends you follow in the app (Friends tab), with what they're doing now
func friendsLive() []map[string]any {
	var all []lcuFriend
	if code, err := lcuGet("/lol-chat/v1/friends", &all); err != nil || code != 200 {
		return nil
	}
	frMu.Lock()
	list := append([]string{}, friendsLoad().List...)
	frMu.Unlock()
	out := []map[string]any{}
	for _, id := range list {
		for _, f := range all {
			if !strings.EqualFold(f.GameName+"#"+f.GameTag, id) {
				continue
			}
			m := map[string]any{"id": id, "status": friendStatus(f)}
			if k := 0; f.Lol.ChampionID != "" {
				fmt.Sscan(f.Lol.ChampionID, &k)
				if k > 0 {
					m["champ"] = championByKey(k).Name
				}
			}
			out = append(out, m)
		}
	}
	return out
}

// "game", "select", "queue", "online" or "offline"
func friendStatus(f lcuFriend) string {
	switch {
	case f.Availability == "offline" || f.Availability == "mobile":
		return "offline"
	case f.Lol.GameStatus == "inGame":
		return "game"
	case f.Lol.GameStatus == "championSelect":
		return "select"
	case f.Lol.GameStatus == "inQueue":
		return "queue"
	}
	return "online"
}

// friendsWatch: when a friend you follow finishes a game, a notification on the phone with how it went
func friendsWatch() {
	prev := map[string]string{}
	for {
		time.Sleep(30 * time.Second)
		c := qpLoad()
		if !c.On {
			continue
		}
		for _, f := range friendsLive() {
			id, st := f["id"].(string), f["status"].(string)
			if prev[id] == "game" && st != "game" {
				go friendFinished(c.Topic, id)
			}
			prev[id] = st
		}
	}
}

func friendFinished(topic, id string) {
	time.Sleep(2 * time.Minute) // Riot's match data comes a little after the game
	friendsRefresh(true)
	frMu.Lock()
	row, ok := friendsLoad().Rows[id]
	frMu.Unlock()
	name := strings.SplitN(id, "#", 2)[0]
	body := "Ha acabat la partida."
	if ok && len(row.Games) > 0 {
		g := row.Games[0]
		for _, x := range row.Games { // the newest
			if x.Start > g.Start {
				g = x
			}
		}
		res := "ha perdut"
		if g.Win {
			res = "ha guanyat"
		}
		body = fmt.Sprintf("%s amb %s, %d/%d/%d.", res, g.Champ, g.K, g.D, g.A)
	}
	qpNotify(topic, name, body, 3, "", "friend")
	logf("App del mòbil: %s ha acabat la partida (avís enviat)", name)
}

var relayFullLogged, relayFullAt atomic.Int64

// relayRefused: says in the log why ntfy.sh didn't take a message; the daily limit, once an hour (not every message)
func relayRefused(code int, what string) {
	if code != 429 {
		logf("Relé: no ha acceptat %s (HTTP %d)", what, code)
		return
	}
	relayFullAt.Store(time.Now().Unix())
	if time.Now().Unix()-relayFullLogged.Load() > 3600 {
		relayFullLogged.Store(time.Now().Unix())
		logf("Relé: ntfy.sh no accepta més missatges d'aquest ordinador ara mateix (HTTP 429). El servei gratuït en deixa 250 al dia per connexió: fins que es renovi, el mòbil no rebrà res del PC")
	}
}

// mobileVids: videos of a champion for the app's guide: a guide, pro games and plays, from YouTube's own search
// (no AI quota), kept for three days; the pro videos the AI already found on the PC come first
func mobileVids(champ string) map[string][]proVid {
	file := profileFile("videos_mobil_" + regexp.MustCompile(`[^A-Za-z0-9]`).ReplaceAllString(champ, "") + ".json")
	var c struct {
		At   int64               `json:"at"`
		Vids map[string][]proVid `json:"vids"`
	}
	if b, err := os.ReadFile(file); err == nil && json.Unmarshal(b, &c) == nil && time.Since(time.Unix(c.At, 0)) < 72*time.Hour && len(c.Vids) > 0 {
		return c.Vids
	}
	name := champ
	championByKey(1)
	ddChampMu.Lock()
	for _, x := range ddChamps {
		if strings.EqualFold(x.ID, champ) {
			name = x.Name
		}
	}
	ddChampMu.Unlock()
	year := time.Now().Year()
	vids := map[string][]proVid{}
	var pv proVids
	if b, err := os.ReadFile(proVidsFile(champ)); err == nil && json.Unmarshal(b, &pv) == nil {
		for _, v := range pv.Vids {
			k := v.Kind
			if k == "" {
				k = "proview"
			}
			vids[k] = append(vids[k], v)
		}
	}
	for k, q := range map[string]string{"guide": fmt.Sprintf("%s guide %d league of legends", name, year), "proview": fmt.Sprintf("%s challenger gameplay %d", name, year), "plays": fmt.Sprintf("%s montage %d", name, year)} {
		have := map[string]bool{}
		for _, v := range vids[k] {
			have[v.ID] = true
		}
		for _, v := range ytSearchTitled(q, 6) {
			if !have[v.ID] && len(vids[k]) < 6 {
				v.Kind = k
				vids[k] = append(vids[k], v)
			}
		}
	}
	if len(vids) > 0 {
		c.At, c.Vids = time.Now().Unix(), vids
		if b, err := json.Marshal(c); err == nil {
			os.WriteFile(file, b, 0o644)
		}
	}
	return vids
}

// mobilePlayVid: one of your plays, as a light video (540p, what the shared ranking uses), sent to the app over
// MQTT in pieces; the phone puts them together and plays it. Only over MQTT: ntfy's 250 messages a day can't take it.
func mobilePlayVid(topic, id, key, miss string) {
	fail := func(why string) {
		b, _ := json.Marshal(map[string]any{"t": "vid", "id": id, "k": key, "error": why})
		phoneOut(topic, b)
	}
	if !mqttUp.Load() {
		fail("Els vídeos només van per MQTT, i ara l'ordinador no hi està connectat.")
		return
	}
	var file string
	plMu.Lock()
	for _, p := range playsReadLocked() {
		if fmt.Sprintf("%s:%d", p.Stamp, p.N) == key {
			file = filepath.Join(playsRoot(), p.Stamp, p.File)
		}
	}
	plMu.Unlock()
	if file == "" {
		fail("No trobo aquesta jugada a l'ordinador.")
		return
	}
	prev := filepath.Join(filepath.Dir(file), "mobil_"+filepath.Base(file))
	if _, err := os.Stat(prev); err != nil {
		if err := rankPreview(file, prev); err != nil {
			logf("App del mòbil: no he pogut preparar el vídeo de la jugada (%v)", err)
			fail("No he pogut preparar el vídeo: " + err.Error())
			return
		}
	}
	data, err := os.ReadFile(prev)
	if err != nil || len(data) == 0 {
		fail("No he pogut llegir el vídeo.")
		return
	}
	// small pieces, a little apart: the public broker drops what comes too fast. The phone asks again for the pieces
	// it didn't get ("miss"), so a lost one costs a moment, not the video
	const piece = 129 << 10 // a multiple of 3: no padding inside the base64
	n := (len(data) + piece - 1) / piece
	want := []int{}
	if miss != "" {
		for _, x := range strings.Split(miss, ",") {
			if i, err := strconv.Atoi(strings.TrimSpace(x)); err == nil && i >= 0 && i < n {
				want = append(want, i)
			}
		}
	}
	if len(want) == 0 {
		for i := 0; i < n; i++ {
			want = append(want, i)
		}
	}
	t0 := time.Now()
	for _, i := range want {
		part := data[i*piece : min(len(data), (i+1)*piece)]
		b, _ := json.Marshal(map[string]any{"t": "vid", "id": id, "k": key, "i": i, "n": n, "c": base64.StdEncoding.EncodeToString(part)})
		sent := false
		for try := 0; try < 10 && !sent; try++ { // the link may be reconnecting: wait for it
			if mqttSend(topic, "s", b) == nil {
				sent = true
			} else {
				time.Sleep(2 * time.Second)
			}
		}
		if !sent {
			logf("App del mòbil: el vídeo s'ha tallat al tros %d de %d (sense connexió MQTT)", i+1, n)
			return
		}
		time.Sleep(150 * time.Millisecond)
	}
	what := "vídeo de jugada enviat"
	if miss != "" {
		what = "trossos que faltaven del vídeo reenviats"
	}
	logf("App del mòbil: %s (%d KB, %d de %d trossos, %.1f s)", what, len(data)>>10, len(want), n, time.Since(t0).Seconds())
}

// mobileKeys: what the app needs to work with the computer off (it asks Riot and the AI itself): your Riot and
// Gemini keys and your Riot ID. They travel end-to-end encrypted, only to your own paired phone.
func mobileKeys() map[string]any {
	c := loadConfig()
	id := viewID()
	gemMu.Lock()
	model := gemModel
	gemMu.Unlock()
	if model == "" {
		model = c.AIModel
	}
	return map[string]any{"riot": c.RiotKey, "ai": c.AIKey, "model": model, "riot_id": id, "puuid": c.PUUIDs[id],
		"plat": platformHost(c), "region": c.Region}
}
