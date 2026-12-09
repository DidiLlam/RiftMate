package main

// The queue on your phone: when a game is found (the client's "ready check"), a notification on your phone with
// "Accept" and "Decline" buttons, so you can accept from the kitchen. It goes through ntfy.sh (the relay the duo
// timers already use): the app posts the notification to a private topic your phone's ntfy app follows, and the
// buttons post your answer to a second topic the app listens to while the check lasts; then it accepts (or
// declines) in the client. Nothing is opened on this computer: the topics are random and only you know them.

import (
	"bufio"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

type queuePhoneCfg struct {
	On    bool   `json:"on"`
	Topic string `json:"topic"`
}

var (
	qpMu   sync.Mutex
	qpLast string // what the app last did (for the page)
	qpTurn int    // the champion select action already notified
)

func qpFile() string { return profileFile("queuephone.json") }

func qpLoad() queuePhoneCfg {
	var c queuePhoneCfg
	if b, err := os.ReadFile(qpFile()); err == nil {
		json.Unmarshal(b, &c)
	}
	if c.Topic == "" {
		id := make([]byte, 10)
		rand.Read(id)
		c.Topic = "riftmate-q-" + hex.EncodeToString(id)
		qpSave(c)
	}
	return c
}

func qpSave(c queuePhoneCfg) {
	b, _ := json.Marshal(c)
	os.WriteFile(qpFile(), b, 0o644)
}

var qpHTTP = &http.Client{Timeout: 10 * time.Second}

// qpNotify: a notification on the phone. Header values must be plain ASCII; the text goes in the body.
func qpNotify(topic, title, body string, prio int, actions string, kind ...string) error {
	k := ""
	if len(kind) > 0 {
		k = kind[0]
	}
	// over MQTT first (encrypted, no daily limit); ntfy too for what can't be missed (the game found, your turn,
	// the test) or when the phone isn't on MQTT: the app shows each one once
	viaMQTT := false
	if mqttUp.Load() {
		b, _ := json.Marshal(map[string]any{"kind": k, "title": title, "message": body})
		viaMQTT = mqttSend(topic, "n", b) == nil
	}
	if viaMQTT && phoneVia() == "mqtt" && k != "ready" && k != "turn" && k != "" {
		return nil
	}
	req, _ := http.NewRequest("POST", duoBase()+"/"+topic, strings.NewReader(body))
	req.Header.Set("Title", title)
	req.Header.Set("Priority", fmt.Sprint(prio))
	tags := "crossed_swords"
	if len(kind) > 0 { // what it is, for the RiftMate app on the phone (ready, turn, ok)
		tags += ",rm-" + kind[0]
	}
	req.Header.Set("Tags", tags)
	if actions != "" {
		req.Header.Set("Actions", actions)
	}
	r, err := qpHTTP.Do(req)
	if err != nil {
		if viaMQTT {
			return nil // it went over MQTT
		}
		return err
	}
	io.Copy(io.Discard, r.Body)
	r.Body.Close()
	if r.StatusCode != 200 && !viaMQTT {
		return &httpErr{r.StatusCode}
	}
	return nil
}

// queuePhoneLoop: watches the client's phase; on a ready check, the notification, and the answer back
func queuePhoneLoop() {
	prev := ""
	for {
		c := qpLoad()
		if !c.On {
			prev = ""
			time.Sleep(3 * time.Second)
			continue
		}
		var phase string
		if code, err := lcuGet("/lol-gameflow/v1/gameflow-phase", &phase); err != nil || code != 200 {
			prev = ""
			time.Sleep(5 * time.Second)
			continue
		}
		if phase == "ReadyCheck" && prev != "ReadyCheck" {
			acts := fmt.Sprintf("http, Acceptar, %s/%s-r, method=POST, body=accept, clear=true; http, Rebutjar, %s/%s-r, method=POST, body=decline, clear=true",
				duoBase(), c.Topic, duoBase(), c.Topic)
			if u := mobileURL(); u != "" { // the phone page, for the picks and bans that come next
				acts += "; view, Obrir RiftMate, " + u
			}
			if err := qpNotify(c.Topic, "Partida trobada!", "Tens uns 10 segons per acceptar-la.", 5, acts, "ready"); err != nil {
				logf("Cua al mòbil: no he pogut enviar l'avís (%v)", err)
			} else {
				logf("Cua al mòbil: partida trobada, avís enviat")
			}
		}
		// champion select: a notification when your turn to ban or pick starts (with the phone page to do it)
		if phase == "ChampSelect" {
			var s csSession
			if code, _ := lcuGet("/lol-champ-select/v1/session", &s); code == 200 {
				if cur, _ := csMine(&s); cur != nil && cur.ID != qpTurn {
					qpTurn = cur.ID
					what := map[string]string{"ban": "banejar", "pick": "triar campio"}[cur.Type]
					if what == "" {
						what = cur.Type
					}
					acts := ""
					if u := mobileURL(); u != "" {
						acts = "view, Obrir RiftMate, " + u
					}
					qpNotify(c.Topic, "Et toca "+what, fmt.Sprintf("Tens uns %d segons.", int(s.Timer.AdjustedTimeLeftInPhase/1000)), 5, acts, "turn")
					logf("Cua al mòbil: avís del teu torn (%s)", cur.Type)
				}
			}
		} else {
			qpTurn = 0
		}
		// over MQTT it costs nothing: always (the app may be open since before the PC started). Over ntfy (250
		// messages a day) only while the app is being used
		if mqttUp.Load() || time.Since(time.Unix(qpPhoneAt.Load(), 0)) < 15*time.Minute {
			qpPublishState(c.Topic, phase, false)
		}
		prev = phase
		time.Sleep(time.Second)
	}
}

// /api/queuephone: GET the state; POST ?on=1|0, ?test=1 (a test notification), ?new=1 (a new topic)
func queuePhoneHandler(w http.ResponseWriter, r *http.Request) {
	c := qpLoad()
	q := r.URL.Query()
	res := map[string]any{}
	if r.Method == http.MethodPost {
		switch {
		case q.Get("on") != "":
			c.On = q.Get("on") == "1"
			qpSave(c)
			logf("Cua al mòbil: %v", map[bool]string{true: "activada", false: "desactivada"}[c.On])
		case q.Get("new") != "":
			id := make([]byte, 10)
			rand.Read(id)
			c.Topic = "riftmate-q-" + hex.EncodeToString(id)
			qpSave(c)
		case q.Get("test") != "":
			acts := fmt.Sprintf("http, Acceptar, %s/%s-r, method=POST, body=test, clear=true", duoBase(), c.Topic)
			if err := qpNotify(c.Topic, "Prova de RiftMate", "Si veus aquest avis, el mobil esta llest.", 4, acts); err != nil {
				res["error"] = err.Error()
			}
		}
	}
	qpMu.Lock()
	res["last"] = qpLast
	qpMu.Unlock()
	res["on"], res["topic"], res["url"] = c.On, c.Topic, duoBase()+"/"+c.Topic
	w.Header().Set("content-type", "application/json")
	json.NewEncoder(w).Encode(res)
}

// mobileURL: the phone page's address on the home network, when the phone screen is on ("" otherwise)
func mobileURL() string {
	c := mobileLoad()
	ips := lanIPs()
	if !c.On || len(ips) == 0 {
		return ""
	}
	return fmt.Sprintf("http://%s:%d/m?t=%s", ips[0], mobPort, c.Token)
}

// ---- the RiftMate app on the phone: the champion select through the relay ----

var (
	qpStateMu    sync.Mutex
	qpStateSig   string
	qpLoggedKeys int
	qpStateAt    time.Time
)

// qpPublishState: the champion select for the app, on the topic "<topic>-s", only when something changed (the
// timer runs on the phone): ntfy's free relay allows a few hundred messages a day
func qpPublishState(topic, phase string, force bool) {
	var st map[string]any
	if phase == "ChampSelect" {
		list := ""
		st = csState("", true)
		for _, k := range []string{"turn", "next"} {
			if t, ok := st[k].(map[string]any); ok {
				list, _ = t["type"].(string)
				break
			}
		}
		if list != "" {
			st = csState(list, true)
		}
	} else {
		st = map[string]any{"client": true, "phase": phase}
		if phase == "ReadyCheck" { // did you accept? (from the PC, the phone or the client itself)
			var rc struct {
				PlayerResponse string `json:"playerResponse"`
			}
			if _, err := lcuGet("/lol-matchmaking/v1/ready-check", &rc); err == nil {
				st["resp"] = rc.PlayerResponse // "None", "Accepted", "Declined"
			}
		}
	}
	left := st["left"]
	delete(st, "left")
	// what's worth a message: your own changes, picks locked in, bans, whose turn. Not teammates hovering
	// champions (they change it all the time)
	sigSt := map[string]any{}
	for k, v := range st {
		sigSt[k] = v
	}
	if team, ok := st["team"].([]map[string]any); ok {
		lean := []map[string]any{}
		for _, m := range team {
			if m["hover"] == true && m["me"] != true {
				lean = append(lean, map[string]any{"pos": m["pos"]})
			} else {
				lean = append(lean, m)
			}
		}
		sigSt["team"] = lean
	}
	sigB, _ := json.Marshal(sigSt)
	sig := string(sigB)
	qpStateMu.Lock()
	same := sig == qpStateSig
	if !force && same {
		qpStateMu.Unlock()
		return
	}
	if !force && phase != "ChampSelect" && qpStateSig == "" {
		qpStateSig = sig // nothing to tell before the first champion select
		qpStateMu.Unlock()
		return
	}
	// at most one message every 1.5 s (teammates hovering champions change the state all the time, and the relay
	// limits how many messages it takes): what changes meanwhile goes in the next one
	if !force && time.Since(qpStateAt) < 3*time.Second {
		qpStateMu.Unlock()
		return
	}
	qpStateSig, qpStateAt = sig, time.Now()
	qpStateMu.Unlock()
	st["left"], st["at"] = left, time.Now().UnixMilli()
	b, _ := json.Marshal(st)
	t0 := time.Now()
	if err := phoneOut(topic, b); err != nil {
		if !strings.Contains(err.Error(), "429") {
			logf("Cua al mòbil: no he pogut enviar la selecció a l'app (%v)", err)
		}
		return
	}
	if n := len(asInts(st["keys"])); n != qpLoggedKeys {
		qpLoggedKeys = n // once per list, not every message
		logf("Cua al mòbil: selecció enviada a l'app (%d campions a la llista, %d bytes, %d ms)", n, len(b), time.Since(t0).Milliseconds())
	}
}

func asInts(v any) []int {
	x, _ := v.([]int)
	return x
}

// qpRelayLoop: listens to what the phone sends ("<topic>-r": the buttons of the notification, plain "accept" or
// "decline", or the app's JSON) and does it in the client
var qpListening bool

func qpRelayLoop() {
	cl := &http.Client{} // a long-lived stream: no timeout
	lastID, lastTopic, startT := "", "", time.Now().Unix()
	for {
		c := qpLoad()
		if !c.On {
			time.Sleep(3 * time.Second)
			continue
		}
		if lastTopic != c.Topic {
			lastID, lastTopic, startT = "", c.Topic, time.Now().Unix()
		}
		since := fmt.Sprint(startT) // nothing older than when the app started listening
		if lastID != "" {
			since = lastID // what came after the last one handled (a reconnection doesn't repeat or lose any)
		}
		resp, err := cl.Get(fmt.Sprintf("%s/%s-r/json?since=%s", duoBase(), c.Topic, since))
		if err != nil {
			time.Sleep(10 * time.Second)
			continue
		}
		// ntfy sends a keepalive every ~45 s: a connection silent for 2 minutes is dead (the PC slept, the network
		// changed) and would wait forever without hearing the phone again
		alive := make(chan struct{}, 1)
		done := make(chan struct{})
		go func(body io.Closer) {
			for {
				select {
				case <-done:
					return
				case <-alive:
				case <-time.After(2 * time.Minute):
					logf("App del mòbil: connexió amb el relé muda, reconnecto")
					qpListening = false
					body.Close()
					return
				}
			}
		}(resp.Body)
		if resp.StatusCode != 200 {
			logf("App del mòbil: el relé no deixa escoltar (HTTP %d)", resp.StatusCode)
			resp.Body.Close()
			close(done)
			time.Sleep(30 * time.Second)
			continue
		}
		if !qpListening {
			qpListening = true
			logf("App del mòbil: escoltant el mòbil")
		}
		sc := bufio.NewScanner(resp.Body)
		sc.Buffer(make([]byte, 64<<10), 64<<10)
		for sc.Scan() {
			select {
			case alive <- struct{}{}:
			default:
			}
			var m struct {
				ID      string `json:"id"`
				Event   string `json:"event"`
				Message string `json:"message"`
			}
			if json.Unmarshal(sc.Bytes(), &m) != nil || m.Event != "message" {
				continue
			}
			lastID = m.ID
			if qpLoad().Topic != c.Topic || !qpLoad().On {
				break
			}
			qpLastVia.Store("ntfy")
			qpHandle(c.Topic, strings.TrimSpace(m.Message))
		}
		close(done)
		resp.Body.Close()
		time.Sleep(2 * time.Second)
	}
}

// qpPhoneAt: when the phone last said something (Unix s). The champion select is only sent while the app is in use:
// ntfy.sh gives each connection 250 free messages a day, and a champion select sent to nobody used up dozens
var qpPhoneAt atomic.Int64

func qpHandle(topic, msg string) {
	qpPhoneAt.Store(time.Now().Unix())
	vals := url.Values{}
	switch strings.ToLower(msg) {
	case "accept", "decline":
		vals.Set("a", strings.ToLower(msg))
	case "test":
		return
	default:
		var m map[string]any
		if json.Unmarshal([]byte(msg), &m) != nil {
			return
		}
		for k, v := range m {
			vals.Set(k, fmt.Sprint(v))
		}
	}
	a := vals.Get("a")
	if a == "get" { // the app's other screens: rank, games, reports, guides…
		w, id, arg := vals.Get("w"), vals.Get("id"), vals.Get("q")
		logf("App del mòbil: demana %s", w)
		if w == "playvid" {
			go mobilePlayVid(topic, id, arg, vals.Get("miss"))
			return
		}
		// apart from the relay loop: a slow answer (Riot, the AI) must not stop the next commands, and a panic in
		// one screen must not close the app
		go func() {
			defer func() {
				if e := recover(); e != nil {
					logf("App del mòbil: error preparant %s: %v", w, e)
					qpSendData(topic, w, id, map[string]any{"error": "pc"})
				}
			}()
			qpSendData(topic, w, id, mobileData(w, arg))
		}()
		return
	}
	if a == "note" { // a note on a game, written on the phone
		setNote(vals.Get("date"), vals.Get("text"))
		logf("App del mòbil: nota a la partida %s", vals.Get("date"))
		return
	}
	if a == "state" { // the app opened: what's happening now
		var phase string
		lcuGet("/lol-gameflow/v1/gameflow-phase", &phase)
		qpPublishState(topic, phase, true)
		return
	}
	res := csCmd(vals)
	logf("Cua al mòbil (app): %s -> %v", a, res["ok"])
	if a == "accept" && res["ok"] == true {
		qpMu.Lock()
		qpLast = "accepted " + time.Now().Format("15:04")
		qpMu.Unlock()
		qpNotify(topic, "Partida acceptada", "A triar campio!", 2, "", "ok")
	}
	// the answer for the app (a short line) and the new state
	res["t"], res["a"] = "res", a
	b, _ := json.Marshal(res)
	if len(b) < 3500 {
		phoneOut(topic, b)
	}
	time.Sleep(400 * time.Millisecond)
	var phase string
	lcuGet("/lol-gameflow/v1/gameflow-phase", &phase)
	qpPublishState(topic, phase, false)
}
