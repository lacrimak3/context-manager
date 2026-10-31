//! Presentation derived once from the catalog's extracted and resolved relationships.
//! This module does not discover links or resolve document names.
use crate::{catalog::Document, engine::Engine, markdown::Heading};
use anyhow::Result;
use serde_json::Value;
use std::collections::BTreeMap;

const HREF_ENCODE: &percent_encoding::AsciiSet = &percent_encoding::CONTROLS
    .add(b' ')
    .add(b'"')
    .add(b'<')
    .add(b'>')
    .add(b'\\');

pub struct DocumentView {
    pub html: String,
}
impl DocumentView {
    pub fn build(engine: &Engine, document: &Document, relationships: &[Value]) -> Result<Self> {
        let mut source = document.body_source.clone();
        let mut replacements = BTreeMap::new();
        for edge in relationships.iter().filter(|e| e["kind"] == "wiki") {
            let target = edge["target"].as_str().unwrap_or_default();
            let fragment = edge["fragment"]
                .as_str()
                .filter(|v| !v.is_empty())
                .map(|v| format!("#{v}"))
                .unwrap_or_default();
            let alias = edge["label"]
                .as_str()
                .filter(|v| !v.is_empty())
                .map(|v| format!("|{v}"))
                .unwrap_or_default();
            let reference = format!("[[{target}{fragment}{alias}]]");
            let line = edge["line"].as_u64().unwrap_or(1) as usize;
            let offset: usize = document
                .wiki_source
                .split_inclusive('\n')
                .take(line.saturating_sub(1))
                .map(str::len)
                .sum();
            let Some(text) = document.wiki_source.lines().nth(line.saturating_sub(1)) else {
                continue;
            };
            // The extractor has already identified the exact reference and line. Only locate
            // that known reference in the masked source; code examples cannot be substituted.
            for (column, _) in text.match_indices(&reference) {
                let start = offset + column;
                let label = edge["label"]
                    .as_str()
                    .unwrap_or(target)
                    .replace('\\', "\\\\")
                    .replace('[', "\\[")
                    .replace(']', "\\]");
                let replacement = format!("[{label}]({})", destination(edge, &document.path));
                let begin = if start > 0 && source.as_bytes().get(start - 1) == Some(&b'!') {
                    start - 1
                } else {
                    start
                };
                replacements.insert(begin, (start + reference.len(), replacement));
            }
        }
        for (start, (end, replacement)) in replacements.into_iter().rev() {
            source.replace_range(start..end, &replacement);
        }
        let mut html = engine.html(&source)?;
        for edge in relationships
            .iter()
            .filter(|e| e["kind"] == "markdown" && e["resolution"]["status"] != "external")
        {
            let original = format!(
                "{}{}",
                edge["target"].as_str().unwrap_or_default(),
                edge["fragment"]
                    .as_str()
                    .filter(|s| !s.is_empty())
                    .map(|v| format!("#{v}"))
                    .unwrap_or_default()
            );
            let encoded = percent_encoding::utf8_percent_encode(&original, HREF_ENCODE).to_string();
            html = html.replace(
                &format!("href=\"{}\"", escape(&encoded)),
                &format!("href=\"{}\"", escape(&destination(edge, &document.path))),
            );
        }
        let mut cursor = 0;
        for heading in &document.headings {
            let marker = format!("<h{}>", heading.level);
            if let Some(relative) = html[cursor..].find(&marker) {
                let start = cursor + relative;
                let replacement = format!("<h{} id=\"{}\">", heading.level, escape(&heading.slug));
                html.replace_range(start..start + marker.len(), &replacement);
                cursor = start + replacement.len();
            }
        }
        Ok(Self { html })
    }

    pub fn section(&self, headings: &[Heading], start: usize, end: usize) -> String {
        let begin = headings
            .iter()
            .find(|h| h.line == start)
            .and_then(|h| {
                self.html
                    .find(&format!("<h{} id=\"{}\">", h.level, escape(&h.slug)))
            })
            .unwrap_or(0);
        let finish = headings
            .iter()
            .find(|h| h.line > end)
            .and_then(|h| {
                self.html
                    .find(&format!("<h{} id=\"{}\">", h.level, escape(&h.slug)))
            })
            .unwrap_or(self.html.len());
        self.html[begin..finish.max(begin)].to_owned()
    }
}

fn destination(edge: &Value, source: &str) -> String {
    let resolution = &edge["resolution"];
    if resolution["status"] == "external" {
        return resolution["target"].as_str().unwrap_or_default().to_owned();
    }
    let mut query = form_urlencoded::Serializer::new(String::new());
    if resolution["status"] == "resolved" {
        query.append_pair("file", resolution["path"].as_str().unwrap_or_default());
        if let Some(anchor) = resolution["anchor"].as_str() {
            query.append_pair("anchor", anchor);
        }
    } else if resolution["status"] == "attachment" {
        query.append_pair("path", resolution["path"].as_str().unwrap_or_default());
        return format!("/api/viewer/asset?{}", query.finish());
    } else {
        let target = format!(
            "{}{}",
            edge["target"].as_str().unwrap_or_default(),
            edge["fragment"]
                .as_str()
                .map(|fragment| format!("#{fragment}"))
                .unwrap_or_default()
        );
        query
            .append_pair("target", &target)
            .append_pair("from", source);
    }
    format!("/?{}", query.finish())
}
fn escape(value: &str) -> String {
    value
        .replace('&', "&amp;")
        .replace('"', "&quot;")
        .replace('<', "&lt;")
        .replace('>', "&gt;")
}
