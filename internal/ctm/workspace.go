package ctm

import "path/filepath"

const contextTemplate = `# Context

이 문서는 워크스페이스의 시작점이자 핵심 기억을 찾아가기 위한 인덱스다.

상세한 내용은 이 문서에 직접 작성하지 말고 별도 문서에 기록한 뒤 링크로 연결한다.

모든 문서를 나열할 필요는 없다. 작업을 시작하거나 이어갈 때 알아야 할 중요한 맥락과 관련된 문서만 선별해 연결한다.

---

`

// CreateWorkspace creates a workspace entry document without modifying existing memory.
func (m *MemoryService) CreateWorkspace(id string) (Object, error) {
	if err := ValidateWorkspace(id); err != nil {
		return nil, err
	}
	rel := "workspaces/" + id + "/context.md"
	if err := m.files.Write(rel, contextTemplate, nil, true); err != nil {
		return nil, err
	}
	result := Object{"workspace": id, "path": filepath.Join(m.layout.Home, "workspaces", id), "context_path": filepath.Join(m.layout.Home, filepath.FromSlash(rel))}
	if _, err := m.Refresh(); err != nil {
		result["warning"] = "파일을 만들었지만 목록을 갱신하지 못했습니다. ctm refresh를 실행하세요"
	}
	return result, nil
}
