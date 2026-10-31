use crate::{
    catalog::{Catalog, Diagnostic, Document, LinkKind},
    config::Layout,
    index::Snapshot,
    resolve::{self, Resolution},
    search::{Analyze, SearchRequest},
};
use anyhow::{Context, Result, bail};
use serde::{Deserialize, Serialize};
use serde_json::{Value, json};
use std::collections::HashSet;

/// Requests to the memory service, independent of command syntax and output formatting.
#[derive(Debug, Clone, Serialize, Deserialize)]
pub enum Query {
    Read(Target),
    Links(Target),
    Backlinks(Target),
    Resolve(Target),
    Search {
        query: String,
        path_prefix: Option<String>,
        content: bool,
        limit: usize,
        all_terms: bool,
    },
    Check,
    List,
    Tokens {
        text: String,
    },
}

#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct Target {
    pub target: String,
    pub from: Option<String>,
}

pub(crate) fn execute(
    snapshot: &Snapshot,
    layout: &Layout,
    analyzer: &mut impl Analyze,
    query: &Query,
) -> Result<Value> {
    let catalog = &snapshot.catalog;
    let selected = catalog.selected(layout);
    match query {
        Query::Tokens { text } => Ok(json!({"tokens":analyzer.analyze(text)?})),
        Query::Search {
            query,
            path_prefix,
            content,
            limit,
            all_terms,
        } => {
            anyhow::ensure!(
                (1..=1000).contains(limit),
                "결과 수는 1부터 1000까지 지정하세요"
            );
            Ok(json!(snapshot.search.search(
                &snapshot.engine,
                catalog,
                &layout.scope,
                analyzer,
                SearchRequest {
                    query,
                    path_prefix: path_prefix.as_deref(),
                    limit: *limit,
                    content: *content,
                    all_terms: *all_terms,
                }
            )?))
        }
        Query::List => Ok(json!(selected)),
        Query::Check => {
            let paths: HashSet<_> = selected.iter().map(|d| d.path.as_str()).collect();
            let mut diagnostics: Vec<Diagnostic> = snapshot
                .diagnostics
                .iter()
                .filter(|d| paths.contains(d.path.as_str()))
                .cloned()
                .collect();
            diagnostics.extend(catalog.duplicate_aliases(&selected));
            diagnostics.sort_by(|a, b| (&a.path, a.line, &a.kind).cmp(&(&b.path, b.line, &b.kind)));
            Ok(
                json!({"ok":diagnostics.is_empty(),"documents":selected.len(),"diagnostics":diagnostics}),
            )
        }
        Query::Read(args) | Query::Resolve(args) | Query::Links(args) | Query::Backlinks(args) => {
            let from = source_document(catalog, layout, args.from.as_deref())?;
            let resolution =
                resolve::resolve(catalog, layout, &args.target, from, LinkKind::Wiki, None);
            if matches!(query, Query::Resolve(_)) {
                return Ok(json!(resolution));
            }
            require_resolved(&resolution)?;
            let doc = catalog
                .document(resolution.path.as_deref().unwrap())
                .context("문서가 없습니다")?;
            match query {
                Query::Read(_) => {
                    let start = resolution.line.unwrap_or(1);
                    let end = resolution.end_line.unwrap_or(doc.source.lines().count());
                    let text = if resolution.fragment.as_ref().is_some_and(|f| !f.is_empty()) {
                        doc.source
                            .lines()
                            .skip(start - 1)
                            .take(end.saturating_sub(start) + 1)
                            .collect::<Vec<_>>()
                            .join("\n")
                    } else {
                        doc.source.clone()
                    };
                    let view = &snapshot.views[&doc.path];
                    let html = if resolution.fragment.as_ref().is_some_and(|f| !f.is_empty()) {
                        view.section(&doc.headings, start, end)
                    } else {
                        view.html.clone()
                    };
                    Ok(
                        json!({"path":doc.path,"absolute_path":doc.absolute_path,"title":doc.title,"space":doc.space,"workspace":doc.workspace,"line":start,"end_line":end,"content":text,"content_html":html,"metadata":doc.metadata,"headings":doc.headings,"version":crate::files::version(&doc.source),"links":snapshot.edges(&doc.path,false,layout)?,"backlinks":snapshot.edges(&doc.path,true,layout)?}),
                    )
                }
                Query::Links(_) | Query::Backlinks(_) => Ok(json!(snapshot.edges(
                    &doc.path,
                    matches!(query, Query::Backlinks(_)),
                    layout
                )?)),
                _ => unreachable!(),
            }
        }
    }
}

fn source_document<'a>(
    catalog: &'a Catalog,
    layout: &Layout,
    argument: Option<&str>,
) -> Result<Option<&'a Document>> {
    argument
        .map(|argument| {
            let absolute = std::path::Path::new(argument);
            let argument = if absolute.is_absolute() {
                absolute
                    .strip_prefix(layout.data())
                    .map(crate::config::slash)
                    .context("출발 문서는 ctm 데이터 영역 안에 있어야 합니다")?
            } else {
                argument.to_owned()
            };
            let result = resolve::resolve(catalog, layout, &argument, None, LinkKind::Wiki, None);
            require_resolved(&result)?;
            catalog
                .document(result.path.as_deref().unwrap())
                .context("출발 문서가 없습니다")
        })
        .transpose()
}

fn require_resolved(result: &Resolution) -> Result<()> {
    if result.resolved() {
        return Ok(());
    }
    if result.status == "ambiguous" {
        bail!(
            "문서 이름이 모호합니다: {}\n후보: {}",
            result.target,
            result.candidates.join(", ")
        );
    }
    bail!(
        "문서를 읽을 수 없습니다: {} ({})",
        result.target,
        result.status
    )
}
