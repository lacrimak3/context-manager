package ctm

import (
	"bufio"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"os"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

const (
	memoMaxRunes = 1200
	memoMaxLines = 20
	// A read counts as reuse only after the session that wrote the memo is
	// likely over.
	reuseDelay = 30 * time.Minute
)

func randomHex(bytes int) string {
	raw := make([]byte, bytes)
	_, _ = rand.Read(raw)
	return hex.EncodeToString(raw)
}

// Memo captures one thing worth finding again. Memos are only ever added;
// tidying later promotes or drops them.
func (h Home) Memo(space, content, source string) (*Doc, error) {
	content = strings.TrimSpace(strings.ReplaceAll(content, "\r\n", "\n"))
	source = strings.Join(strings.Fields(source), " ")
	if content == "" {
		return nil, errf("남길 내용을 작성하세요")
	}
	if utf8.RuneCountInString(content) > memoMaxRunes || lineCount(content) > memoMaxLines {
		return nil, errf("메모는 %d자, %d줄 이내로 작성하세요. 진행 상황은 작업 문서에 남깁니다", memoMaxRunes, memoMaxLines)
	}
	if source == "" {
		return nil, errf("--source에 근거를 지정하세요 (파일 경로, 커밋, URL, 사용자 발언 등)")
	}
	if err := h.ensureSpace(space); err != nil {
		return nil, err
	}
	unlock, err := h.Lock()
	if err != nil {
		return nil, err
	}
	defer unlock()
	now := time.Now()
	path := spaceRoot(space) + "/" + LayerMemos + "/" + now.Format("20060102-150405") + "-" + randomHex(2) + ".md"
	text := header([2]string{"created", now.Format(time.RFC3339)}, [2]string{"source", source}) + "\n" + content + "\n"
	if err := writeFile(h.path(path), text); err != nil {
		return nil, err
	}
	if err := h.commit("메모 추가: "+path, path); err != nil {
		return nil, err
	}
	return h.parseDoc(path, text), nil
}

type usageEntry struct {
	Time int64  `json:"t"`
	Path string `json:"path"`
}

// Usage summarizes how a document has been read by agents.
type Usage struct {
	Reads    int   `json:"reads"`
	LastRead int64 `json:"last_read,omitempty"`
}

// recordRead notes that an agent opened a document through ctm.
func (h Home) recordRead(path string) {
	line, _ := json.Marshal(usageEntry{time.Now().Unix(), path})
	file, err := os.OpenFile(h.state("usage.jsonl"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
	if err != nil {
		return
	}
	_, _ = file.Write(append(line, '\n'))
	_ = file.Close()
}

func (h Home) usageLog() ([]usageEntry, error) {
	file, err := os.Open(h.state("usage.jsonl"))
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer file.Close()
	entries := []usageEntry{}
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		var entry usageEntry
		if json.Unmarshal(scanner.Bytes(), &entry) == nil && entry.Path != "" {
			entries = append(entries, entry)
		}
	}
	return entries, scanner.Err()
}

func createdAt(doc *Doc) time.Time {
	created, _ := time.Parse(time.RFC3339, metaText(doc.Meta, "created"))
	return created
}

// usage counts reads per document. A memo read soon after it was written is
// the writer checking its own work, not reuse.
func (h Home) usage(view *View) (map[string]Usage, error) {
	entries, err := h.usageLog()
	if err != nil {
		return nil, err
	}
	out := map[string]Usage{}
	for _, entry := range entries {
		doc := view.find(entry.Path)
		if doc == nil {
			continue
		}
		if doc.Layer == LayerMemos && time.Unix(entry.Time, 0).Before(createdAt(doc).Add(reuseDelay)) {
			continue
		}
		stats := out[entry.Path]
		stats.Reads++
		stats.LastRead = max(stats.LastRead, entry.Time)
		out[entry.Path] = stats
	}
	return out, nil
}

// pruneUsage drops log entries for documents that no longer exist.
func (h Home) pruneUsage() {
	entries, err := h.usageLog()
	if err != nil || len(entries) == 0 {
		return
	}
	var kept strings.Builder
	for _, entry := range entries {
		if _, err := os.Stat(h.path(entry.Path)); err == nil {
			line, _ := json.Marshal(entry)
			kept.Write(append(line, '\n'))
		}
	}
	_ = writeFile(h.state("usage.jsonl"), kept.String())
}

// Hit is one search result.
type Hit struct {
	Path        string  `json:"path"`
	Layer       string  `json:"layer"`
	Space       string  `json:"space"`
	Title       string  `json:"title"`
	Description string  `json:"description,omitempty"`
	Line        int     `json:"line"`
	Snippet     string  `json:"snippet"`
	Score       float64 `json:"score"`
}

func fold(text string) string { return strings.ToLower(norm.NFKC.String(text)) }

// Search ranks documents by how many query words they contain. Matching is by
// substring, which suits Korean word endings and needs no index at this size.
func (h Home) Search(query string, scope Scope, layers []string, limit int, allTerms bool) ([]Hit, error) {
	terms := strings.Fields(fold(query))
	if len(terms) == 0 {
		return nil, errf("검색어를 입력하세요")
	}
	if limit < 1 || limit > 200 {
		return nil, errf("결과 수는 1부터 200까지 지정하세요")
	}
	view, err := h.Load(scope)
	if err != nil {
		return nil, err
	}
	hits := []Hit{}
	for _, doc := range view.Docs {
		if len(layers) > 0 && !contains(layers, doc.Layer) {
			continue
		}
		head, body := fold(doc.Title+"\n"+doc.Description+"\n"+doc.Path), fold(doc.Body)
		score, matched := 0.0, 0
		for _, term := range terms {
			inHead, count := strings.Contains(head, term), strings.Count(body, term)
			if !inHead && count == 0 {
				continue
			}
			matched++
			if inHead {
				score += 3
			}
			if count > 0 {
				score += 1 + 0.2*float64(min(count, 5))
			}
		}
		if matched == 0 || allTerms && matched < len(terms) {
			continue
		}
		score += 2 * float64(matched-1)
		hit := Hit{Path: doc.Path, Layer: doc.Layer, Space: doc.Space, Title: doc.Title, Description: doc.Description, Score: score}
		offset := lineCount(doc.Source) - lineCount(doc.Body)
		for i, line := range strings.Split(doc.Body, "\n") {
			folded := fold(line)
			for _, term := range terms {
				if hit.Line == 0 && strings.Contains(folded, term) {
					hit.Line, hit.Snippet = offset+i+1, shorten(line, 160)
				}
			}
		}
		hits = append(hits, hit)
	}
	rank := map[string]int{LayerNotes: 0, LayerTasks: 1, LayerMemos: 2}
	sort.SliceStable(hits, func(i, j int) bool {
		a, b := hits[i], hits[j]
		if a.Score != b.Score {
			return a.Score > b.Score
		}
		if rank[a.Layer] != rank[b.Layer] {
			return rank[a.Layer] < rank[b.Layer]
		}
		return a.Path < b.Path
	})
	if len(hits) > limit {
		hits = hits[:limit]
	}
	return hits, nil
}
