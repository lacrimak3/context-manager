package ctm

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	_ "github.com/duckdb/duckdb-go/v2"
)

type Engine struct {
	db   *sql.DB
	conn *sql.Conn
}

var extensionMu sync.Mutex

func OpenEngine(l Layout) (*Engine, error) {
	db, e := sql.Open("duckdb", "")
	if e != nil {
		return nil, e
	}
	db.SetMaxOpenConns(1)
	c, e := db.Conn(context.Background())
	if e != nil {
		db.Close()
		return nil, e
	}
	x := &Engine{db: db, conn: c}
	dir := filepath.Join(l.System, "extensions")
	if e = os.MkdirAll(dir, 0755); e == nil {
		e = x.exec("SET extension_directory = '" + quote(dir) + "'")
	}
	if e == nil {
		for _, name := range []string{"markdown", "yaml", "json", "fts"} {
			if e = x.load(name, name == "markdown" || name == "yaml"); e != nil {
				break
			}
		}
	}
	if e != nil {
		x.Close()
		return nil, e
	}
	return x, nil
}
func quote(s string) string { return strings.ReplaceAll(s, "'", "''") }
func (e *Engine) exec(s string, args ...any) error {
	_, err := e.conn.ExecContext(context.Background(), s, args...)
	return err
}
func (e *Engine) text(s string, args ...any) (string, error) {
	var v sql.NullString
	err := e.conn.QueryRowContext(context.Background(), s, args...).Scan(&v)
	return v.String, err
}
func (e *Engine) load(name string, community bool) error {
	extensionMu.Lock()
	defer extensionMu.Unlock()
	if e.exec("LOAD "+name) == nil {
		return nil
	}
	from := ""
	if community {
		from = " FROM community"
	}
	if err := e.exec("INSTALL " + name + from + "; LOAD " + name); err != nil {
		return errf("DuckDB %s 확장을 준비할 수 없습니다: %w", name, err)
	}
	return nil
}
func (e *Engine) Metadata(source string) (map[string]any, error) {
	raw, err := e.text("SELECT md_extract_frontmatter(?)", source)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(raw) == "" {
		return Object{}, nil
	}
	// Keep the original text of timestamps that yaml_to_json can normalize.
	s, err := e.text(`
		WITH RECURSIVE parsed AS (SELECT yaml(?) AS src),
		doc AS (SELECT src, yaml_to_json(src) AS attributes FROM parsed),
		nodes AS (
			SELECT n.* FROM doc, LATERAL json_tree(doc.attributes) n
		), timestamp_paths AS (
			SELECT parent, [key] AS path, fullkey FROM nodes
			WHERE type = 'VARCHAR' AND regexp_matches(json_extract_string(atom, '$'),
				'^[0-9]{4}-[0-9]{2}-[0-9]{2}[T ][0-9]{2}:[0-9]{2}:[0-9]{2}')
			UNION ALL
			SELECT n.parent, CASE WHEN n.key IS NULL THEN p.path ELSE list_prepend(n.key, p.path) END, p.fullkey
			FROM timestamp_paths p JOIN nodes n ON p.parent = n.id
		), timestamps AS (
			SELECT list(struct_pack(path := p.path, value := TRY(yaml_value(doc.src, p.fullkey)))) AS items
			FROM timestamp_paths p CROSS JOIN doc WHERE p.parent IS NULL
		)
		SELECT json_object('attributes', doc.attributes, 'timestamps', timestamps.items)::VARCHAR
		FROM doc CROSS JOIN timestamps`, raw)
	if err != nil {
		return nil, err
	}
	var result struct {
		Attributes Object
		Timestamps []struct {
			Path  []string
			Value *string
		}
	}
	if err := decodeJSON([]byte(s), &result); err != nil {
		return nil, err
	}
	if result.Attributes == nil {
		return nil, errf("프론트매터는 YAML 객체여야 합니다")
	}
	for _, timestamp := range result.Timestamps {
		if timestamp.Value != nil {
			setMetadataValue(result.Attributes, timestamp.Path, *timestamp.Value)
		}
	}
	return result.Attributes, nil
}

func setMetadataValue(value any, path []string, replacement string) any {
	if len(path) == 0 {
		return replacement
	}
	switch value := value.(type) {
	case map[string]any:
		if entry, ok := value[path[0]]; ok {
			value[path[0]] = setMetadataValue(entry, path[1:], replacement)
		}
	case []any:
		if i, err := strconv.Atoi(path[0]); err == nil && i >= 0 && i < len(value) {
			value[i] = setMetadataValue(value[i], path[1:], replacement)
		}
	}
	return value
}
func (e *Engine) Plain(s string) (string, error) { return e.text("SELECT md_to_text(?)", s) }
func (e *Engine) HTML(s string) (string, error)  { return e.text("SELECT md_to_html(?)", s) }
func (e *Engine) Links(s string, wiki bool) ([]map[string]any, error) {
	f := "md_extract_links"
	if wiki {
		f = "md_extract_wikilinks"
	}
	out, err := e.text("SELECT CAST(to_json("+f+"(?)) AS VARCHAR)", s)
	if err != nil {
		return nil, err
	}
	v := []map[string]any{}
	err = decodeJSON([]byte(out), &v)
	return v, err
}
func (e *Engine) Close() {
	if e.conn != nil {
		e.conn.Close()
	}
	if e.db != nil {
		e.db.Close()
	}
}
