package core

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"
)

type MigrateResult struct {
	Concepts int `json:"concepts"`
	Drafts   int `json:"drafts"`
	Tasks    int `json:"tasks"`
	Indexes  int `json:"indexes"`
}

func upgradeFrontmatter(source, defaultType, defaultStatus string, now time.Time) (string, error) {
	head, _ := splitFrontmatter(source)
	meta, err := parseMeta(head)
	if err != nil {
		return source, err
	}
	return updateFrontmatter(source, func(mapping *yaml.Node) error {
		if metaText(meta, "type") == "" {
			setMappingNode(mapping, "type", stringNode(defaultType))
		}
		if metaText(meta, "status") == "" {
			setMappingNode(mapping, "status", stringNode(defaultStatus))
		}
		if findMappingNode(mapping, "generated") == nil {
			at := metaText(meta, "created")
			if at == "" {
				at = metaText(meta, "verified")
			}
			if at == "" {
				at = now.UTC().Format(time.RFC3339)
			}
			setMappingNode(mapping, "generated", actorTimeNode(ActorTime{By: "process:ctm-migrate", At: at}))
		}
		if legacySource := metaText(meta, "source"); legacySource != "" && findMappingNode(mapping, "sources") == nil {
			setMappingNode(mapping, "sources", sourcesNode([]SourceRef{{Resource: legacySource}}))
			removeMappingKey(mapping, "source")
		}
		if legacyVerified := metaText(meta, "verified"); legacyVerified != "" {
			if node := findMappingNode(mapping, "verified"); node != nil && node.Kind == yaml.ScalarNode {
				setMappingNode(mapping, "verified", &yaml.Node{
					Kind:    yaml.SequenceNode,
					Content: []*yaml.Node{actorTimeNode(ActorTime{By: "process:ctm-migrate", At: legacyVerified})},
				})
			}
		}
		return nil
	})
}

func upgradeTaskSource(source string, now time.Time) (string, error) {
	head, body := splitFrontmatter(source)
	meta, err := parseMeta(head)
	if err != nil {
		return source, err
	}
	updated, err := updateFrontmatter(source, func(mapping *yaml.Node) error {
		setMappingNode(mapping, "type", stringNode("task"))
		if status := metaText(meta, "status"); status == "" {
			setMappingNode(mapping, "status", stringNode("todo"))
		} else if status == "blocked" {
			setMappingNode(mapping, "status", stringNode("waiting"))
		}
		if findMappingNode(mapping, "generated") == nil {
			at := metaText(meta, "updated")
			if at == "" {
				at = now.UTC().Format(time.RFC3339)
			}
			setMappingNode(mapping, "generated", actorTimeNode(ActorTime{By: "process:ctm-migrate", At: at}))
		}
		removeMappingKey(mapping, "updated")
		for _, pair := range [][2]string{
			{"id", "x-id"},
			{"priority", "x-priority"},
			{"owner", "x-owner"},
			{"spec", "x-spec"},
		} {
			oldKey, newKey := pair[0], pair[1]
			if val := metaText(meta, oldKey); val != "" {
				if findMappingNode(mapping, newKey) == nil {
					setMappingNode(mapping, newKey, stringNode(val))
				}
				removeMappingKey(mapping, oldKey)
			}
		}
		return nil
	})
	if err != nil {
		return source, err
	}
	newHead, _ := splitFrontmatter(updated)
	checks := parseChecklist(body)
	if len(checks) > 0 {
		items := make([]string, 0, len(checks))
		for _, item := range checks {
			if item.Checked {
				items = append(items, "[x] "+item.Text)
			} else {
				items = append(items, "[ ] "+item.Text)
			}
		}
		body = setSection(body, sectionDone, checklistText(items, nil))
	}
	return "---\n" + newHead + "---\n" + body, nil
}
func needsTaskMigration(doc *Doc) bool {
	if doc.Type != "task" || doc.Status == "blocked" || doc.Generated == nil {
		return true
	}
	for _, legacy := range []string{"id", "updated", "priority", "owner", "spec"} {
		if metaText(doc.Meta, legacy) != "" {
			return true
		}
	}
	sec := section(doc.Body, sectionDone)
	for _, line := range strings.Split(strings.ReplaceAll(sec, "\r\n", "\n"), "\n") {
		trimmed := strings.TrimSpace(line)
		if plainBulletRegexp.MatchString(trimmed) && !checkItemPattern.MatchString(trimmed) {
			return true
		}
	}
	return false
}

func (h Home) Migrate() (*MigrateResult, error) {
	unlock, err := h.Lock()
	if err != nil {
		return nil, err
	}
	defer unlock()
	result := &MigrateResult{}
	now := time.Now().UTC()
	touched := []string{}

	moveFiles := func(srcDir, dstDir, kind string) error {
		if _, err := os.Stat(h.path(srcDir)); os.IsNotExist(err) {
			return nil
		}
		return filepath.WalkDir(h.path(srcDir), func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !isMarkdown(d.Name()) {
				return err
			}
			rel, err := filepath.Rel(h.path(srcDir), p)
			if err != nil {
				return err
			}
			rel = filepath.ToSlash(rel)
			oldRel := srcDir + "/" + rel
			newRel := dstDir + "/" + rel
			raw, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			content := string(raw)
			switch kind {
			case "concept":
				content, err = upgradeFrontmatter(content, "concept", "active", now)
				if err != nil {
					return err
				}
				result.Concepts++
			case "draft":
				content, err = upgradeFrontmatter(content, "note", "draft", now)
				if err != nil {
					return err
				}
				result.Drafts++
			case LayerTasks:
				content, err = upgradeTaskSource(content, now)
				if err != nil {
					return err
				}
				result.Tasks++
			}
			if err := writeFile(h.path(newRel), content); err != nil {
				return err
			}
			if oldRel != newRel {
				if err := os.Remove(p); err != nil {
					return err
				}
				if _, tracked, _ := h.approved(oldRel); tracked {
					touched = appendUnique(touched, oldRel)
				}
			}
			touched = appendUnique(touched, newRel)
			return nil
		})
	}

	if err := moveFiles("shared/notes", knowledgeRoot+"/shared", "concept"); err != nil {
		return nil, err
	}
	if err := moveFiles("shared/memos", knowledgeRoot+"/shared/drafts", "draft"); err != nil {
		return nil, err
	}
	entries, _ := os.ReadDir(h.path("workspaces"))
	for _, entry := range entries {
		if !entry.IsDir() || ValidateWorkspace(entry.Name()) != nil {
			continue
		}
		ws := entry.Name()
		if err := moveFiles("workspaces/"+ws+"/notes", knowledgeSpaceRoot(ws), "concept"); err != nil {
			return nil, err
		}
		if err := moveFiles("workspaces/"+ws+"/memos", knowledgeSpaceRoot(ws)+"/drafts", "draft"); err != nil {
			return nil, err
		}
		if err := moveFiles("workspaces/"+ws+"/tasks", taskSpaceRoot(ws), LayerTasks); err != nil {
			return nil, err
		}
	}

	existingPaths, err := h.walkDocs()
	if err != nil {
		return nil, err
	}
	for _, rel := range existingPaths {
		_, layer, _, ok := locate(rel)
		if !ok {
			continue
		}
		raw, err := os.ReadFile(h.path(rel))
		if err != nil {
			return nil, err
		}
		if layer == LayerTasks {
			doc := h.parseDoc(rel, string(raw))
			if !needsTaskMigration(doc) {
				continue
			}
			updated, err := upgradeTaskSource(string(raw), now)
			if err != nil {
				return nil, err
			}
			if updated != string(raw) {
				if err := writeFile(h.path(rel), updated); err != nil {
					return nil, err
				}
				touched = appendUnique(touched, rel)
				result.Tasks++
			}
			continue
		}
		if layer != LayerKnowledge {
			continue
		}
		doc := h.parseDoc(rel, string(raw))
		if doc.Type != "" && metaText(doc.Meta, "source") == "" {
			if node, ok := doc.Meta["verified"].(string); !ok || node == "" {
				continue
			}
		}
		updated, err := upgradeFrontmatter(string(raw), "concept", "active", now)
		if err != nil {
			return nil, err
		}
		if updated != string(raw) {
			if err := writeFile(h.path(rel), updated); err != nil {
				return nil, err
			}
			touched = appendUnique(touched, rel)
			result.Concepts++
		}
	}

	synced, err := h.syncIndexesUnlocked()
	if err != nil {
		return nil, err
	}
	result.Indexes = len(synced)
	if len(touched) > 0 || len(synced) > 0 {
		logPath, err := h.appendLog("Migrated bundle to OKF v" + OKFVersion)
		if err != nil {
			return nil, err
		}
		all := append(append(touched, synced...), logPath)
		if err := h.commit("문서 구조 변환", all...); err != nil {
			return nil, err
		}
	}
	for _, legacy := range []string{"shared", "workspaces"} {
		removeEmptyDirs(h.path(legacy))
	}
	return result, nil
}

func removeEmptyDirs(root string) {
	info, err := os.Stat(root)
	if err != nil || !info.IsDir() {
		return
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		return
	}
	for _, entry := range entries {
		if entry.IsDir() {
			removeEmptyDirs(filepath.Join(root, entry.Name()))
		}
	}
	if entries, err := os.ReadDir(root); err == nil && len(entries) == 0 {
		_ = os.Remove(root)
	}
}
