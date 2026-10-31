use crate::{
    config::{Layout, slash},
    engine::Engine,
    markdown::{self, Heading},
};
use anyhow::{Context, Result};
use serde::Serialize;
use serde_json::Value;
use std::{collections::HashMap, path::PathBuf};
use walkdir::WalkDir;

#[derive(Debug, Clone, Serialize)]
pub struct Document {
    pub path: String,
    pub absolute_path: PathBuf,
    pub space: String,
    pub workspace: Option<String>,
    pub title: String,
    pub aliases: Vec<String>,
    pub metadata: Value,
    pub headings: Vec<Heading>,
    #[serde(skip)]
    pub source: String,
    #[serde(skip)]
    pub plain: String,
    #[serde(skip)]
    pub body_source: String,
    #[serde(skip)]
    pub wiki_source: String,
}

#[derive(Debug, Clone, Serialize)]
pub struct Diagnostic {
    pub kind: String,
    pub path: String,
    pub line: usize,
    pub message: String,
    pub candidates: Vec<String>,
}

#[derive(Debug, Clone, Copy, Serialize)]
#[serde(rename_all = "snake_case")]
pub enum LinkKind {
    Markdown,
    Wiki,
}

#[derive(Debug, Clone, Serialize)]
pub struct Link {
    pub source: String,
    pub target: String,
    pub fragment: Option<String>,
    pub label: Option<String>,
    pub line: usize,
    pub kind: LinkKind,
    pub context: String,
}

pub struct Catalog {
    pub documents: Vec<Document>,
    pub links: Vec<Link>,
    pub diagnostics: Vec<Diagnostic>,
}

impl Catalog {
    pub fn load(layout: &Layout, engine: &Engine) -> Result<Self> {
        let mut catalog = Self {
            documents: Vec::new(),
            links: Vec::new(),
            diagnostics: Vec::new(),
        };
        let root = layout.data();
        if !root.exists() {
            return Ok(catalog);
        }
        let mut paths = Vec::new();
        for entry in WalkDir::new(&root)
            .follow_links(false)
            .into_iter()
            .filter_entry(|e| e.depth() == 0 || !e.file_name().to_string_lossy().starts_with('.'))
        {
            let entry = entry.context("기억 파일 목록을 읽을 수 없습니다")?;
            if entry.file_type().is_file()
                && entry
                    .path()
                    .extension()
                    .is_some_and(|e| e == "md" || e == "markdown")
            {
                paths.push(entry.path().to_owned());
            }
        }
        paths.sort();
        for absolute_path in paths {
            let path = slash(absolute_path.strip_prefix(&root)?);
            let (space, workspace) = ownership(&path);
            if space == "unknown" {
                continue;
            }
            let source = std::fs::read_to_string(&absolute_path).with_context(|| {
                format!("UTF-8 문서를 읽을 수 없습니다: {}", absolute_path.display())
            })?;
            let parsed = markdown::parse(&source);
            let metadata = match engine.metadata(&source) {
                Ok(value) => value,
                Err(error) => {
                    catalog.diagnostics.push(Diagnostic {
                        kind: "invalid_frontmatter".into(),
                        path: path.clone(),
                        line: 1,
                        message: format!("{error:#}"),
                        candidates: vec![],
                    });
                    serde_json::json!({})
                }
            };
            let title = metadata
                .get("title")
                .and_then(Value::as_str)
                .map(str::to_owned)
                .or_else(|| parsed.headings.first().map(|h| h.title.clone()))
                .unwrap_or_else(|| {
                    absolute_path
                        .file_stem()
                        .unwrap_or_default()
                        .to_string_lossy()
                        .into_owned()
                });
            let aliases = match metadata.get("aliases") {
                Some(Value::String(s)) => vec![s.clone()],
                Some(Value::Array(items)) if items.iter().all(Value::is_string) => items
                    .iter()
                    .map(|v| v.as_str().unwrap().to_owned())
                    .collect(),
                None | Some(Value::Null) => vec![],
                _ => {
                    catalog.diagnostics.push(Diagnostic {
                        kind: "invalid_aliases".into(),
                        path: path.clone(),
                        line: 1,
                        message: "aliases에는 문자열 또는 문자열 목록을 사용하세요".into(),
                        candidates: vec![],
                    });
                    vec![]
                }
            };
            let plain = engine.plain(&source)?;
            for (wiki, input) in [
                (false, parsed.body_source.as_str()),
                (true, parsed.wiki_source.as_str()),
            ] {
                if let Some(values) = engine.links(input, wiki)?.as_array() {
                    for value in values {
                        let raw = value
                            .get(if wiki { "target" } else { "url" })
                            .and_then(Value::as_str)
                            .unwrap_or_default();
                        let (target, fragment) = if wiki {
                            (
                                raw.to_owned(),
                                value
                                    .get("anchor")
                                    .and_then(Value::as_str)
                                    .map(|s| s.trim_start_matches('#').to_owned()),
                            )
                        } else {
                            split_fragment(raw)
                        };
                        let line = value
                            .get("line_number")
                            .and_then(Value::as_u64)
                            .unwrap_or(1) as usize;
                        catalog.links.push(Link {
                            source: path.clone(),
                            target,
                            fragment,
                            label: value
                                .get(if wiki { "alias" } else { "text" })
                                .and_then(Value::as_str)
                                .map(str::to_owned),
                            line,
                            kind: if wiki {
                                LinkKind::Wiki
                            } else {
                                LinkKind::Markdown
                            },
                            context: markdown::excerpt(&source, line, 1),
                        });
                    }
                }
            }
            catalog.documents.push(Document {
                path,
                absolute_path,
                space: space.into(),
                workspace,
                title,
                aliases,
                metadata,
                headings: parsed.headings,
                source,
                plain,
                body_source: parsed.body_source,
                wiki_source: parsed.wiki_source,
            });
        }
        catalog
            .links
            .sort_by(|a, b| (&a.source, a.line, &a.target).cmp(&(&b.source, b.line, &b.target)));
        Ok(catalog)
    }

    pub fn document(&self, path: &str) -> Option<&Document> {
        self.documents.iter().find(|d| d.path == path)
    }
    pub fn selected<'a>(&'a self, layout: &Layout) -> Vec<&'a Document> {
        self.documents
            .iter()
            .filter(|d| {
                layout.scope.all
                    || (d.space == "shared" && layout.scope.shared)
                    || d.workspace
                        .as_ref()
                        .is_some_and(|w| layout.scope.workspaces.contains(w))
            })
            .collect()
    }

    pub fn duplicate_aliases(&self, selected: &[&Document]) -> Vec<Diagnostic> {
        let mut names = HashMap::<(String, String), Vec<String>>::new();
        for doc in selected {
            for alias in &doc.aliases {
                let key = (
                    doc.workspace.clone().unwrap_or_else(|| "shared".into()),
                    crate::resolve::normalize_name(alias),
                );
                let paths = names.entry(key).or_default();
                if !paths.contains(&doc.path) {
                    paths.push(doc.path.clone());
                }
            }
        }
        let mut output = vec![];
        for ((_, alias), mut paths) in names {
            if paths.len() > 1 {
                paths.sort();
                output.push(Diagnostic {
                    kind: "duplicate_alias".into(),
                    path: paths[0].clone(),
                    line: 1,
                    message: format!("중복 별칭: {alias}"),
                    candidates: paths,
                });
            }
        }
        output.sort_by(|a, b| (&a.path, &a.message).cmp(&(&b.path, &b.message)));
        output
    }
}

pub fn ownership(path: &str) -> (&'static str, Option<String>) {
    let parts: Vec<_> = path.split('/').collect();
    if parts.first() == Some(&"shared") {
        ("shared", None)
    } else if parts.len() >= 3 && parts[0] == "workspaces" {
        ("workspace", Some(parts[1].to_owned()))
    } else {
        ("unknown", None)
    }
}

pub fn split_fragment(target: &str) -> (String, Option<String>) {
    match target.split_once('#') {
        Some((p, f)) => (p.to_owned(), Some(f.to_owned())),
        None => (target.to_owned(), None),
    }
}
