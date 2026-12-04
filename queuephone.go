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
	"os"
	"strings"
	"sync"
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
func qpNotify(topic, title, body string, prio int, actions string) error {
	req, _ := http.NewRequest("POST", duoBase()+"/"+topic, strings.NewReader(body))
	req.Header.Set("Title", title)
	req.Header.Set("Priority", fmt.Sprint(prio))
	req.Header.Set("Tags", "crossed_swords")
	if actions != "" {
		req.Header.Set("Actions", actions)
	}
	r, err := qpHTTP.Do(req)
	if err != nil {
		return err
	}
	io.Copy(io.Discard, r.Body)
	r.Body.Close()
	if r.StatusCode != 200 {
		return &httpErr{r.StatusCode}
	}
	return nil
}

// qpAnswer: the answer from the phone ("accept" or "decline") posted after since, or "" (one poll)
func qpAnswer(topic string, since int64) string {
	r, err := qpHTTP.Get(fmt.Sprintf("%s/%s-r/json?poll=1&since=%d", duoBase(), topic, since))
	if err != nil {
		return ""
	}
	defer r.Body.Close()
	sc := bufio.NewScanner(io.LimitReader(r.Body, 1<<20))
	ans := ""
	for sc.Scan() {
		var m struct {
			Event   string `json:"event"`
			Message string `json:"message"`
		}
		if json.Unmarshal(sc.Bytes(), &m) == nil && m.Event == "message" {
			if s := strings.ToLower(strings.TrimSpace(m.Message)); s == "accept" || s == "decline" {
				ans = s
			}
		}
	}
	return ans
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
			since := time.Now().Unix() - 1
			acts := fmt.Sprintf("http, Acceptar, %s/%s-r, method=POST, body=accept, clear=true; http, Rebutjar, %s/%s-r, method=POST, body=decline, clear=true",
				duoBase(), c.Topic, duoBase(), c.Topic)
			if u := mobileURL(); u != "" { // the phone page, for the picks and bans that come next
				acts += "; view, Obrir RiftMate, " + u
			}
			if err := qpNotify(c.Topic, "Partida trobada!", "Tens uns 10 segons per acceptar-la.", 5, acts); err != nil {
				logf("Cua al mòbil: no he pogut enviar l'avís (%v)", err)
			} else {
				logf("Cua al mòbil: partida trobada, avís enviat")
			}
			// the answer, while the check lasts (about 10 s)
			for t0 := time.Now(); time.Since(t0) < 14*time.Second; time.Sleep(time.Second) {
				var ph string
				if code, err := lcuGet("/lol-gameflow/v1/gameflow-phase", &ph); err != nil || code != 200 || ph != "ReadyCheck" {
					break // accepted on the computer, declined, or someone else didn't accept
				}
				switch qpAnswer(c.Topic, since) {
				case "accept":
					code, err := lcuDo("POST", "/lol-matchmaking/v1/ready-check/accept", nil, nil)
					logf("Cua al mòbil: acceptada des del mòbil (client %d %v)", code, err)
					qpMu.Lock()
					qpLast = "accepted " + time.Now().Format("15:04")
					qpMu.Unlock()
					qpNotify(c.Topic, "Partida acceptada", "A triar campio!", 2, "")
					t0 = time.Time{}
				case "decline":
					code, err := lcuDo("POST", "/lol-matchmaking/v1/ready-check/decline", nil, nil)
					logf("Cua al mòbil: rebutjada des del mòbil (client %d %v)", code, err)
					qpMu.Lock()
					qpLast = "declined " + time.Now().Format("15:04")
					qpMu.Unlock()
					t0 = time.Time{}
				}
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
					qpNotify(c.Topic, "Et toca "+what, fmt.Sprintf("Tens uns %d segons.", int(s.Timer.AdjustedTimeLeftInPhase/1000)), 5, acts)
					logf("Cua al mòbil: avís del teu torn (%s)", cur.Type)
				}
			}
		} else {
			qpTurn = 0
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
