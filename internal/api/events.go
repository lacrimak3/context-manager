package api

import (
	"context"
	"io"
	"net/http"
	"time"
)

func (s *Server) NotifyRevision() {
	rev := s.home.Revision()
	if rev == "" {
		return
	}
	s.eventsMu.Lock()
	changed := rev != s.lastRev
	s.lastRev = rev
	if changed {
		for ch := range s.subs {
			select {
			case ch <- rev:
			default:
				select {
				case <-ch:
				default:
				}
				select {
				case ch <- rev:
				default:
				}
			}
		}
	}
	s.eventsMu.Unlock()
}

func (s *Server) ensureWatcherLocked() {
	if s.watcherActive || s.closed {
		return
	}
	s.watcherActive = true
	stopCh := s.stopCh
	go func() {
		ticker := time.NewTicker(time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-stopCh:
				return
			case <-ticker.C:
				s.eventsMu.Lock()
				if s.closed || len(s.subs) == 0 {
					s.watcherActive = false
					s.eventsMu.Unlock()
					return
				}
				s.eventsMu.Unlock()
				s.NotifyRevision()
			}
		}
	}()
}

func (s *Server) subscribeRevision(ctx context.Context) (<-chan string, string) {
	ch := make(chan string, 4)
	rev := s.home.Revision()
	s.eventsMu.Lock()
	if s.closed {
		close(ch)
		s.eventsMu.Unlock()
		return ch, rev
	}
	s.subs[ch] = struct{}{}
	if rev != "" {
		s.lastRev = rev
	}
	s.ensureWatcherLocked()
	s.eventsMu.Unlock()

	go func() {
		<-ctx.Done()
		s.eventsMu.Lock()
		if _, ok := s.subs[ch]; ok {
			delete(s.subs, ch)
			close(ch)
		}
		s.eventsMu.Unlock()
	}()
	return ch, rev
}

func (s *Server) Close() error {
	s.eventsMu.Lock()
	if !s.closed {
		s.closed = true
		close(s.stopCh)
		for ch := range s.subs {
			delete(s.subs, ch)
			close(ch)
		}
		s.watcherActive = false
	}
	s.eventsMu.Unlock()
	return nil
}

func (s *Server) serveEvents(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, &Error{Code: CodeFailed, Message: "스트리밍을 지원하지 않습니다"})
		return
	}
	ch, initialRev := s.subscribeRevision(r.Context())

	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")

	writeEvent := func(rev string) bool {
		if _, err := io.WriteString(w, "event: revision\ndata: "+rev+"\n\n"); err != nil {
			return false
		}
		flusher.Flush()
		return true
	}

	if !writeEvent(initialRev) {
		return
	}

	ping := time.NewTicker(25 * time.Second)
	defer ping.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case nextRev, ok := <-ch:
			if !ok {
				return
			}
			if !writeEvent(nextRev) {
				return
			}
		case <-ping.C:
			if _, err := io.WriteString(w, ": ping\n\n"); err != nil {
				return
			}
			flusher.Flush()
		}
	}
}
