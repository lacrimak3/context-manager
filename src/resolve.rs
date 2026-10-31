use crate::{
    catalog::{Catalog, Document, LinkKind, split_fragment},
    config::{Layout, normalize_relative, slash},
    markdown,
};
use percent_encoding::percent_decode_str;
use serde::Serialize;
use std::path::Path;
use unicode_normalization::UnicodeNormalization;

#[derive(Debug, Clone, Serialize)]
pub struct Resolution {
    pub anchor: Option<String>,
    pub status: String,
    pub target: String,
    pub path: Option<String>,
    pub absolute_path: Option<std::path::PathBuf>,
    pub fragment: Option<String>,
    pub line: Option<usize>,
    pub end_line: Option<usize>,
    pub candidates: Vec<String>,
}

impl Resolution {
    fn new(status: &str, target: &str, fragment: Option<String>) -> Self {
        Self {
            anchor: None,
            status: status.into(),
            target: target.into(),
            path: None,
            absolute_path: None,
            fragment,
            line: None,
            end_line: None,
            candidates: vec![],
        }
    }
    pub fn resolved(&self) -> bool {
        self.status == "resolved"
    }
}

pub fn normalize_name(name: &str) -> String {
    name.nfkc().flat_map(char::to_lowercase).collect()
}

pub fn resolve(
    catalog: &Catalog,
    layout: &Layout,
    argument: &str,
    from: Option<&Document>,
    kind: LinkKind,
    fragment: Option<&str>,
) -> Resolution {
    let mut text = argument.trim();
    if let Some(wiki) = text
        .strip_prefix("![[")
        .or_else(|| text.strip_prefix("[["))
        .and_then(|t| t.strip_suffix("]]"))
    {
        text = wiki.split('|').next().unwrap_or(wiki);
    }
    let (target, inline_fragment) = split_fragment(text);
    let target = match percent_decode_str(&target).decode_utf8() {
        Ok(t) => t.into_owned(),
        Err(_) => return Resolution::new("invalid_encoding", argument, None),
    };
    let fragment = fragment.map(str::to_owned).or(inline_fragment).map(|f| {
        percent_decode_str(f.trim_start_matches('#'))
            .decode_utf8_lossy()
            .into_owned()
    });
    let result = Resolution::new("missing", argument, fragment);
    if is_external(&target) {
        return Resolution {
            status: "external".into(),
            ..result
        };
    }
    if target.is_empty() {
        return from.map(|d| finish(d, result.clone())).unwrap_or(result);
    }
    let relative = target.starts_with("./") || target.starts_with("../");
    let explicit = relative
        || target.contains('/')
        || target.contains('\\')
        || matches!(kind, LinkKind::Markdown);
    if explicit {
        let target = target.replace('\\', "/");
        let base = if target.starts_with('/') {
            std::path::PathBuf::new()
        } else if relative || matches!(kind, LinkKind::Markdown) {
            from.and_then(|d| Path::new(&d.path).parent())
                .unwrap_or(Path::new(""))
                .to_owned()
        } else {
            std::path::PathBuf::new()
        };
        let Some(path) = normalize_relative(&base.join(target.trim_start_matches('/'))) else {
            return Resolution {
                status: "outside_data".into(),
                ..result
            };
        };
        let path = slash(&path);
        let candidates: Vec<_> = catalog
            .documents
            .iter()
            .filter(|d| path_matches(&d.path, &path))
            .collect();
        if !candidates.is_empty() {
            return choose(candidates, result);
        }
        if Path::new(&path)
            .extension()
            .is_some_and(|e| e != "md" && e != "markdown")
        {
            return Resolution {
                status: if layout.data().join(&path).is_file() {
                    "attachment"
                } else {
                    "missing_attachment"
                }
                .into(),
                absolute_path: Some(layout.data().join(&path)),
                path: Some(path),
                ..result
            };
        }
        return result;
    }
    if let Some(from) = from {
        let parent = Path::new(&from.path).parent();
        let siblings: Vec<_> = catalog
            .documents
            .iter()
            .filter(|d| Path::new(&d.path).parent() == parent)
            .collect();
        if let Some(r) = named(siblings, &target, result.clone()) {
            return r;
        }
    }
    let workspace_docs: Vec<_> = catalog
        .documents
        .iter()
        .filter(|d| {
            d.workspace.is_some()
                && match from {
                    Some(source) => source.workspace == d.workspace,
                    None => {
                        layout.scope.all
                            || d.workspace
                                .as_ref()
                                .is_some_and(|w| layout.scope.workspaces.contains(w))
                    }
                }
        })
        .collect();
    if !workspace_docs.is_empty() {
        let docs = workspace_docs;
        if let Some(r) = named(docs, &target, result.clone()) {
            return r;
        }
    }
    let docs = catalog
        .documents
        .iter()
        .filter(|d| {
            d.space == "shared" && (from.is_some() || layout.scope.shared || layout.scope.all)
        })
        .collect();
    named(docs, &target, result.clone()).unwrap_or(result)
}

fn path_matches(actual: &str, target: &str) -> bool {
    if actual == target {
        return true;
    }
    Path::new(target).extension().is_none()
        && Path::new(actual).with_extension("") == Path::new(target)
}

fn named(docs: Vec<&Document>, target: &str, result: Resolution) -> Option<Resolution> {
    let key = normalize_name(target);
    let files: Vec<_> = docs
        .iter()
        .copied()
        .filter(|d| {
            let path = Path::new(&d.path);
            path.file_name()
                .is_some_and(|n| normalize_name(&n.to_string_lossy()) == key)
                || path
                    .file_stem()
                    .is_some_and(|n| normalize_name(&n.to_string_lossy()) == key)
        })
        .collect();
    if !files.is_empty() {
        return Some(choose(files, result));
    }
    let aliases: Vec<_> = docs
        .into_iter()
        .filter(|d| d.aliases.iter().any(|a| normalize_name(a) == key))
        .collect();
    if aliases.is_empty() {
        None
    } else {
        Some(choose(aliases, result))
    }
}

fn choose(mut docs: Vec<&Document>, result: Resolution) -> Resolution {
    docs.sort_by(|a, b| a.path.cmp(&b.path));
    docs.dedup_by(|a, b| a.path == b.path);
    if docs.len() == 1 {
        finish(docs[0], result)
    } else {
        Resolution {
            status: "ambiguous".into(),
            candidates: docs.iter().map(|d| d.path.clone()).collect(),
            ..result
        }
    }
}

fn finish(doc: &Document, mut result: Resolution) -> Resolution {
    result.path = Some(doc.path.clone());
    result.absolute_path = Some(doc.absolute_path.clone());
    result.status = "resolved".into();
    result.line = Some(1);
    result.end_line = Some(doc.source.lines().count().max(1));
    if let Some(fragment) = &result.fragment
        && !fragment.is_empty()
    {
        let heading = doc
            .headings
            .iter()
            .find(|h| h.slug == *fragment)
            .or_else(|| {
                doc.headings
                    .iter()
                    .find(|h| h.slug == markdown::slug(fragment))
            });
        match heading {
            Some(h) => {
                result.anchor = Some(h.slug.clone());
                result.line = Some(h.line);
                result.end_line = Some(h.end_line);
            }
            None => {
                result.status = "missing_fragment".into();
                result.line = None;
                result.end_line = None;
            }
        }
    }
    result
}

fn is_external(text: &str) -> bool {
    if text.starts_with("//") {
        return true;
    }
    text.split_once(':').is_some_and(|(scheme, _)| {
        !scheme.is_empty()
            && scheme.chars().enumerate().all(|(i, c)| {
                if i == 0 {
                    c.is_ascii_alphabetic()
                } else {
                    c.is_ascii_alphanumeric() || matches!(c, '+' | '-' | '.')
                }
            })
    })
}
