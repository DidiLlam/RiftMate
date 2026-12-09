package main

// Champion select from the phone (the phone page on the home network): accept the game, ban, pick and lock in,
// the summoner spells and the rune page, all through the League client's own local API (what the client's
// buttons do). Only your own turn and your own selection can be changed.

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

type csAction struct {
	ID           int    `json:"id"`
	ActorCellID  int    `json:"actorCellId"`
	ChampionID   int    `json:"championId"`
	Completed    bool   `json:"completed"`
	IsInProgress bool   `json:"isInProgress"`
	Type         string `json:"type"`
}

type csSession struct {
	LocalPlayerCellID int `json:"localPlayerCellId"`
	MyTeam            []struct {
		CellID             int    `json:"cellId"`
		ChampionID         int    `json:"championId"`
		ChampionPickIntent int    `json:"championPickIntent"`
		AssignedPosition   string `json:"assignedPosition"`
		Spell1ID           int    `json:"spell1Id"`
		Spell2ID           int    `json:"spell2Id"`
		Team               int    `json:"team"` // 1 = blue side, 2 = red side
	} `json:"myTeam"`
	TheirTeam []struct {
		CellID     int `json:"cellId"`
		ChampionID int `json:"championId"`
	} `json:"theirTeam"`
	Bans struct {
		MyTeamBans    []int `json:"myTeamBans"`
		TheirTeamBans []int `json:"theirTeamBans"`
	} `json:"bans"`
	Actions [][]csAction `json:"actions"`
	// requests between teammates: swap pick order, swap positions, trade champions (Riot's own buttons)
	PickOrderSwaps []csSwap `json:"pickOrderSwaps"`
	PositionSwaps  []csSwap `json:"positionSwaps"`
	Trades         []csSwap `json:"trades"`
	// ARAM and the like: the bench and the rerolls
	BenchEnabled   bool `json:"benchEnabled"`
	BenchChampions []struct {
		ChampionID int `json:"championId"`
	} `json:"benchChampions"`
	RerollsRemaining int `json:"rerollsRemaining"`
	Timer            struct {
		Phase                   string  `json:"phase"`
		AdjustedTimeLeftInPhase float64 `json:"adjustedTimeLeftInPhase"`
	} `json:"timer"`
}

type csSwap struct {
	ID     int    `json:"id"`
	CellID int    `json:"cellId"`
	State  string `json:"state"` // AVAILABLE, SENT, RECEIVED, BUSY, INVALID, ACCEPTED, DECLINED, CANCELLED
}

var swapPath = map[string]string{"pick": "pick-order-swaps", "pos": "position-swaps", "trade": "trades"}

// my action: the one in progress now, or (before my turn) my next one not done
func csMine(s *csSession) (cur *csAction, next *csAction) {
	for i := range s.Actions {
		for j := range s.Actions[i] {
			a := &s.Actions[i][j]
			if a.ActorCellID != s.LocalPlayerCellID || a.Completed {
				continue
			}
			if a.IsInProgress && cur == nil {
				cur = a
			}
			if next == nil {
				next = a
			}
		}
	}
	return
}

type csChamp struct {
	K int    `json:"k"` // numeric key (the client's id)
	N string `json:"n"` // name
}

func csChampList(path string) []csChamp {
	var ids []int
	lcuGet(path, &ids)
	out := []csChamp{}
	for _, id := range ids {
		if id > 0 {
			out = append(out, csChamp{id, championByKey(id).Name})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].N < out[j].N })
	return out
}

// GET /m/cs: the state for the phone
func mobileCSState(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, csState(r.URL.Query().Get("list"), false))
}

// csState: the champion select for the phone. list ("pick"/"ban") adds the champions you can choose; keys only
// (for the app: it has the names and pictures itself, and a relay message must stay small)
func csState(list string, keys bool) map[string]any {
	res := map[string]any{}
	var phase string
	if code, err := lcuGet("/lol-gameflow/v1/gameflow-phase", &phase); err != nil || code != 200 {
		res["client"] = false
		return res
	}
	res["client"], res["phase"] = true, phase
	if phase != "ChampSelect" {
		return res
	}
	var s csSession
	if code, _ := lcuGet("/lol-champ-select/v1/session", &s); code != 200 {
		return res
	}
	cur, next := csMine(&s)
	if cur != nil {
		res["turn"] = map[string]any{"id": cur.ID, "type": cur.Type, "champ": cur.ChampionID}
	} else if next != nil {
		res["next"] = map[string]any{"id": next.ID, "type": next.Type, "champ": next.ChampionID}
	}
	res["timer_phase"], res["left"] = s.Timer.Phase, int(s.Timer.AdjustedTimeLeftInPhase/1000)
	team := []map[string]any{}
	for _, p := range s.MyTeam {
		id := p.ChampionID
		hover := false
		if id == 0 {
			id, hover = p.ChampionPickIntent, true
		}
		m := map[string]any{"pos": strings.ToUpper(p.AssignedPosition), "me": p.CellID == s.LocalPlayerCellID, "k": id, "hover": hover && id > 0}
		if id > 0 {
			m["n"] = championByKey(id).Name
		}
		if p.CellID == s.LocalPlayerCellID {
			if p.Team == 1 {
				res["side"] = "blue"
			} else if p.Team == 2 {
				res["side"] = "red"
			}
			m["s1"], m["s2"] = p.Spell1ID, p.Spell2ID
			res["me"] = m
		} else {
			// what can be asked of this teammate (and what they asked of you)
			sw := map[string]any{}
			for kind, list := range map[string][]csSwap{"pick": s.PickOrderSwaps, "pos": s.PositionSwaps, "trade": s.Trades} {
				for _, x := range list {
					if x.CellID == p.CellID && x.State != "INVALID" && x.State != "" {
						sw[kind] = map[string]any{"id": x.ID, "st": x.State}
					}
				}
			}
			if len(sw) > 0 {
				m["sw"] = sw
			}
		}
		team = append(team, m)
	}
	res["team"] = team
	if s.BenchEnabled {
		bench := []int{}
		for _, b := range s.BenchChampions {
			if b.ChampionID > 0 {
				bench = append(bench, b.ChampionID)
			}
		}
		res["bench"], res["rerolls"] = bench, s.RerollsRemaining
	}
	enemy := []map[string]any{}
	for _, p := range s.TheirTeam {
		m := map[string]any{"k": p.ChampionID}
		if p.ChampionID > 0 {
			m["n"] = championByKey(p.ChampionID).Name
		}
		enemy = append(enemy, m)
	}
	res["enemy"] = enemy
	bans := []int{}
	for _, t := range s.Actions {
		for _, a := range t {
			if a.Type == "ban" && a.Completed && a.ChampionID > 0 {
				bans = append(bans, a.ChampionID)
			}
		}
	}
	res["bans"] = bans
	// the lists only when they're needed (they're long)
	if list == "pick" || list == "ban" {
		path := "/lol-champ-select/v1/pickable-champion-ids"
		if list == "ban" {
			path = "/lol-champ-select/v1/bannable-champion-ids"
		}
		if keys {
			var raw []int
			lcuGet(path, &raw)
			ids := []int{}
			for _, k := range raw {
				if k > 0 { // -1 is "none"
					ids = append(ids, k)
				}
			}
			// at the start of the bans the client gives an empty (or almost empty) list for a while: any champion can
			// be banned, so the phone gets them all at once instead of waiting
			if len(ids) < 20 && list == "ban" {
				ids = ids[:0]
				championByKey(1)
				ddChampMu.Lock()
				for k := range ddChamps {
					if n, err := strconv.Atoi(k); err == nil {
						ids = append(ids, n)
					}
				}
				ddChampMu.Unlock()
			}
			res["keys"] = ids
			if list == "pick" {
				res["fav"] = favKeys()
			}
		} else {
			res["list"] = csChampList(path)
		}
	}
	var pages []struct {
		ID         int64  `json:"id"`
		Name       string `json:"name"`
		IsEditable bool   `json:"isEditable"`
		Current    bool   `json:"current"`
	}
	lcuGet("/lol-perks/v1/pages", &pages)
	pl := []map[string]any{}
	for _, p := range pages {
		if p.IsEditable || p.Current {
			pl = append(pl, map[string]any{"id": p.ID, "name": p.Name, "cur": p.Current})
		}
	}
	res["pages"] = pl
	return res
}

// POST /m/cs/do?a=accept|decline|hover|lock|spells|page|challenger …
func mobileCSDo(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, csCmd(r.URL.Query()))
}

// csCmd: one action of the phone in the client (from the home network page or from the app, through the relay)
func csCmd(q url.Values) map[string]any {
	num := func(k string) int { n, _ := strconv.Atoi(q.Get(k)); return n }
	res := map[string]any{"ok": false}
	code := 0
	var err error
	switch q.Get("a") {
	case "accept":
		code, err = lcuDo("POST", "/lol-matchmaking/v1/ready-check/accept", nil, nil)
	case "decline":
		code, err = lcuDo("POST", "/lol-matchmaking/v1/ready-check/decline", nil, nil)
	case "hover", "lock":
		var s csSession
		if c, _ := lcuGet("/lol-champ-select/v1/session", &s); c != 200 {
			res["why"] = "no és la selecció de campions"
			break
		}
		cur, next := csMine(&s)
		a := cur
		if a == nil && q.Get("a") == "hover" {
			a = next // before your turn: what you'd like to pick (the client shows it to your team)
		}
		if a == nil {
			res["why"] = "no és el teu torn"
			break
		}
		body := map[string]any{"championId": num("champ")}
		if q.Get("a") == "lock" {
			body["completed"] = true
		}
		code, err = lcuDo("PATCH", fmt.Sprintf("/lol-champ-select/v1/session/actions/%d", a.ID), body, nil)
		logf("Mòbil: %s %s (%s) -> client %d", q.Get("a"), championByKey(num("champ")).Name, a.Type, code)
	case "swap": // ask a teammate to swap pick order / position / champion, or answer their request
		path, op := swapPath[q.Get("kind")], q.Get("op")
		if path == "" || (op != "request" && op != "accept" && op != "decline" && op != "cancel") {
			res["why"] = "petició estranya"
			break
		}
		code, err = lcuDo("POST", fmt.Sprintf("/lol-champ-select/v1/session/%s/%d/%s", path, num("id"), op), nil, nil)
		logf("Mòbil: intercanvi %s %s -> client %d", q.Get("kind"), op, code)
	case "reroll": // ARAM: a new random champion
		code, err = lcuDo("POST", "/lol-champ-select/v1/session/my-selection/reroll", nil, nil)
	case "bench": // ARAM: take a champion from the bench
		code, err = lcuDo("POST", fmt.Sprintf("/lol-champ-select/v1/session/bench/swap/%d", num("champ")), nil, nil)
	case "spells":
		code, err = lcuDo("PATCH", "/lol-champ-select/v1/session/my-selection", map[string]any{"spell1Id": num("s1"), "spell2Id": num("s2")}, nil)
	case "page":
		code, err = lcuDo("PUT", "/lol-perks/v1/currentpage", num("id"), nil)
	case "challenger":
		c := championByKey(num("champ"))
		out, e := applyChallenger(c.ID)
		if e != nil {
			err = e
			break
		}
		return out
	}
	if err != nil {
		res["why"] = err.Error()
	} else if code >= 200 && code < 300 {
		res["ok"] = true
	} else if res["why"] == nil {
		res["why"] = fmt.Sprintf("el client ha dit %d", code)
	}
	return res
}

// GET /m/icon?k=N: a champion's square icon, from the client itself
func mobileIcon(w http.ResponseWriter, r *http.Request) {
	k, _ := strconv.Atoi(r.URL.Query().Get("k"))
	if k <= 0 {
		http.NotFound(w, r)
		return
	}
	b, err := lcuBytes(fmt.Sprintf("/lol-game-data/assets/v1/champion-icons/%d.png", k))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "max-age=86400")
	w.Write(b)
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	json.NewEncoder(w).Encode(v)
}

// favKeys: your most played champions (match history of the account you play with), most first, for the app's
// grid: they go in front, no search needed
var (
	favMu   sync.Mutex
	favAt   time.Time
	favList []int
)

func favKeys() []int {
	favMu.Lock()
	defer favMu.Unlock()
	if time.Since(favAt) < 10*time.Minute && favList != nil {
		return favList
	}
	cnt := map[string]int{}
	histMu.Lock()
	for _, m := range loadHist() {
		if m.Board == nil {
			continue
		}
		for _, p := range m.Board.Players {
			if p.Me && p.Champ != "" {
				cnt[strings.ToLower(p.Champ)]++
			}
		}
	}
	histMu.Unlock()
	championByKey(1) // loads the champion list
	type kc struct{ k, n int }
	var all []kc
	ddChampMu.Lock()
	for key, c := range ddChamps {
		if n := cnt[strings.ToLower(c.ID)]; n > 0 {
			k, _ := strconv.Atoi(key)
			all = append(all, kc{k, n})
		}
	}
	ddChampMu.Unlock()
	sort.Slice(all, func(i, j int) bool { return all[i].n > all[j].n })
	favList = []int{}
	for i, x := range all {
		if i >= 10 {
			break
		}
		favList = append(favList, x.k)
	}
	favAt = time.Now()
	return favList
}
