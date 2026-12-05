package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// The lane matchup level by level: what to do at levels 1, 2, 3, 6, 9, 11 and 16 against that opponent, written by
// the AI once per pair and patch from both kits as Data Dragon gives them (so it doesn't invent abilities), kept on disk.

type levelPlan struct {
	Me     string            `json:"me"`
	Opp    string            `json:"opp"`
	Patch  string            `json:"patch"`
	Levels map[string]string `json:"levels"`
	Error  string            `json:"error,omitempty"`
}

var lvlKeys = []string{"1", "2", "3", "6", "9", "11", "16"}

func champKit(id string) string {
	var d struct {
		Data map[string]ddChampFull `json:"data"`
	}
	if ddGet("/cdn/"+dataDragonVersion()+"/data/es_ES/champion/"+id+".json", &d) != nil {
		return ""
	}
	for _, c := range d.Data {
		var b strings.Builder
		fmt.Fprintf(&b, "%s. Pasiva %s: %s\n", c.Name, c.Passive.Name, tagRe.ReplaceAllString(c.Passive.Description, ""))
		for i, s := range c.Spells {
			if i < 4 {
				fmt.Fprintf(&b, "%c %s (CD %s, alcance %s): %.400s\n", "QWER"[i], s.Name, s.CooldownBurn, s.RangeBurn, tagRe.ReplaceAllString(s.Tooltip, ""))
			}
		}
		return b.String()
	}
	return ""
}

func levelPlanHandler(w http.ResponseWriter, req *http.Request) {
	q := req.URL.Query()
	me, opp := ddIDByName(q.Get("me")), ddIDByName(q.Get("opp"))
	reply := func(p levelPlan) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(p)
	}
	if me == "" || opp == "" || me == opp {
		reply(levelPlan{Error: "falten campions"})
		return
	}
	patch := dataDragonVersion()
	safe := regexp.MustCompile(`[^A-Za-z0-9_.-]`).ReplaceAllString(me+"-"+opp+"-"+patch, "_")
	file := filepath.Join(filepath.Dir(profileFile("x")), "nivells", safe+".json")
	if b, err := os.ReadFile(file); err == nil {
		w.Header().Set("Content-Type", "application/json")
		w.Write(b)
		return
	}
	if q.Get("cached") == "1" { // in game: only what's already made, never a wait
		reply(levelPlan{Error: "no_cache"})
		return
	}
	c := loadConfig()
	if c.AIKey == "" {
		reply(levelPlan{Error: "Cal la clau de Gemini (Ajustos) per fer el pla per nivells."})
		return
	}
	k1, k2 := champKit(me), champKit(opp)
	if k1 == "" || k2 == "" {
		reply(levelPlan{Error: "No he pogut llegir les habilitats de Data Dragon."})
		return
	}
	sys := `Ets un entrenador de League of Legends de nivell Challenger. Escrius en català, molt concret, per a un jugador de Platí.
Fes servir NOMÉS les habilitats que et passo (pedaç actual): no t'inventis efectes ni números.
Respon només un JSON amb les claus "1","2","3","6","9","11","16": per a cada nivell, UNA frase curta (màxim 20 paraules) del que ha de fer el jugador a la línia contra aquest rival en arribar a aquest nivell (qui guanya els intercanvis, què evitar, quan entrar).`
	var lv map[string]string
	for try := 0; try < 2 && len(lv) < 5; try++ {
		user := fmt.Sprintf("Jo jugo:\n%s\nEl meu rival de línia:\n%s", k1, k2)
		txt, _, err := geminiJSON(c.AIKey, sys, user, 4096)
		if err != nil {
			reply(levelPlan{Error: "La IA no ha pogut fer el pla: " + err.Error()})
			return
		}
		txt = strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(strings.TrimSpace(txt), "```json"), "```"))
		var raw map[string]any
		if json.Unmarshal([]byte(txt), &raw) == nil {
			lv = map[string]string{}
			for _, k := range lvlKeys {
				if s, ok := raw[k].(string); ok && strings.TrimSpace(s) != "" {
					lv[k] = strings.TrimSpace(s)
				}
			}
		}
	}
	if len(lv) < 5 {
		reply(levelPlan{Error: "La IA ha tornat un pla que no s'entén; torna-ho a provar."})
		return
	}
	p := levelPlan{Me: me, Opp: opp, Patch: patch, Levels: lv}
	b, _ := json.Marshal(p)
	os.MkdirAll(filepath.Dir(file), 0o755)
	os.WriteFile(file, b, 0o644)
	logf("Nivells: pla de %s contra %s fet (%d nivells)", me, opp, len(lv))
	w.Header().Set("Content-Type", "application/json")
	w.Write(b)
}
