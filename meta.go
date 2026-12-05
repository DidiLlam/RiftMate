package main

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// The meta of your server's top: the last Solo/Duo games of the Challenger and Grandmaster players of your server,
// read with your Riot key (official API), counted by position. A sample, said as such: how many games each number
// stands on.

type metaPick struct {
	C string `json:"c"` // champion (Data Dragon id)
	P string `json:"p"` // position
	W bool   `json:"w"`
}
type metaCache struct {
	Updated int64                 `json:"updated"`
	Games   map[string][]metaPick `json:"games"` // match id -> its 10 picks
	End     map[string]int64      `json:"end"`   // match id -> when it ended (s)
}

var (
	metaMu   sync.Mutex
	metaBusy bool
	metaMsg  string
)

func metaFile() string { return filepath.Join(filepath.Dir(dataDir()), "meta.json") }
func loadMeta() metaCache {
	var m metaCache
	if b, err := os.ReadFile(metaFile()); err == nil {
		json.Unmarshal(b, &m)
	}
	if m.Games == nil {
		m.Games = map[string][]metaPick{}
	}
	if m.End == nil {
		m.End = map[string]int64{}
	}
	return m
}
func saveMeta(m metaCache) {
	b, _ := json.Marshal(m)
	os.WriteFile(metaFile(), b, 0o644)
}

const metaPlayers, metaPerPlayer = 60, 6

func metaRun() {
	defer func() { metaMu.Lock(); metaBusy, metaMsg = false, ""; metaMu.Unlock() }()
	c := loadConfig()
	if c.RiotKey == "" {
		return
	}
	home := platformHost(c)
	m := loadMeta()
	// games older than 14 days leave: the meta is now
	for id, e := range m.End {
		if time.Since(time.Unix(e, 0)) > 14*24*time.Hour {
			delete(m.End, id)
			delete(m.Games, id)
		}
	}
	type entry struct {
		PUUID string `json:"puuid"`
		LP    int    `json:"leaguePoints"`
	}
	var ladder []entry
	for _, l := range []string{"challengerleagues", "grandmasterleagues"} {
		var lg struct {
			Entries []entry `json:"entries"`
		}
		if benchGet(c, home, "/lol/league/v4/"+l+"/by-queue/RANKED_SOLO_5x5", &lg) == nil {
			sort.Slice(lg.Entries, func(i, j int) bool { return lg.Entries[i].LP > lg.Entries[j].LP })
			ladder = append(ladder, lg.Entries...)
		}
	}
	if len(ladder) > metaPlayers {
		ladder = ladder[:metaPlayers]
	}
	logf("Meta: llegint les partides de %d jugadors Challenger/GM de %s", len(ladder), home)
	for i, e := range ladder {
		metaMu.Lock()
		metaMsg = itoa(i+1) + "/" + itoa(len(ladder))
		metaMu.Unlock()
		var ids []string
		if benchGet(c, platRegion(c, home), "/lol/match/v5/matches/by-puuid/"+e.PUUID+"/ids?queue=420&start=0&count="+itoa(metaPerPlayer), &ids) != nil {
			continue
		}
		for _, mid := range ids {
			if _, ok := m.Games[mid]; ok {
				continue
			}
			var md matchDTO
			if benchGet(c, matchRegion(c, mid), "/lol/match/v5/matches/"+mid, &md) != nil || md.Info.QueueID != 420 || len(md.Info.Participants) != 10 {
				continue
			}
			end := md.Info.GameEndTimestamp / 1000
			if time.Since(time.Unix(end, 0)) > 14*24*time.Hour {
				continue
			}
			remake := false
			ps := []metaPick{}
			for _, p := range md.Info.Participants {
				remake = remake || p.EarlySurr
				ps = append(ps, metaPick{p.ChampionName, p.TeamPosition, p.Win})
			}
			if remake {
				continue
			}
			m.Games[mid], m.End[mid] = ps, end
		}
		if i%10 == 9 {
			saveMeta(m)
		}
	}
	m.Updated = time.Now().Unix()
	saveMeta(m)
	logf("Meta: fet, %d partides dels últims 14 dies", len(m.Games))
}

// metaHandler: GET the counts by position (?pos=MIDDLE); ?refresh=1 starts a new reading
func metaHandler(w http.ResponseWriter, req *http.Request) {
	m := loadMeta()
	metaMu.Lock()
	start := !metaBusy && (req.URL.Query().Get("refresh") == "1" || time.Since(time.Unix(m.Updated, 0)) > 24*time.Hour) && loadConfig().RiotKey != ""
	if start {
		metaBusy = true
		go metaRun()
	}
	busy, msg := metaBusy, metaMsg
	metaMu.Unlock()
	pos := strings.ToUpper(req.URL.Query().Get("pos"))
	type row struct {
		C string `json:"c"`
		N int    `json:"n"`
		W int    `json:"w"`
	}
	agg := map[string]*row{}
	total := 0
	for _, ps := range m.Games {
		total++
		for _, p := range ps {
			if pos != "" && p.P != pos {
				continue
			}
			r := agg[p.C]
			if r == nil {
				r = &row{C: p.C}
				agg[p.C] = r
			}
			r.N++
			if p.W {
				r.W++
			}
		}
	}
	rows := []row{}
	for _, r := range agg {
		rows = append(rows, *r)
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].N > rows[j].N || rows[i].N == rows[j].N && rows[i].C < rows[j].C })
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"games": total, "rows": rows, "updated": m.Updated, "busy": busy, "progress": msg, "key": loadConfig().RiotKey != "", "server": platformHost(loadConfig())})
}
