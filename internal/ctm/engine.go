package ctm

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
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
	v := map[string]any{}
	if strings.TrimSpace(raw) == "" {
		return v, nil
	}
	s, err := e.text("SELECT CAST(yaml_to_json(yaml(?)) AS VARCHAR)", raw)
	if err != nil {
		return nil, err
	}
	err = decodeJSON([]byte(s), &v)
	if err == nil && v == nil {
		err = errf("프론트매터는 YAML 객체여야 합니다")
	}
	return v, err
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
