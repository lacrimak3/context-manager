package core

import (
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"go.yaml.in/yaml/v3"
)

type TreeNode struct {
	Name     string      `json:"name"`
	Path     string      `json:"path"`
	Kind     string      `json:"kind"`
	Title    string      `json:"title,omitempty"`
	Type     string      `json:"type,omitempty"`
	Status   string      `json:"status,omitempty"`
	Trust    string      `json:"trust,omitempty"`
	Demoted  bool        `json:"demoted,omitempty"`
	DocCount int         `json:"doc_count,omitempty"`
	Children []*TreeNode `json:"children,omitempty"`
}

type SpecGroup struct {
	Spec  Spec   `json:"spec"`
	Tasks []Task `json:"tasks"`
}

type WorkspaceTree struct {
	ID          string      `json:"id"`
	Knowledge   []*TreeNode `json:"knowledge"`
	Specs       []SpecGroup `json:"specs"`
	OrphanTasks []Task      `json:"orphan_tasks"`
}

func (h Home) WorkspaceTree(space string) (*WorkspaceTree, error) {
	if space != "" {
		if err := ValidateWorkspace(space); err != nil {
			return nil, err
		}
	}
	view, err := h.Load(Scope{Spaces: []string{space}})
	if err != nil {
		return nil, err
	}
	knowledgeNodes, err := h.buildKnowledgeTree(space)
	if err != nil {
		return nil, err
	}
	specs := specsIn(view, space, true)
	allTasks := tasksIn(view, space, "", true)
	tasksBySpec := map[string][]Task{}
	orphans := []Task{}
	specExists := map[string]bool{}
	for _, sp := range specs {
		specExists[sp.ID] = true
	}
	for _, t := range allTasks {
		if t.Spec != "" && specExists[t.Spec] {
			tasksBySpec[t.Spec] = append(tasksBySpec[t.Spec], t)
		} else {
			orphans = append(orphans, t)
		}
	}
	groups := make([]SpecGroup, 0, len(specs))
	for _, sp := range specs {
		list := tasksBySpec[sp.ID]
		if list == nil {
			list = []Task{}
		}
		groups = append(groups, SpecGroup{
			Spec:  sp,
			Tasks: list,
		})
	}
	return &WorkspaceTree{
		ID:          spaceName(space),
		Knowledge:   knowledgeNodes,
		Specs:       groups,
		OrphanTasks: orphans,
	}, nil
}

func (h Home) buildKnowledgeTree(space string) ([]*TreeNode, error) {
	rootRel := knowledgeSpaceRoot(space)
	rootAbs := h.path(rootRel)
	if _, err := os.Stat(rootAbs); os.IsNotExist(err) {
		return []*TreeNode{}, nil
	}
	var walk func(absDir, relDir string) ([]*TreeNode, int, error)
	walk = func(absDir, relDir string) ([]*TreeNode, int, error) {
		entries, err := os.ReadDir(absDir)
		if err != nil {
			if os.IsNotExist(err) {
				return []*TreeNode{}, 0, nil
			}
			return nil, 0, err
		}
		folders := []*TreeNode{}
		files := []*TreeNode{}
		totalDocs := 0
		for _, entry := range entries {
			name := entry.Name()
			if strings.HasPrefix(name, ".") {
				continue
			}
			childRel := relDir + "/" + name
			childAbs := filepath.Join(absDir, name)
			if entry.IsDir() {
				children, count, err := walk(childAbs, childRel)
				if err != nil {
					return nil, 0, err
				}
				folders = append(folders, &TreeNode{
					Name:     name,
					Path:     childRel,
					Kind:     "folder",
					DocCount: count,
					Children: children,
				})
				totalDocs += count
				continue
			}
			if !isMarkdown(name) {
				continue
			}
			raw, err := os.ReadFile(childAbs)
			if err != nil {
				continue
			}
			doc := h.parseDoc(childRel, string(raw))
			files = append(files, &TreeNode{
				Name:    name,
				Path:    childRel,
				Kind:    "doc",
				Title:   doc.Title,
				Type:    doc.Type,
				Status:  doc.Status,
				Trust:   doc.Trust,
				Demoted: doc.Demoted,
			})
			totalDocs++
		}
		sort.Slice(folders, func(i, j int) bool {
			return strings.ToLower(folders[i].Name) < strings.ToLower(folders[j].Name)
		})
		sort.Slice(files, func(i, j int) bool {
			ai := files[i].Name == "index.md" || files[i].Name == "start.md"
			aj := files[j].Name == "index.md" || files[j].Name == "start.md"
			if ai != aj {
				return ai
			}
			return strings.ToLower(files[i].Title) < strings.ToLower(files[j].Title)
		})
		return append(folders, files...), totalDocs, nil
	}
	nodes, _, err := walk(rootAbs, rootRel)
	return nodes, err
}

func (h Home) SaveRawDoc(relPath, content, base, by string, verify bool) (*Doc, error) {
	rel := strings.TrimSpace(filepath.ToSlash(relPath))
	if rel == "" || isReservedOKF(rel) || !documentPath(rel) {
		return nil, errf("편집할 수 없는 문서입니다: %s", relPath)
	}
	if !utf8.ValidString(content) {
		return nil, errf("UTF-8 텍스트만 저장할 수 있습니다")
	}
	by = strings.TrimSpace(by)
	if by == "" {
		by = "human"
	}
	if !validActor(by) {
		return nil, errf("작성자(by) 형식을 확인하세요: %s", by)
	}
	unlock, err := h.Lock()
	if err != nil {
		return nil, err
	}
	defer unlock()
	curRawBytes, err := os.ReadFile(h.path(rel))
	if os.IsNotExist(err) {
		return nil, errf("%w: %s", ErrNotFound, rel)
	}
	if err != nil {
		return nil, err
	}
	curRaw := string(curRawBytes)
	base = strings.TrimSpace(base)
	if base != "" {
		if headCommit, err := h.headCommit(); err == nil && headCommit != base {
			baseRaw, exists, err := h.fileAt(base, rel)
			if err != nil || !exists {
				return nil, missingBaseConflict()
			}
			if contentChangedBeyondVerified(baseRaw, curRaw) {
				merged, ok, err := h.mergeFile(curRaw, baseRaw, content)
				if err != nil || !ok {
					return nil, &ConflictError{
						Message:   "다른 곳에서 문서가 수정되었습니다. 새로고침 후 다시 저장하세요",
						Conflicts: []string{rel},
					}
				}
				content = merged
			}
		}
	}
	normalized := strings.ReplaceAll(content, "\r\n", "\n")
	if !strings.HasSuffix(normalized, "\n") {
		normalized += "\n"
	}
	now := time.Now().UTC()
	updated, err := updateFrontmatter(normalized, func(mapping *yaml.Node) error {
		setMappingNode(mapping, "generated", actorTimeNode(ActorTime{By: by, At: now.Format(time.RFC3339)}))
		return nil
	})
	if err != nil {
		updated = normalized
	}
	if verify {
		if v, err := appendVerified(updated, by, now, ""); err == nil {
			updated = v
		}
	}
	if err := writeFile(h.path(rel), updated); err != nil {
		return nil, err
	}
	commitPaths := []string{rel}
	_, layer, _, _ := locate(rel)
	if layer == LayerKnowledge {
		if synced, err := h.syncIndexesUnlocked(); err == nil {
			commitPaths = append(commitPaths, synced...)
		}
	}
	if err := h.commit("문서 수정: "+path.Base(rel), commitPaths...); err != nil {
		return nil, err
	}
	return h.Read(rel, "")
}

func (h Home) CreateDoc(space, kind, relPath, title, specID, body, by string) (*Doc, error) {
	by = strings.TrimSpace(by)
	if by == "" {
		by = "human"
	}
	title = strings.TrimSpace(title)
	switch strings.TrimSpace(kind) {
	case "spec":
		slug := strings.TrimSpace(relPath)
		if slug == "" {
			slug = slugifyTaskID(title)
		}
		if title == "" {
			title = slug
		}
		in := SpecInput{By: by}
		if strings.TrimSpace(body) != "" {
			in.Intent = Some(strings.TrimSpace(body))
		}
		sp, err := h.SpecAdd(space, slug, title, in)
		if err != nil {
			return nil, err
		}
		return h.Read(sp.Path, space)
	case "task":
		if title == "" {
			return nil, errf("작업 제목을 입력하세요")
		}
		in := TaskInput{By: by}
		if strings.TrimSpace(specID) != "" {
			in.Spec = Some(strings.TrimSpace(specID))
		}
		if strings.TrimSpace(body) != "" {
			in.Goal = Some(strings.TrimSpace(body))
		}
		t, err := h.TaskAdd(space, title, in)
		if err != nil {
			return nil, err
		}
		return h.Read(t.Path, space)
	default:
		p := strings.TrimSpace(filepath.ToSlash(relPath))
		if p == "" && title != "" {
			p = slugifyTaskID(title) + ".md"
		}
		if p == "" {
			return nil, errf("파일 경로 또는 제목을 입력하세요")
		}
		if !strings.HasSuffix(strings.ToLower(p), ".md") {
			p += ".md"
		}
		if title == "" {
			title = strings.TrimSuffix(path.Base(p), ".md")
		}
		docBody := strings.TrimSpace(body)
		if docBody == "" {
			docBody = "# " + title + "\n"
		}
		return h.WriteConcept(space, p, ConceptInput{
			Type:  Some("concept"),
			Title: Some(title),
			Body:  Some(docBody),
			By:    by,
		})
	}
}

func (h Home) CreateFolder(space, relDir string) (string, error) {
	if space != "" {
		if err := ValidateWorkspace(space); err != nil {
			return "", err
		}
	}
	cleaned := strings.Trim(strings.TrimSpace(filepath.ToSlash(relDir)), "/")
	if cleaned == "" || !cleanRelative(cleaned) {
		return "", errf("폴더 경로를 확인하세요: %s", relDir)
	}
	if err := h.ensureSpace(space); err != nil {
		return "", err
	}
	unlock, err := h.Lock()
	if err != nil {
		return "", err
	}
	defer unlock()
	targetRel := knowledgeSpaceRoot(space) + "/" + cleaned
	if err := os.MkdirAll(h.path(targetRel), 0755); err != nil {
		return "", err
	}
	indexRel := targetRel + "/index.md"
	if _, err := os.Stat(h.path(indexRel)); os.IsNotExist(err) {
		if err := writeFile(h.path(indexRel), renderDirIndex(path.Base(cleaned), nil, nil)); err != nil {
			return "", err
		}
	}
	if err := h.commit("폴더 생성: "+cleaned, indexRel); err != nil {
		return "", err
	}
	return targetRel, nil
}

func (h Home) DeleteFolder(target, space, reason string) (string, error) {
	cleaned := strings.Trim(strings.TrimSpace(filepath.ToSlash(target)), "/")
	if cleaned == "" {
		return "", errf("삭제할 폴더 경로를 지정하세요")
	}
	var rel string
	switch {
	case strings.HasPrefix(cleaned, "knowledge/"):
		rel = cleaned
	default:
		if space != "" {
			if err := ValidateWorkspace(space); err != nil {
				return "", err
			}
		}
		rel = knowledgeSpaceRoot(space) + "/" + cleaned
	}
	if !cleanRelative(rel) {
		return "", errf("폴더 경로를 확인하세요: %s", target)
	}
	parts := strings.Split(rel, "/")
	protected := rel == "knowledge" ||
		rel == "knowledge/shared" ||
		rel == "knowledge/workspaces" ||
		(len(parts) == 3 && parts[0] == "knowledge" && parts[1] == "workspaces")
	if protected || !(strings.HasPrefix(rel, "knowledge/shared/") || (len(parts) >= 4 && parts[0] == "knowledge" && parts[1] == "workspaces")) {
		return "", errf("최상위 폴더나 워크스페이스 루트는 삭제할 수 없습니다: %s", rel)
	}
	unlock, err := h.Lock()
	if err != nil {
		return "", err
	}
	defer unlock()
	info, err := os.Stat(h.path(rel))
	if os.IsNotExist(err) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", err
	}
	if !info.IsDir() {
		return "", errf("폴더가 아닙니다: %s", rel)
	}
	if err := os.RemoveAll(h.path(rel)); err != nil {
		return "", err
	}
	synced, err := h.syncIndexesUnlocked()
	if err != nil {
		return "", err
	}
	entry := "Deleted folder `" + rel + "`"
	if reason = strings.TrimSpace(reason); reason != "" {
		entry += ": " + reason
	}
	logPath, err := h.appendLog(entry)
	if err != nil {
		return "", err
	}
	paths := append([]string{rel, logPath}, synced...)
	return rel, h.commit("폴더 삭제: "+rel, paths...)
}
