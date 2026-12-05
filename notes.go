package main

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"strings"
	"sync"
)

// Your own notes on each game ("I tilted after the first death", "their jungler camped mid"), by report date;
// shared by your own accounts, shown on the PC and on the phone.

var notesMu sync.Mutex

func notesFile() string { return profileFile("notes.json") }
func loadNotes() map[string]string {
	notesMu.Lock()
	defer notesMu.Unlock()
	m := map[string]string{}
	if b, err := os.ReadFile(notesFile()); err == nil {
		json.Unmarshal(b, &m)
	}
	return m
}
func setNote(date, text string) {
	text = strings.TrimSpace(text)
	if len(text) > 2000 {
		text = text[:2000]
	}
	m := loadNotes()
	notesMu.Lock()
	defer notesMu.Unlock()
	if text == "" {
		delete(m, date)
	} else {
		m[date] = text
	}
	b, _ := json.Marshal(m)
	os.WriteFile(notesFile(), b, 0o644)
}

func notesHandler(w http.ResponseWriter, req *http.Request) {
	if req.Method == http.MethodPost {
		var in struct{ Date, Text string }
		json.NewDecoder(io.LimitReader(req.Body, 16<<10)).Decode(&in)
		if in.Date != "" {
			setNote(in.Date, in.Text)
		}
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(loadNotes())
}
