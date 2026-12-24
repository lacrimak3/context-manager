package store

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	headFile   = "HEAD"
	objectsDir = "objects"
	revsDir    = "revs"
)

type Change struct {
	Path string `json:"path"`
	Kind string `json:"kind"`
}

type revision struct {
	Seq     int               `json:"seq"`
	ID      string            `json:"id"`
	Parent  string            `json:"parent,omitempty"`
	At      int64             `json:"at"`
	Subject string            `json:"subject"`
	Body    string            `json:"body,omitempty"`
	Paths   []string          `json:"paths"`
	Tree    map[string]string `json:"tree"`
}

func ExpandHome(p string) (string, error) {
	if p != "~" && !strings.HasPrefix(p, "~/") {
		return p, nil
	}
	user, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(user, strings.TrimPrefix(p, "~")), nil
}

func WriteFile(target, content string) error {
	return writeBytes(target, []byte(content), 0644)
}

func writeBytes(target string, data []byte, perm os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(target), 0755); err != nil {
		return err
	}
	temp, err := os.CreateTemp(filepath.Dir(target), ".ctm-save-")
	if err != nil {
		return err
	}
	defer os.Remove(temp.Name())
	if err = temp.Chmod(perm); err == nil {
		_, err = temp.Write(data)
	}
	if closeErr := temp.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(temp.Name(), target)
}

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func hasHiddenSegment(rel string) bool {
	for _, part := range strings.Split(rel, "/") {
		if strings.HasPrefix(part, ".") {
			return true
		}
	}
	return false
}

func isTrackedPath(rel string) bool {
	if rel == "" || strings.Contains(rel, "\\") || filepath.IsAbs(rel) {
		return false
	}
	if hasHiddenSegment(rel) {
		return false
	}
	return rel == "skills/skills.json" ||
		strings.HasPrefix(rel, KnowledgeRoot+"/") ||
		strings.HasPrefix(rel, "skills/own/")
}

func (s Store) objectPath(hash string) string {
	return s.State(objectsDir + "/" + hash)
}

func (s Store) putObject(data []byte) (string, error) {
	hash := sha256Hex(data)
	target := s.objectPath(hash)
	if _, err := os.Stat(target); err == nil {
		return hash, nil
	}
	if err := writeBytes(target, data, 0644); err != nil {
		return "", err
	}
	return hash, nil
}

func (s Store) getObject(hash string) (string, bool, error) {
	if hash == "" {
		return "", false, nil
	}
	raw, err := os.ReadFile(s.objectPath(hash))
	if os.IsNotExist(err) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return string(raw), true, nil
}

func (s Store) computeRevID(r revision) string {
	var b strings.Builder
	fmt.Fprintf(&b, "seq:%d\nparent:%s\nat:%d\nsubject:%s\nbody:%s\n", r.Seq, r.Parent, r.At, r.Subject, r.Body)
	keys := make([]string, 0, len(r.Tree))
	for k := range r.Tree {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		b.WriteString(k + ":" + r.Tree[k] + "\n")
	}
	return sha256Hex([]byte(b.String()))[:40]
}

func (s Store) writeRev(r *revision) error {
	if r.Paths == nil {
		r.Paths = []string{}
	}
	if r.Tree == nil {
		r.Tree = map[string]string{}
	}
	r.ID = s.computeRevID(*r)
	raw, err := json.Marshal(r)
	if err != nil {
		return err
	}
	revFile := s.State(fmt.Sprintf("%s/%06d-%s.json", revsDir, r.Seq, r.ID))
	if err := writeBytes(revFile, raw, 0644); err != nil {
		return err
	}
	return writeBytes(s.State(headFile), []byte(r.ID+"\n"), 0644)
}

func (s Store) listRevs() ([]*revision, error) {
	entries, err := os.ReadDir(s.State(revsDir))
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	revs := make([]*revision, 0, len(entries))
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".json") {
			continue
		}
		raw, err := os.ReadFile(s.State(revsDir + "/" + name))
		if err != nil {
			continue
		}
		var r revision
		if err := json.Unmarshal(raw, &r); err != nil || r.ID == "" {
			continue
		}
		if r.Tree == nil {
			r.Tree = map[string]string{}
		}
		if r.Paths == nil {
			r.Paths = []string{}
		}
		revs = append(revs, &r)
	}
	sort.Slice(revs, func(i, j int) bool {
		if revs[i].Seq != revs[j].Seq {
			return revs[i].Seq > revs[j].Seq
		}
		return revs[i].ID > revs[j].ID
	})
	return revs, nil
}

func (s Store) loadRevByID(id string) (*revision, bool, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, false, nil
	}
	revs, err := s.listRevs()
	if err != nil {
		return nil, false, err
	}
	for _, r := range revs {
		if r.ID == id || strings.HasPrefix(r.ID, id) {
			return r, true, nil
		}
	}
	return nil, false, nil
}

func (s Store) loadHead() (*revision, error) {
	raw, err := os.ReadFile(s.State(headFile))
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	id := strings.TrimSpace(string(raw))
	if id == "" {
		return nil, nil
	}
	r, ok, err := s.loadRevByID(id)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, nil
	}
	return r, nil
}

func (s Store) scanTrackedFiles() (map[string]string, error) {
	tree := map[string]string{}
	roots := []string{KnowledgeRoot, "skills/own", "skills/skills.json"}
	for _, root := range roots {
		abs := s.Path(root)
		info, err := os.Stat(abs)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if !info.IsDir() {
			if isTrackedPath(root) {
				raw, err := os.ReadFile(abs)
				if err != nil {
					return nil, err
				}
				hash, err := s.putObject(raw)
				if err != nil {
					return nil, err
				}
				tree[root] = hash
			}
			continue
		}
		err = filepath.WalkDir(abs, func(p string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if p != abs && strings.HasPrefix(d.Name(), ".") {
				if d.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			if !d.Type().IsRegular() {
				return nil
			}
			rel, err := filepath.Rel(s.Dir, p)
			if err != nil {
				return err
			}
			rel = filepath.ToSlash(rel)
			if !isTrackedPath(rel) {
				return nil
			}
			raw, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			hash, err := s.putObject(raw)
			if err != nil {
				return err
			}
			tree[rel] = hash
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	return tree, nil
}

func (s Store) initVCSUnlocked() error {
	head, err := s.loadHead()
	if err != nil {
		return err
	}
	if head != nil {
		return nil
	}
	if err := os.MkdirAll(s.State(objectsDir), 0755); err != nil {
		return err
	}
	if err := os.MkdirAll(s.State(revsDir), 0755); err != nil {
		return err
	}
	tree, err := s.scanTrackedFiles()
	if err != nil {
		return err
	}
	paths := make([]string, 0, len(tree))
	for k := range tree {
		paths = append(paths, k)
	}
	sort.Strings(paths)
	return s.writeRev(&revision{
		Seq:     1,
		At:      time.Now().Unix(),
		Subject: "ctm 시작",
		Paths:   paths,
		Tree:    tree,
	})
}

func splitMessage(message string) (subject, body string) {
	message = strings.ReplaceAll(strings.TrimSpace(message), "\r\n", "\n")
	head, rest, ok := strings.Cut(message, "\n")
	if !ok {
		return head, ""
	}
	return strings.TrimSpace(head), strings.TrimSpace(rest)
}

func matchFilterPaths(rel string, paths []string) bool {
	if len(paths) == 0 {
		return true
	}
	for _, raw := range paths {
		p := strings.TrimSuffix(strings.TrimPrefix(filepath.ToSlash(strings.TrimSpace(raw)), "./"), "/")
		if p == "" {
			continue
		}
		if rel == p || strings.HasPrefix(rel, p+"/") {
			return true
		}
	}
	return false
}

func (s Store) Status(paths ...string) ([]Change, error) {
	head, err := s.loadHead()
	if err != nil {
		return nil, err
	}
	baseTree := map[string]string{}
	if head != nil {
		baseTree = head.Tree
	}
	workTree := map[string]string{}
	roots := []string{KnowledgeRoot, "skills/own", "skills/skills.json"}
	for _, root := range roots {
		abs := s.Path(root)
		info, err := os.Stat(abs)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if !info.IsDir() {
			if isTrackedPath(root) && matchFilterPaths(root, paths) {
				raw, err := os.ReadFile(abs)
				if err == nil {
					workTree[root] = sha256Hex(raw)
				}
			}
			continue
		}
		_ = filepath.WalkDir(abs, func(p string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return nil
			}
			if p != abs && strings.HasPrefix(d.Name(), ".") {
				if d.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			if !d.Type().IsRegular() {
				return nil
			}
			rel, err := filepath.Rel(s.Dir, p)
			if err != nil {
				return nil
			}
			rel = filepath.ToSlash(rel)
			if !isTrackedPath(rel) || !matchFilterPaths(rel, paths) {
				return nil
			}
			raw, err := os.ReadFile(p)
			if err == nil {
				workTree[rel] = sha256Hex(raw)
			}
			return nil
		})
	}

	changes := []Change{}
	for rel, workHash := range workTree {
		baseHash, existed := baseTree[rel]
		if !existed {
			changes = append(changes, Change{Path: rel, Kind: "added"})
		} else if baseHash != workHash {
			changes = append(changes, Change{Path: rel, Kind: "modified"})
		}
	}
	for rel := range baseTree {
		if !matchFilterPaths(rel, paths) {
			continue
		}
		if _, exists := workTree[rel]; !exists {
			changes = append(changes, Change{Path: rel, Kind: "deleted"})
		}
	}
	sort.Slice(changes, func(i, j int) bool { return changes[i].Path < changes[j].Path })
	return changes, nil
}

func (s Store) IsTracked(rel string) bool {
	rel = strings.TrimSuffix(strings.TrimPrefix(filepath.ToSlash(strings.TrimSpace(rel)), "./"), "/")
	head, err := s.loadHead()
	if err != nil || head == nil {
		return false
	}
	for p := range head.Tree {
		if p == rel || strings.HasPrefix(p, rel+"/") {
			return true
		}
	}
	return false
}

func (s Store) ApprovedAll(paths []string) (map[string]string, error) {
	out := map[string]string{}
	if len(paths) == 0 {
		return out, nil
	}
	head, err := s.loadHead()
	if err != nil || head == nil {
		return out, err
	}
	for _, rel := range paths {
		hash, ok := head.Tree[rel]
		if !ok {
			continue
		}
		content, exists, err := s.getObject(hash)
		if err != nil {
			return nil, err
		}
		if exists {
			out[rel] = content
		}
	}
	return out, nil
}

func (s Store) Approved(rel string) (string, bool, error) {
	head, err := s.loadHead()
	if err != nil || head == nil {
		return "", false, err
	}
	hash, ok := head.Tree[rel]
	if !ok {
		return "", false, nil
	}
	return s.getObject(hash)
}

func (s Store) HeadCommit() (string, error) {
	raw, err := os.ReadFile(s.State(headFile))
	if err != nil {
		if os.IsNotExist(err) {
			return "", errf("저장소 HEAD가 없습니다")
		}
		return "", err
	}
	id := strings.TrimSpace(string(raw))
	if id == "" {
		return "", errf("저장소 HEAD가 비어 있습니다")
	}
	return id, nil
}

func (s Store) Revision() string {
	rev, err := s.HeadCommit()
	if err != nil {
		return ""
	}
	return rev
}

func (s Store) FileAt(rev, rel string) (string, bool, error) {
	rev = strings.TrimSpace(rev)
	if rev == "" || strings.HasPrefix(rev, "-") || strings.ContainsAny(rev, " \t\r\n:") {
		return "", false, nil
	}
	r, ok, err := s.loadRevByID(rev)
	if err != nil || !ok {
		return "", false, err
	}
	hash, exists := r.Tree[rel]
	if !exists {
		return "", false, nil
	}
	return s.getObject(hash)
}

func mergeFileText(s string) string {
	s = strings.TrimSpace(strings.ReplaceAll(s, "\r\n", "\n"))
	if s == "" {
		return ""
	}
	return s + "\n"
}

func (s Store) MergeFile(current, base, incoming string) (string, bool, error) {
	merged, conflict := Diff3Merge(current, base, incoming)
	return merged, conflict, nil
}

func (s Store) Commit(message string, paths ...string) error {
	if len(paths) == 0 {
		return nil
	}
	if err := s.initVCSUnlocked(); err != nil {
		return err
	}
	head, err := s.loadHead()
	if err != nil {
		return err
	}
	baseTree := map[string]string{}
	parentID := ""
	seq := 1
	if head != nil {
		baseTree = head.Tree
		parentID = head.ID
		seq = head.Seq + 1
	}
	nextTree := make(map[string]string, len(baseTree))
	for k, v := range baseTree {
		nextTree[k] = v
	}

	for _, raw := range paths {
		p := strings.TrimSuffix(strings.TrimPrefix(filepath.ToSlash(strings.TrimSpace(raw)), "./"), "/")
		if p == "" {
			continue
		}
		abs := s.Path(p)
		info, err := os.Stat(abs)
		if os.IsNotExist(err) {
			delete(nextTree, p)
			prefix := p + "/"
			for k := range nextTree {
				if strings.HasPrefix(k, prefix) {
					delete(nextTree, k)
				}
			}
			continue
		}
		if err != nil {
			return err
		}
		if !info.IsDir() {
			if !isTrackedPath(p) {
				continue
			}
			data, err := os.ReadFile(abs)
			if err != nil {
				return err
			}
			hash, err := s.putObject(data)
			if err != nil {
				return err
			}
			nextTree[p] = hash
			continue
		}
		prefix := p + "/"
		for k := range nextTree {
			if strings.HasPrefix(k, prefix) {
				delete(nextTree, k)
			}
		}
		err = filepath.WalkDir(abs, func(fp string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if fp != abs && strings.HasPrefix(d.Name(), ".") {
				if d.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			if !d.Type().IsRegular() {
				return nil
			}
			rel, err := filepath.Rel(s.Dir, fp)
			if err != nil {
				return err
			}
			rel = filepath.ToSlash(rel)
			if !isTrackedPath(rel) {
				return nil
			}
			data, err := os.ReadFile(fp)
			if err != nil {
				return err
			}
			hash, err := s.putObject(data)
			if err != nil {
				return err
			}
			nextTree[rel] = hash
			return nil
		})
		if err != nil {
			return err
		}
	}

	changed := []string{}
	for k, v := range nextTree {
		if baseTree[k] != v {
			changed = append(changed, k)
		}
	}
	for k := range baseTree {
		if _, ok := nextTree[k]; !ok {
			changed = append(changed, k)
		}
	}
	if len(changed) == 0 {
		return nil
	}
	sort.Strings(changed)
	subject, body := splitMessage(message)
	return s.writeRev(&revision{
		Seq:     seq,
		Parent:  parentID,
		At:      time.Now().Unix(),
		Subject: subject,
		Body:    body,
		Paths:   changed,
		Tree:    nextTree,
	})
}

func (s Store) Restore(rel string) error {
	content, ok, err := s.Approved(rel)
	if err != nil {
		return err
	}
	if !ok {
		if err := os.Remove(s.Path(rel)); err != nil && !os.IsNotExist(err) {
			return err
		}
		return nil
	}
	return WriteFile(s.Path(rel), content)
}

func (s Store) Revert(hash, message string) error {
	target, ok, err := s.loadRevByID(hash)
	if err != nil {
		return err
	}
	if !ok {
		return errf("%w: 이력 %s", ErrNotFound, hash)
	}
	head, err := s.loadHead()
	if err != nil {
		return err
	}
	if head == nil {
		return errf("%w: 저장소 HEAD가 없습니다", ErrNotFound)
	}
	parentTree := map[string]string{}
	if target.Parent != "" {
		parent, found, err := s.loadRevByID(target.Parent)
		if err != nil {
			return err
		}
		if found {
			parentTree = parent.Tree
		}
	}

	type pendingOp struct {
		path    string
		remove  bool
		content string
	}
	ops := []pendingOp{}
	commitPaths := []string{}

	for _, rel := range target.Paths {
		baseHash := target.Tree[rel]
		incHash := parentTree[rel]
		curHash := head.Tree[rel]
		if baseHash == incHash || curHash == incHash {
			continue
		}
		if curHash == baseHash {
			if incHash == "" {
				ops = append(ops, pendingOp{path: rel, remove: true})
			} else {
				content, exists, err := s.getObject(incHash)
				if err != nil {
					return err
				}
				if !exists {
					return errf("%w: 원본 데이터를 찾을 수 없습니다", ErrConflict)
				}
				ops = append(ops, pendingOp{path: rel, content: content})
			}
			commitPaths = append(commitPaths, rel)
			continue
		}
		if curHash == "" || baseHash == "" || incHash == "" {
			return errf("%w: %s", ErrConflict, rel)
		}
		curText, ok1, err := s.getObject(curHash)
		if err != nil || !ok1 {
			return errf("%w: %s", ErrConflict, rel)
		}
		baseText, ok2, err := s.getObject(baseHash)
		if err != nil || !ok2 {
			return errf("%w: %s", ErrConflict, rel)
		}
		incText, ok3, err := s.getObject(incHash)
		if err != nil || !ok3 {
			return errf("%w: %s", ErrConflict, rel)
		}
		merged, conflict, err := s.MergeFile(curText, baseText, incText)
		if err != nil {
			return err
		}
		if conflict {
			return errf("%w: %s", ErrConflict, rel)
		}
		ops = append(ops, pendingOp{path: rel, content: merged})
		commitPaths = append(commitPaths, rel)
	}

	if len(ops) == 0 {
		return nil
	}
	for _, op := range ops {
		if op.remove {
			if err := os.Remove(s.Path(op.path)); err != nil && !os.IsNotExist(err) {
				return err
			}
		} else {
			if err := WriteFile(s.Path(op.path), op.content); err != nil {
				return err
			}
		}
	}
	return s.Commit(message, commitPaths...)
}

func (s Store) Diff(rel string) (string, error) {
	oldContent, oldExists, err := s.Approved(rel)
	if err != nil {
		return "", err
	}
	raw, err := os.ReadFile(s.Path(rel))
	newExists := err == nil
	if err != nil && !os.IsNotExist(err) {
		return "", err
	}
	return UnifiedDiff(rel, oldContent, string(raw), oldExists, newExists), nil
}

func (s Store) revTreeDiff(fromTree, toTree map[string]string, filterRel string) (string, error) {
	pathSet := map[string]bool{}
	for k := range fromTree {
		if filterRel == "" || k == filterRel {
			pathSet[k] = true
		}
	}
	for k := range toTree {
		if filterRel == "" || k == filterRel {
			pathSet[k] = true
		}
	}
	paths := make([]string, 0, len(pathSet))
	for k := range pathSet {
		paths = append(paths, k)
	}
	sort.Strings(paths)
	var b strings.Builder
	for _, p := range paths {
		fh, fOk := fromTree[p]
		th, tOk := toTree[p]
		if fOk == tOk && fh == th {
			continue
		}
		var fromContent, toContent string
		if fOk {
			fromContent, _, _ = s.getObject(fh)
		}
		if tOk {
			toContent, _, _ = s.getObject(th)
		}
		b.WriteString(UnifiedDiff(p, fromContent, toContent, fOk, tOk))
	}
	return b.String(), nil
}

func parseSeq(name string) int {
	prefix, _, ok := strings.Cut(name, "-")
	if !ok {
		return 0
	}
	n, _ := strconv.Atoi(prefix)
	return n
}

func init() {
	_ = parseSeq
}
