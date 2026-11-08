package ctm

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"path"
	"path/filepath"
	"strings"
)

const indexSchema = `
CREATE TABLE documents (
	path VARCHAR PRIMARY KEY, path_stem VARCHAR, file_key VARCHAR, stem_key VARCHAR,
	space VARCHAR, workspace VARCHAR, title VARCHAR, aliases JSON, attributes VARIANT,
	headings JSON, line_count INTEGER, source VARCHAR, html VARCHAR, version VARCHAR,
	metadata_error VARCHAR, append_safe BOOLEAN
);
CREATE TABLE document_aliases (path VARCHAR, alias_key VARCHAR);
CREATE TABLE document_links (
	source VARCHAR, position INTEGER, target VARCHAR, label VARCHAR, fragment VARCHAR,
	line INTEGER, kind VARCHAR, context VARCHAR, resolved_path VARCHAR, resolution JSON
);
CREATE TABLE document_diagnostics (
	path VARCHAR, line INTEGER, kind VARCHAR, message VARCHAR, candidates JSON
);
CREATE TABLE search_documents (path VARCHAR PRIMARY KEY, tokens VARCHAR, line_terms VARCHAR[][]);
`

type storedHeading struct {
	Heading
	SyntaxEndLine int  `json:"syntax_end_line"`
	TopLevel      bool `json:"top_level"`
}

// indexSource parses attributes once, before Go reads any document properties.
// Malformed frontmatter remains a document with an empty object and a diagnostic.
func (e *Engine) indexSource(path, source string) (documentProperties, error) {
	if err := e.exec(`INSERT INTO documents (path, source, attributes)
        SELECT ?, ?, ctm_attributes(?)`, path, source, source); err != nil {
		if err := e.exec(`INSERT INTO documents (path, source, attributes, metadata_error)
            VALUES (?, ?, '{}'::JSON::VARIANT, ?)`, path, source, err.Error()); err != nil {
			return documentProperties{}, err
		}
	}
	return e.properties(`SELECT attributes, metadata_error FROM documents WHERE path = ?`, path)
}

func (e *Engine) indexDocument(d *Document, html string) error {
	headings := make([]storedHeading, 0, len(d.Headings))
	for _, h := range d.Headings {
		headings = append(headings, storedHeading{h, h.syntaxEndLine, h.topLevel})
	}
	aliases, err := json.Marshal(d.Aliases)
	if err != nil {
		return err
	}
	sections, err := json.Marshal(headings)
	if err != nil {
		return err
	}
	base := path.Base(d.Path)
	ext := path.Ext(base)
	if err := e.exec(`UPDATE documents SET path_stem = ?, file_key = ?, stem_key = ?,
        space = ?, workspace = ?, title = ?, aliases = ?, headings = ?, line_count = ?,
        html = ?, version = ?, append_safe = ? WHERE path = ?`,
		strings.TrimSuffix(d.Path, ext), normalizeName(base), normalizeName(strings.TrimSuffix(base, ext)),
		d.Space, d.Workspace, d.Title, string(aliases), string(sections), d.lineCount,
		html, FileVersion(d.Source), d.appendSafe, d.Path); err != nil {
		return err
	}
	for _, alias := range d.Aliases {
		if err := e.exec("INSERT INTO document_aliases VALUES (?,?)", d.Path, normalizeName(alias)); err != nil {
			return err
		}
	}
	return nil
}

func (e *Engine) indexLink(edge Edge, position int) error {
	resolution, err := json.Marshal(edge.Resolution)
	if err != nil {
		return err
	}
	return e.exec("INSERT INTO document_links VALUES (?,?,?,?,?,?,?,?,?,?)",
		edge.Source, position, edge.Target, edge.Label, edge.Fragment, edge.Line, edge.Kind, edge.Context,
		edge.Resolution.Path, string(resolution))
}

func (e *Engine) indexDiagnostic(d Diagnostic) error {
	candidates, err := json.Marshal(d.Candidates)
	if err != nil {
		return err
	}
	return e.exec("INSERT INTO document_diagnostics VALUES (?,?,?,?,?)",
		d.Path, d.Line, d.Kind, d.Message, string(candidates))
}

// scopeFilter is shared by the indexed reads. All document queries use d as
// the documents alias.
func scopeFilter(scope Scope) (string, []any) {
	if scope.All {
		return "true", nil
	}
	conditions := []string{"false"}
	if scope.Shared {
		conditions = append(conditions, "d.space = 'shared'")
	}
	args := make([]any, 0, len(scope.Workspaces))
	for _, workspace := range scope.Workspaces {
		conditions = append(conditions, "d.workspace = ?")
		args = append(args, workspace)
	}
	return "(" + strings.Join(conditions, " OR ") + ")", args
}

const documentColumns = "d.path, d.space, d.workspace, d.title, d.aliases::VARCHAR, d.attributes::JSON::VARCHAR, d.headings::VARCHAR, d.line_count"

func (s *Snapshot) scanDocument(row interface{ Scan(...any) error }, withContent bool) (*Document, error) {
	d := &Document{}
	var aliases, attributes, headings string
	var metadataError *string
	fields := []any{&d.Path, &d.Space, &d.Workspace, &d.Title, &aliases, &attributes, &headings, &d.lineCount}
	if withContent {
		fields = append(fields, &d.Source, &d.html, &d.version, &metadataError, &d.appendSafe)
	}
	if err := row.Scan(fields...); err != nil {
		return nil, err
	}
	d.AbsolutePath = filepath.Join(s.home, filepath.FromSlash(d.Path))
	if err := decodeJSON([]byte(aliases), &d.Aliases); err != nil {
		return nil, err
	}
	d.Metadata = json.RawMessage(attributes)
	var sections []storedHeading
	if err := decodeJSON([]byte(headings), &sections); err != nil {
		return nil, err
	}
	d.Headings = make([]Heading, 0, len(sections))
	for _, section := range sections {
		h := section.Heading
		h.syntaxEndLine, h.topLevel = section.SyntaxEndLine, section.TopLevel
		d.Headings = append(d.Headings, h)
	}
	if metadataError != nil {
		d.metadataErr = errors.New(*metadataError)
	}
	return d, nil
}

func (s *Snapshot) documents(where string, args ...any) ([]*Document, error) {
	rows, err := s.Engine.conn.QueryContext(context.Background(),
		"SELECT "+documentColumns+" FROM documents d WHERE "+where+" ORDER BY d.path", args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*Document{}
	for rows.Next() {
		doc, err := s.scanDocument(rows, false)
		if err != nil {
			return nil, err
		}
		out = append(out, doc)
	}
	return out, rows.Err()
}

func (s *Snapshot) document(path string) (*Document, error) {
	row := s.Engine.conn.QueryRowContext(context.Background(),
		"SELECT "+documentColumns+", d.source, d.html, d.version, d.metadata_error, d.append_safe FROM documents d WHERE d.path = ?", path)
	return s.scanDocument(row, true)
}

func (s *Snapshot) matchingPath(target string) ([]*Document, error) {
	if path.Ext(target) == "" {
		return s.documents("d.path = ? OR d.path_stem = ?", target, target)
	}
	return s.documents("d.path = ?", target)
}

func (s *Snapshot) matchingName(target string) ([]*Document, error) {
	key := normalizeName(target)
	return s.documents("d.file_key = ? OR d.stem_key = ? OR d.path IN (SELECT path FROM document_aliases WHERE alias_key = ?)", key, key, key)
}

func (s *Snapshot) diagnostics(where string, args ...any) ([]Diagnostic, error) {
	rows, err := s.Engine.conn.QueryContext(context.Background(), `
		SELECT x.path, x.line, x.kind, x.message, x.candidates::VARCHAR
		FROM document_diagnostics x JOIN documents d USING (path)
		WHERE `+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Diagnostic{}
	for rows.Next() {
		var d Diagnostic
		var candidates string
		if err := rows.Scan(&d.Path, &d.Line, &d.Kind, &d.Message, &candidates); err != nil {
			return nil, err
		}
		if err := decodeJSON([]byte(candidates), &d.Candidates); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

func (s *Snapshot) duplicateAliases(where string, args ...any) ([]Diagnostic, error) {
	rows, err := s.Engine.conn.QueryContext(context.Background(), `
		SELECT a.alias_key, to_json(list(DISTINCT d.path ORDER BY d.path))::VARCHAR
		FROM document_aliases a JOIN documents d USING (path)
		WHERE `+where+`
		GROUP BY coalesce(d.workspace, 'shared'), a.alias_key
		HAVING count(DISTINCT d.path) > 1`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Diagnostic{}
	for rows.Next() {
		var alias, candidates string
		if err := rows.Scan(&alias, &candidates); err != nil {
			return nil, err
		}
		var paths []string
		if err := decodeJSON([]byte(candidates), &paths); err != nil {
			return nil, err
		}
		out = append(out, Diagnostic{"duplicate_alias", paths[0], 1, "중복 별칭: " + alias, paths})
	}
	return out, rows.Err()
}

func (s *Snapshot) documentGroups(where string, args ...any) (int, []string, error) {
	rows, err := s.Engine.conn.QueryContext(context.Background(),
		"SELECT d.workspace, count(*) FROM documents d WHERE "+where+" GROUP BY d.workspace", args...)
	if err != nil {
		return 0, nil, err
	}
	defer rows.Close()
	count := 0
	var workspaces []string
	for rows.Next() {
		var workspace *string
		var size int
		if err := rows.Scan(&workspace, &size); err != nil {
			return 0, nil, err
		}
		count += size
		if workspace != nil {
			workspaces = append(workspaces, *workspace)
		}
	}
	return count, workspaces, rows.Err()
}

func (s *Snapshot) Edges(path string, back bool, scope Scope) ([]Edge, error) {
	where, args := "x.source = ?", []any{path}
	if back {
		filter, scopeArgs := scopeFilter(scope)
		where = "x.resolved_path = ? AND " + filter
		args = append(args, scopeArgs...)
	}
	rows, err := s.Engine.conn.QueryContext(context.Background(), `
		SELECT x.source, x.target, x.label, x.fragment, x.line, x.kind, x.context, x.resolution::VARCHAR
		FROM document_links x JOIN documents d ON x.source = d.path
		WHERE `+where+" ORDER BY x.position", args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Edge{}
	for rows.Next() {
		var edge Edge
		var resolution string
		if err := rows.Scan(&edge.Source, &edge.Target, &edge.Label, &edge.Fragment, &edge.Line, &edge.Kind, &edge.Context, &resolution); err != nil {
			return nil, err
		}
		edge.SourceAbsolutePath = filepath.Join(s.home, filepath.FromSlash(edge.Source))
		if err := decodeJSON([]byte(resolution), &edge.Resolution); err != nil {
			return nil, err
		}
		out = append(out, edge)
	}
	return out, rows.Err()
}

func (s *Snapshot) previousTerms(path, source string) (tokens, lines string, err error) {
	if s == nil {
		return "", "", nil
	}
	err = s.Engine.conn.QueryRowContext(context.Background(), `
		SELECT f.tokens, to_json(f.line_terms)::VARCHAR
		FROM search_documents f JOIN documents d USING (path)
		WHERE d.path = ? AND d.source = ?`, path, source).Scan(&tokens, &lines)
	if errors.Is(err, sql.ErrNoRows) {
		err = nil
	}
	return
}
