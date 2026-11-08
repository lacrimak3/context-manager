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
	if e == nil {
		e = x.exec(attributesMacro)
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

// The YAML extension exposes structured values through yaml_to_json. Keep that
// conversion inside DuckDB and retain offsets that yaml_to_json otherwise loses.
const attributesMacro = `
CREATE MACRO ctm_attributes(source) AS (
    WITH RECURSIVE raw AS (
        SELECT md_extract_frontmatter(source) AS frontmatter
    ), parsed AS (
        SELECT yaml(CASE WHEN coalesce(trim(frontmatter), '') = '' THEN '{}' ELSE frontmatter END) AS src
        FROM raw
    ), doc AS (
        SELECT src, yaml_to_json(src) AS attributes FROM parsed
    ), timestamps AS (
        SELECT row_number() OVER (ORDER BY n.id) AS position,
            n.fullkey, TRY(yaml_value(doc.src, n.fullkey)) AS value
        FROM doc, LATERAL json_tree(doc.attributes) n
        WHERE n.type = 'VARCHAR' AND regexp_matches(json_extract_string(n.atom, '$'),
            '^[0-9]{4}-[0-9]{2}-[0-9]{2}[T ][0-9]{2}:[0-9]{2}:[0-9]{2}')
    ), corrected(position, attributes) AS (
        SELECT 0::BIGINT, attributes FROM doc
        UNION ALL
        SELECT t.position, CASE WHEN t.value IS NULL THEN c.attributes
            ELSE json_set(c.attributes, t.fullkey, to_json(t.value)) END
        FROM corrected c JOIN timestamps t ON t.position = c.position + 1
    )
    SELECT CASE WHEN json_type(attributes) = 'OBJECT' THEN attributes::VARIANT
        ELSE error('프론트매터는 YAML 객체여야 합니다') END
    FROM corrected ORDER BY position DESC LIMIT 1
)`

// documentProperties contains only fields needed by document analysis and task
// identity checks. The complete attributes value stays in DuckDB.
type documentProperties struct {
	title          *string
	aliases        []string
	invalidAliases bool
	kind           string
	id             string
	metadataErr    error
}

func (e *Engine) properties(input string, args ...any) (documentProperties, error) {
	var result documentProperties
	var aliases string
	var metadataError *string
	err := e.conn.QueryRowContext(context.Background(), `
        WITH document AS (`+input+`), fields AS (
            SELECT *, variant_extract(attributes, 'aliases') AS aliases FROM document
        ), checked AS (
            SELECT *, CASE variant_type(aliases)
                WHEN 'VARCHAR' THEN [aliases::VARCHAR]
                WHEN 'ARRAY' THEN CASE WHEN NOT EXISTS (
                    SELECT 1 FROM UNNEST(TRY_CAST(aliases AS VARIANT[])) AS items(value)
                    WHERE variant_type(value) IS DISTINCT FROM 'VARCHAR'
                ) THEN aliases::VARCHAR[] ELSE NULL END
                ELSE CASE WHEN variant_type(aliases) IS NULL THEN []::VARCHAR[] ELSE NULL END
            END AS names FROM fields
        )
        SELECT CASE WHEN variant_type(variant_extract(attributes, 'title')) = 'VARCHAR'
                THEN variant_extract(attributes, 'title')::VARCHAR END,
            coalesce(to_json(names)::VARCHAR, '[]'), names IS NULL,
            CASE WHEN variant_type(variant_extract(attributes, 'kind')) = 'VARCHAR'
                THEN variant_extract(attributes, 'kind')::VARCHAR ELSE '' END,
            CASE WHEN variant_type(variant_extract(attributes, 'id')) = 'VARCHAR'
                THEN variant_extract(attributes, 'id')::VARCHAR ELSE '' END,
            metadata_error
        FROM checked`, args...).Scan(&result.title, &aliases, &result.invalidAliases,
		&result.kind, &result.id, &metadataError)
	if err != nil {
		return result, err
	}
	if err := decodeJSON([]byte(aliases), &result.aliases); err != nil {
		return result, err
	}
	if metadataError != nil {
		result.metadataErr = errf("%s", *metadataError)
	}
	return result, nil
}

func (e *Engine) sourceProperties(source string) (documentProperties, error) {
	return e.properties(`SELECT ctm_attributes(?) AS attributes, NULL::VARCHAR AS metadata_error`, source)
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
