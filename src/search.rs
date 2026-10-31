use crate::{catalog::Document, engine::Engine, markdown};
use anyhow::{Context, Result};
use kiwi_rs::Kiwi;
use regex::Regex;
use serde::Serialize;
use std::sync::LazyLock;
use unicode_normalization::UnicodeNormalization;

static TECHNICAL: LazyLock<Regex> =
    LazyLock::new(|| Regex::new(r"[A-Za-z0-9]+(?:[._/\\:-][A-Za-z0-9]+)*(?:\+\+|#)?").unwrap());

pub struct Tokenizer {
    kiwi: Option<Kiwi>,
}

impl Tokenizer {
    pub fn new() -> Self {
        Self { kiwi: None }
    }
    pub fn prepare(&mut self) -> Result<String> {
        let kiwi = self.kiwi()?;
        kiwi.library_version()
            .context("Kiwi 버전을 읽을 수 없습니다")
    }
    fn kiwi(&mut self) -> Result<&Kiwi> {
        if self.kiwi.is_none() {
            self.kiwi = Some(
                crate::runtime::kiwi()
                    .context("한국어 검색을 준비할 수 없습니다. 네트워크 연결을 확인하세요")?,
            );
        }
        Ok(self.kiwi.as_ref().unwrap())
    }
    pub fn tokenize(&mut self, text: &str) -> Result<Vec<String>> {
        let text: String = text.nfkc().collect();
        let mut tokens = Vec::new();
        for found in TECHNICAL.find_iter(&text) {
            let original = found.as_str();
            tokens.push(original.to_lowercase());
            if original
                .chars()
                .any(|c| matches!(c, '_' | '-' | '.' | '/' | '\\' | ':'))
            {
                for part in original
                    .split(|c: char| !c.is_ascii_alphanumeric())
                    .filter(|p| !p.is_empty())
                {
                    if part.to_lowercase() != original.to_lowercase() {
                        tokens.push(part.to_lowercase());
                    }
                    append_camel(part, &mut tokens);
                }
            } else {
                append_camel(original, &mut tokens);
            }
        }
        if text.chars().any(is_hangul) {
            for token in self
                .kiwi()?
                .tokenize(&text)
                .context("한국어를 분석할 수 없습니다")?
            {
                if token.form.chars().any(is_hangul)
                    && (token.tag.starts_with('N')
                        || token.tag.starts_with('V')
                        || matches!(token.tag.as_str(), "XR" | "MAG" | "MAJ"))
                {
                    tokens.push(token.form.to_lowercase());
                }
            }
        }
        Ok(tokens)
    }
}

impl Default for Tokenizer {
    fn default() -> Self {
        Self::new()
    }
}

fn append_camel(original: &str, output: &mut Vec<String>) {
    if !original.bytes().all(|b| b.is_ascii_alphanumeric()) {
        return;
    }
    let bytes = original.as_bytes();
    let mut cuts = vec![0];
    for i in 1..bytes.len() {
        let (previous, current) = (bytes[i - 1], bytes[i]);
        let next = bytes.get(i + 1).copied();
        if (previous.is_ascii_lowercase() && current.is_ascii_uppercase())
            || (previous.is_ascii_uppercase()
                && current.is_ascii_uppercase()
                && next.is_some_and(|b| b.is_ascii_lowercase()))
            || previous.is_ascii_digit() != current.is_ascii_digit()
        {
            cuts.push(i);
        }
    }
    if cuts.len() > 1 {
        cuts.push(original.len());
        output.extend(
            cuts.windows(2)
                .map(|range| original[range[0]..range[1]].to_lowercase()),
        );
    }
}
fn is_hangul(c: char) -> bool {
    matches!(c,'\u{1100}'..='\u{11ff}'|'\u{3130}'..='\u{318f}'|'\u{ac00}'..='\u{d7af}')
}

#[derive(Debug, Serialize)]
pub struct Hit {
    pub path: String,
    pub absolute_path: std::path::PathBuf,
    pub title: String,
    pub space: String,
    pub workspace: Option<String>,
    pub score: f64,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub line: Option<usize>,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub content: Option<String>,
}

pub fn search(
    engine: &Engine,
    documents: &[&Document],
    tokenizer: &mut Tokenizer,
    query: &str,
    limit: usize,
    content: bool,
    all_terms: bool,
) -> Result<Vec<Hit>> {
    let query = tokenizer.tokenize(query)?;
    anyhow::ensure!(!query.is_empty(), "검색할 수 있는 단어가 없습니다");
    if documents.is_empty() {
        return Ok(vec![]);
    }
    engine.load("fts", false)?;
    engine.connection.execute_batch("DROP SCHEMA IF EXISTS fts_main_search_documents CASCADE; DROP TABLE IF EXISTS search_documents; CREATE TABLE search_documents(path VARCHAR PRIMARY KEY, tokens VARCHAR);")?;
    for doc in documents {
        let input = format!("{}\n{}\n{}", doc.title, doc.aliases.join(" "), doc.plain);
        let tokens = tokenizer.tokenize(&input)?.join(" ");
        engine.connection.execute(
            "INSERT INTO search_documents VALUES (?,?)",
            duckdb::params![doc.path, tokens],
        )?;
    }
    engine.connection.execute_batch("PRAGMA create_fts_index('search_documents', 'path', 'tokens', stemmer='none', stopwords='none', ignore='\\s+', strip_accents=false, lower=false);")?;
    let mut statement=engine.connection.prepare("SELECT path, score FROM (SELECT path, fts_main_search_documents.match_bm25(path, ?, conjunctive := ?) AS score FROM search_documents) WHERE score IS NOT NULL ORDER BY score DESC, path LIMIT ?")?;
    let rows = statement.query_map(
        duckdb::params![query.join(" "), all_terms, limit as i64],
        |r| Ok((r.get::<_, String>(0)?, r.get::<_, f64>(1)?)),
    )?;
    let mut hits = Vec::new();
    for row in rows {
        let (path, score) = row?;
        let doc = documents
            .iter()
            .find(|d| d.path == path)
            .context("검색 대상 문서가 없습니다")?;
        let (line, snippet) = if content {
            let mut found = 1;
            for (i, text) in doc.source.lines().enumerate() {
                if tokenizer.tokenize(text)?.iter().any(|t| query.contains(t)) {
                    found = i + 1;
                    break;
                }
            }
            (Some(found), Some(markdown::excerpt(&doc.source, found, 3)))
        } else {
            (None, None)
        };
        hits.push(Hit {
            path,
            absolute_path: doc.absolute_path.clone(),
            title: doc.title.clone(),
            space: doc.space.clone(),
            workspace: doc.workspace.clone(),
            score,
            line,
            content: snippet,
        });
    }
    Ok(hits)
}
