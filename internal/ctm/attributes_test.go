package ctm

import (
	"context"
	"testing"
)

func TestIndexedFrontmatterTypesAndProperties(t *testing.T) {
	e, err := OpenEngine(testLayout(t))
	check(t, err)
	defer e.Close()
	check(t, e.exec(indexSchema))
	source := "---\ntitle: Indexed title\naliases: [lookup, 별칭]\ncount: 9007199254740993\nflag: true\nnested:\n  values: [1, false, null, text]\n  empty: null\n  starts: [2026-11-12T09:00:00+09:00, 2026-11-13T10:00:00-05:00]\nnote: |\n  keep trailing spaces  \n---\n# Heading\n"
	properties, err := e.indexSource("shared/typed.md", source)
	check(t, err)
	check(t, properties.metadataErr)
	equal(t, properties.title, ptr("Indexed title"))
	equal(t, properties.aliases, []string{"lookup", "별칭"})
	equal(t, properties.invalidAliases, false)
	var storage, count, flag, values, first, second, note string
	var present, missing bool
	check(t, e.conn.QueryRowContext(context.Background(), `
		SELECT typeof(attributes), attributes.count::VARCHAR, attributes.flag::JSON::VARCHAR,
			attributes.nested.values::JSON::VARCHAR,
			variant_extract(attributes.nested.starts, 1)::VARCHAR,
			variant_extract(attributes.nested.starts, 2)::VARCHAR,
			attributes.note::VARCHAR,
			variant_exists(attributes.nested, 'empty'), variant_exists(attributes.nested, 'missing')
		FROM documents WHERE path = 'shared/typed.md'`).Scan(
		&storage, &count, &flag, &values, &first, &second, &note, &present, &missing))
	equal(t, storage, "VARIANT")
	equal(t, count, "9007199254740993")
	equal(t, flag, "true")
	equal(t, values, `[1,false,null,"text"]`)
	equal(t, first, "2026-11-12T09:00:00+09:00")
	equal(t, second, "2026-11-13T10:00:00-05:00")
	equal(t, note, "keep trailing spaces  ")
	equal(t, present, true)
	equal(t, missing, false)

	for _, tc := range []struct {
		name, source   string
		aliases        []string
		invalidAliases bool
		invalidYAML    bool
	}{
		{"absent", "# No frontmatter\n", []string{}, false, false},
		{"empty", "---\n\n---\n# Empty\n", []string{}, false, false},
		{"scalar-alias", "---\naliases: lookup\n---\n", []string{"lookup"}, false, false},
		{"null-alias", "---\naliases: null\n---\n", []string{}, false, false},
		{"mixed-alias", "---\naliases: [lookup, 1]\n---\n", []string{}, true, false},
		{"null-in-alias", "---\naliases: [lookup, null]\n---\n", []string{}, true, false},
		{"object-alias", "---\naliases: {name: lookup}\n---\n", []string{}, true, false},
		{"invalid", "---\nkey: [\n---\n", []string{}, false, true},
		{"array-root", "---\n- one\n- two\n---\n", []string{}, false, true},
		{"scalar-root", "---\nscalar\n---\n", []string{}, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			properties, err := e.indexSource("shared/"+tc.name+".md", tc.source)
			check(t, err)
			equal(t, properties.aliases, tc.aliases)
			equal(t, properties.invalidAliases, tc.invalidAliases)
			equal(t, properties.metadataErr != nil, tc.invalidYAML)
		})
	}
}
