package web

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"time"
)

// One producer per service, only while there are listeners. Slow clients retain
// at most the newest event and cannot stall either the producer or the worker.
func (s *Service) subscribeProgress() chan []byte {
	s.hubMu.Lock()
	defer s.hubMu.Unlock()
	if s.hubClients == nil {
		s.hubClients = map[chan []byte]bool{}
	}
	ch := make(chan []byte, 1)
	start := !s.hubRunning
	s.hubRunning = true
	s.hubClients[ch] = true
	if start {
		go s.produceProgress()
	}
	return ch
}
func (s *Service) produceProgress() {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	previous, _ := json.Marshal(s.snapshotProgress())
	for range ticker.C {
		s.hubMu.Lock()
		if len(s.hubClients) == 0 {
			s.hubRunning = false
			s.hubMu.Unlock()
			return
		}
		data, _ := json.Marshal(s.snapshotProgress())
		if !bytes.Equal(data, previous) {
			for ch := range s.hubClients {
				select {
				case ch <- data:
				default:
					select {
					case <-ch:
					default:
					}
					ch <- data
				}
			}
			previous = data
		}
		s.hubMu.Unlock()
	}
}
func (s *Service) progressEvents(w http.ResponseWriter, r *http.Request) {
	if _, ok := w.(http.Flusher); !ok {
		http.Error(w, "Streaming indisponível", 500)
		return
	}
	ch := s.subscribeProgress()
	defer func() { s.hubMu.Lock(); delete(s.hubClients, ch); s.hubMu.Unlock() }()
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("X-Accel-Buffering", "no")
	control := http.NewResponseController(w)
	send := func(data []byte) error {
		_ = control.SetWriteDeadline(time.Now().Add(20 * time.Second))
		if _, e := fmt.Fprintf(w, "data: %s\n\n", data); e != nil {
			return e
		}
		return control.Flush()
	}
	first, _ := json.Marshal(s.snapshotProgress())
	if send(first) != nil {
		return
	}
	heartbeat := time.NewTicker(15 * time.Second)
	defer heartbeat.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case data := <-ch:
			if send(data) != nil {
				return
			}
		case <-heartbeat.C:
			_ = control.SetWriteDeadline(time.Now().Add(20 * time.Second))
			if _, e := fmt.Fprint(w, ": heartbeat\n\n"); e != nil {
				return
			}
			if control.Flush() != nil {
				return
			}
		}
	}
}
