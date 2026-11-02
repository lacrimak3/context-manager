package ctm

import (
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"time"
)

type RefreshPolicy struct{ ScanInterval, Debounce, RescanInterval time.Duration }

func DefaultPolicy() RefreshPolicy {
	return RefreshPolicy{time.Second, 300 * time.Millisecond, 60 * time.Second}
}

type Status struct {
	PID        int           `json:"pid"`
	Generation uint64        `json:"generation"`
	Documents  int           `json:"documents"`
	IndexedAt  int64         `json:"indexed_at"`
	Refreshing bool          `json:"refreshing"`
	LastError  *string       `json:"last_error"`
	History    HistoryStatus `json:"history"`
}
type MemoryService struct {
	layout      Layout
	analyzer    *Analyzer
	files       *MemoryFiles
	history     *History
	historyDone chan struct{}
	mu          sync.RWMutex
	snapshot    *Snapshot
	status      Status
	refresh     chan chan error
	stop        chan struct{}
	done        chan struct{}
	closeOnce   sync.Once
}
type fileStamp struct {
	Size     int64
	Modified time.Time
}

func stamp(l Layout) (map[string]fileStamp, error) {
	out := map[string]fileStamp{}
	err := filepath.WalkDir(l.Home, func(p string, d fs.DirEntry, e error) error {
		if e != nil {
			return e
		}
		if p != l.Home && strings.HasPrefix(d.Name(), ".") {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.Type().IsRegular() {
			info, e := d.Info()
			if e != nil {
				return e
			}
			out[p] = fileStamp{info.Size(), info.ModTime()}
		}
		return nil
	})
	return out, err
}
func OpenMemory(l Layout) (*MemoryService, error) { return OpenMemoryWithPolicy(l, DefaultPolicy()) }
func OpenMemoryWithPolicy(l Layout, p RefreshPolicy) (*MemoryService, error) {
	return openMemory(l, p, historyInterval)
}
func openMemory(l Layout, p RefreshPolicy, recordInterval time.Duration) (*MemoryService, error) {
	if p.ScanInterval <= 0 || p.RescanInterval <= 0 || p.Debounce < 0 || recordInterval <= 0 {
		return nil, errf("갱신 간격은 0보다 커야 합니다")
	}
	if e := l.Ensure(); e != nil {
		return nil, e
	}
	history, e := OpenHistory(l)
	if e != nil {
		return nil, e
	}
	_, _ = history.Record()
	opened := false
	defer func() {
		if !opened {
			history.Close()
		}
	}()
	a, e := NewAnalyzer(l)
	if e != nil {
		return nil, e
	}
	before, e := stamp(l)
	if e != nil {
		a.Close()
		return nil, e
	}
	s, e := BuildSnapshot(l, a, AnalysisCache{})
	if e != nil {
		a.Close()
		return nil, e
	}
	files := history.files
	m := &MemoryService{history: history, historyDone: make(chan struct{}), layout: l, analyzer: a, files: files, snapshot: s, status: Status{PID: os.Getpid(), Generation: 1, Documents: len(s.Catalog.Documents), IndexedAt: time.Now().Unix()}, refresh: make(chan chan error), stop: make(chan struct{}), done: make(chan struct{})}
	opened = true
	go m.watch(p, before, s.Analyzed)
	go m.recordHistory(recordInterval)
	return m, nil
}
func (m *MemoryService) Execute(q Query, s Scope) (any, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.snapshot.Execute(m.layout, q, s, m.analyzer)
}
func (m *MemoryService) Status() Status {
	m.mu.RLock()
	s := m.status
	m.mu.RUnlock()
	s.History = m.history.Status()
	return s
}
func (m *MemoryService) Guide(topic string) (Object, error) {
	s, e := Guide(topic)
	if e != nil {
		return nil, e
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	h, e := m.snapshot.Engine.HTML(s)
	return Object{"topic": topic, "content": s, "content_html": h}, e
}
func (m *MemoryService) Refresh() (Status, error) {
	reply := make(chan error, 1)
	select {
	case m.refresh <- reply:
	case <-m.stop:
		return Status{}, errf("기억 갱신이 중단됐습니다")
	}
	select {
	case e := <-reply:
		return m.Status(), e
	case <-m.stop:
		return Status{}, errf("기억 갱신이 중단됐습니다")
	}
}
func (m *MemoryService) WriteDocument(path, content string, version *string, create bool) (any, error) {
	if e := m.files.Write(path, content, version, create); e != nil {
		return nil, e
	}
	if _, e := m.Refresh(); e != nil {
		return nil, e
	}
	return m.Execute(Query{Kind: "Read", Target: path}, Scope{All: true})
}
func (m *MemoryService) watch(p RefreshPolicy, previous map[string]fileStamp, cache AnalysisCache) {
	defer close(m.done)
	ticker := time.NewTicker(p.ScanInterval)
	defer ticker.Stop()
	lastFull := time.Now()
	for {
		var replies []chan error
		forced := false
		select {
		case <-m.stop:
			return
		case r := <-m.refresh:
			replies = append(replies, r)
			forced = true
		case <-ticker.C:
		}
		current, err := stamp(m.layout)
		if err == nil && !forced && reflect.DeepEqual(current, previous) && time.Since(lastFull) < p.RescanInterval {
			continue
		}
		if err == nil && !forced && p.Debounce > 0 {
			timer := time.NewTimer(p.Debounce)
			select {
			case <-timer.C:
			case r := <-m.refresh:
				replies = append(replies, r)
			case <-m.stop:
				timer.Stop()
				return
			}
			timer.Stop()
		}
		m.mu.Lock()
		m.status.Refreshing = true
		m.mu.Unlock()
		var next *Snapshot
		if err == nil {
			current, err = stamp(m.layout)
		}
		if err == nil {
			next, err = BuildSnapshot(m.layout, m.analyzer, cache)
		}
		m.mu.Lock()
		if err != nil {
			m.status.LastError = ptr(err.Error())
		} else {
			old := m.snapshot
			m.snapshot = next
			m.status.Generation++
			m.status.Documents = len(next.Catalog.Documents)
			m.status.IndexedAt = time.Now().Unix()
			m.status.LastError = nil
			old.Engine.Close()
			cache = next.Analyzed
			previous = current
			lastFull = time.Now()
		}
		m.status.Refreshing = false
		m.mu.Unlock()
		for _, r := range replies {
			r <- err
		}
	}
}
func (m *MemoryService) Close() {
	m.closeOnce.Do(func() {
		close(m.stop)
		m.history.Close()
		<-m.historyDone
		<-m.done
		m.mu.Lock()
		defer m.mu.Unlock()
		m.snapshot.Engine.Close()
		m.analyzer.Close()
	})
}
