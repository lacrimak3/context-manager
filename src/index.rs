use crate::{
    catalog::{Catalog, Diagnostic},
    config::Layout,
    engine::Engine,
    resolve,
    search::{AnalysisCache, Analyze, SearchIndex},
    view::DocumentView,
};
use anyhow::Result;
use serde_json::{Value, json};
use std::collections::{HashMap, HashSet};

pub struct Snapshot {
    pub engine: Engine,
    pub catalog: Catalog,
    pub search: SearchIndex,
    pub diagnostics: Vec<Diagnostic>,
    pub views: HashMap<String, DocumentView>,
}

impl Snapshot {
    pub fn build(
        layout: &Layout,
        analyzer: &mut impl Analyze,
        cache: &mut AnalysisCache,
    ) -> Result<Self> {
        let engine = Engine::open(layout)?;
        let catalog = Catalog::load(layout, &engine)?;
        engine.connection.execute_batch(
            "CREATE TABLE documents(path VARCHAR PRIMARY KEY, space VARCHAR, workspace VARCHAR, title VARCHAR, metadata JSON);
             CREATE TABLE relationships(id BIGINT PRIMARY KEY, source VARCHAR, resolved_path VARCHAR, payload JSON);
             CREATE INDEX links_source ON relationships(source);
             CREATE INDEX links_target ON relationships(resolved_path);"
        )?;
        for doc in &catalog.documents {
            engine.connection.execute(
                "INSERT INTO documents VALUES (?,?,?,?,?)",
                duckdb::params![
                    doc.path,
                    doc.space,
                    doc.workspace,
                    doc.title,
                    doc.metadata.to_string()
                ],
            )?;
        }
        let mut diagnostics = catalog.diagnostics.clone();
        let mut resolved_links = HashMap::<String, Vec<Value>>::new();
        for (id, link) in catalog.links.iter().enumerate() {
            let resolution = resolve::resolve(
                &catalog,
                layout,
                &link.target,
                catalog.document(&link.source),
                link.kind,
                link.fragment.as_deref(),
            );
            if !matches!(
                resolution.status.as_str(),
                "resolved" | "external" | "attachment"
            ) {
                diagnostics.push(Diagnostic {
                    kind: resolution.status.clone(),
                    path: link.source.clone(),
                    line: link.line,
                    message: format!(
                        "연결할 수 없는 대상: {}{}",
                        link.target,
                        link.fragment
                            .as_ref()
                            .map(|f| format!("#{f}"))
                            .unwrap_or_default()
                    ),
                    candidates: resolution.candidates.clone(),
                });
            }
            let payload = json!({
                "source":link.source,
                "source_absolute_path":catalog.document(&link.source).map(|d| &d.absolute_path),
                "target":link.target, "label":link.label, "fragment":link.fragment,
                "line":link.line, "kind":link.kind, "context":link.context, "resolution":resolution,
            });
            engine.connection.execute(
                "INSERT INTO relationships VALUES (?,?,?,?)",
                duckdb::params![id as i64, link.source, resolution.path, payload.to_string()],
            )?;
            resolved_links
                .entry(link.source.clone())
                .or_default()
                .push(payload);
        }
        let mut views = HashMap::new();
        for document in &catalog.documents {
            let links = resolved_links
                .get(&document.path)
                .map(Vec::as_slice)
                .unwrap_or_default();
            views.insert(
                document.path.clone(),
                DocumentView::build(&engine, document, links)?,
            );
        }
        let search = SearchIndex::build(&engine, &catalog.documents, analyzer, cache)?;
        Ok(Self {
            engine,
            catalog,
            search,
            diagnostics,
            views,
        })
    }

    pub fn edges(&self, path: &str, backlinks: bool, layout: &Layout) -> Result<Vec<Value>> {
        let selected: HashSet<_> = self
            .catalog
            .selected(layout)
            .into_iter()
            .map(|d| d.path.as_str())
            .collect();
        let column = if backlinks { "resolved_path" } else { "source" };
        let sql = format!(
            "SELECT CAST(payload AS VARCHAR) FROM relationships WHERE {column} = ? ORDER BY id"
        );
        let mut statement = self.engine.connection.prepare(&sql)?;
        let rows = statement.query_map([path], |r| r.get::<_, String>(0))?;
        let mut edges = Vec::new();
        for row in rows {
            let edge: Value = serde_json::from_str(&row?)?;
            if !backlinks || selected.contains(edge["source"].as_str().unwrap_or_default()) {
                edges.push(edge);
            }
        }
        Ok(edges)
    }
}
