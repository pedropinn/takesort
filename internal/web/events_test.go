package web

import (
	"bufio"
	"context"
	"encoding/json"
	"github.com/pinn/takesort/internal/importerr"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestSSEAndFailurePersistence(t *testing.T) {
	s := service(t)
	f := add(t, s, "bad.wav")
	f.Status = "queued"
	s.enrollProgress([]string{f.ID})
	if err := s.save(); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(s.Handler())
	defer server.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r, _ := http.NewRequestWithContext(ctx, "GET", server.URL+"/api/import-progress/events", nil)
	response, e := http.DefaultClient.Do(r)
	if e != nil {
		t.Fatal(e)
	}
	defer func() {
		if err := response.Body.Close(); err != nil {
			t.Error(err)
		}
	}()
	scanner := bufio.NewScanner(response.Body)
	if !scanner.Scan() || len(scanner.Text()) < 6 {
		t.Fatal("missing initial event")
	}
	f.Status = "error"
	f.Error = "permission"
	f.ErrorDetails = importerr.Details(importerr.Wrap(importerr.SourceOpen, importerr.New(importerr.SourceChanged, "changed")))
	s.finishProgress(f)
	if err := s.save(); err != nil {
		t.Fatal(err)
	}
	updates := make(chan bool, 1)
	go func() {
		for scanner.Scan() {
			if scanner.Text() != "" {
				updates <- true
				return
			}
		}
		updates <- false
	}()
	select {
	case ok := <-updates:
		if !ok {
			t.Fatal("stream closed")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("no SSE update")
	}
	cancel()
	reopened, e := Open(s.input, s.media, s.data, time.Second, 1, Settings{})
	if e != nil {
		t.Fatal(e)
	}
	w := httptest.NewRecorder()
	reopened.Handler().ServeHTTP(w, httptest.NewRequest("GET", "/api/import-progress/failures", nil))
	var failures []FailureDetail
	if e = json.Unmarshal(w.Body.Bytes(), &failures); e != nil || len(failures) != 1 || failures[0].Errors[0].Code != importerr.SourceChanged {
		t.Fatal(w.Body, e)
	}
}
