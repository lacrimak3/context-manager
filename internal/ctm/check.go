package ctm

func (h Home) ReadTracked(target, space string) (*Doc, error) {
	doc, err := h.Read(target, space)
	if err == nil && doc.Layer != LayerTasks {
		h.recordRead(doc.Path)
	}
	return doc, err
}

type Problem struct {
	Path    string `json:"path"`
	Message string `json:"message"`
}

func (h Home) Check(scope Scope) ([]Problem, error) {
	view, err := h.Load(scope)
	if err != nil {
		return nil, err
	}
	problems := []Problem{}
	for _, doc := range view.Docs {
		message := doc.MetaErr
		switch doc.Layer {
		case LayerNotes:
			message = checkNote(doc)
		case LayerTasks:
			message = taskOf(doc).Problem
		}
		if message != "" {
			problems = append(problems, Problem{doc.Path, message})
		}
	}
	return problems, nil
}
