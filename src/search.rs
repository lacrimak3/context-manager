use crate::{catalog::Document, engine::Engine, markdown};
use anyhow::{Context, Result};
use kiwi_rs::Kiwi;
use regex::Regex;
use serde::Serialize;
use std::{
    collections::{HashMap, HashSet},
    sync::{Arc, LazyLock, mpsc},
    thread,
};
use unicode_normalization::UnicodeNormalization;

static TECHNICAL: LazyLock<Regex> =
    LazyLock::new(|| Regex::new(r"[A-Za-z0-9]+(?:[._/\\:-][A-Za-z0-9]+)*(?:\+\+|#)?").unwrap());

pub struct Tokenizer {
    kiwi: Option<Kiwi>,
    cache: Option<std::path::PathBuf>,
}

impl Tokenizer {
    pub fn new() -> Self {
        Self {
            kiwi: None,
            cache: None,
        }
    }
    pub(crate) fn with_cache(cache: std::path::PathBuf) -> Self {
        Self {
            kiwi: None,
            cache: Some(cache),
        }
    }
    pub fn prepare(&mut self) -> Result<String> {
        let kiwi = self.kiwi()?;
        kiwi.library_version()
            .context("Kiwi 버전을 읽을 수 없습니다")
    }
    fn kiwi(&mut self) -> Result<&Kiwi> {
        if self.kiwi.is_none() {
            self.kiwi = Some(
                crate::runtime::kiwi(self.cache.as_deref())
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

pub trait Analyze {
    fn analyze(&mut self, text: &str) -> Result<Vec<String>>;
}

impl Analyze for Tokenizer {
    fn analyze(&mut self, text: &str) -> Result<Vec<String>> {
        self.tokenize(text)
    }
}

type AnalysisReply = mpsc::Sender<std::result::Result<Vec<String>, String>>;

#[derive(Clone)]
pub struct AnalysisClient {
    worker: Arc<AnalysisWorker>,
}

struct AnalysisWorker {
    sender: Option<mpsc::Sender<(String, AnalysisReply)>>,
    thread: Option<thread::JoinHandle<()>>,
}

impl Drop for AnalysisWorker {
    fn drop(&mut self) {
        self.sender.take();
        if let Some(thread) = self.thread.take() {
            let _ = thread.join();
        }
    }
}

impl AnalysisClient {
    pub fn start(cache: std::path::PathBuf) -> Result<Self> {
        let (sender, receiver) = mpsc::channel::<(String, AnalysisReply)>();
        let (ready_tx, ready_rx) = mpsc::channel();
        let thread = thread::Builder::new()
            .name("ctm-analysis".into())
            .spawn(move || {
                // Kiwi stays on its owning thread; its native handles are never shared.
                let mut tokenizer = Tokenizer::with_cache(cache);
                let ready = tokenizer
                    .prepare()
                    .map(|_| ())
                    .map_err(|e| format!("{e:#}"));
                let failed = ready.is_err();
                let _ = ready_tx.send(ready);
                if failed {
                    return;
                }
                for (text, reply) in receiver {
                    let _ = reply.send(tokenizer.tokenize(&text).map_err(|e| format!("{e:#}")));
                }
            })?;
        ready_rx
            .recv()
            .context("검색 준비가 중단됐습니다")?
            .map_err(anyhow::Error::msg)?;
        Ok(Self {
            worker: Arc::new(AnalysisWorker {
                sender: Some(sender),
                thread: Some(thread),
            }),
        })
    }
}

impl Analyze for AnalysisClient {
    fn analyze(&mut self, text: &str) -> Result<Vec<String>> {
        let (reply, receiver) = mpsc::channel();
        self.worker
            .sender
            .as_ref()
            .unwrap()
            .send((text.to_owned(), reply))
            .context("검색 서비스가 종료됐습니다")?;
        receiver
            .recv()
            .context("검색 분석이 중단됐습니다")?
            .map_err(anyhow::Error::msg)
    }
}

pub struct AnalyzedDocument {
    source: String,
    tokens: String,
    lines: Vec<HashSet<String>>,
}

pub type AnalysisCache = HashMap<String, Arc<AnalyzedDocument>>;

pub struct SearchIndex {
    analyzed: AnalysisCache,
}

impl SearchIndex {
    pub fn build(
        engine: &Engine,
        documents: &[Document],
        analyzer: &mut impl Analyze,
        cache: &mut AnalysisCache,
    ) -> Result<Self> {
        engine.load("fts", false)?;
        engine.connection.execute_batch(
            "CREATE TABLE search_documents(path VARCHAR PRIMARY KEY, space VARCHAR, workspace VARCHAR, tokens VARCHAR);
             CREATE INDEX search_workspace ON search_documents(workspace);"
        )?;
        let mut analyzed = HashMap::new();
        for doc in documents {
            let entry = if let Some(entry) = cache.get(&doc.path).filter(|v| v.source == doc.source)
            {
                Arc::clone(entry)
            } else {
                let input = format!("{}\n{}\n{}", doc.title, doc.aliases.join(" "), doc.plain);
                let tokens = analyzer.analyze(&input)?.join(" ");
                let lines = doc
                    .source
                    .lines()
                    .map(|line| {
                        analyzer
                            .analyze(line)
                            .map(|terms| terms.into_iter().collect())
                    })
                    .collect::<Result<Vec<_>>>()?;
                let entry = Arc::new(AnalyzedDocument {
                    source: doc.source.clone(),
                    tokens,
                    lines,
                });
                cache.insert(doc.path.clone(), Arc::clone(&entry));
                entry
            };
            engine.connection.execute(
                "INSERT INTO search_documents VALUES (?,?,?,?)",
                duckdb::params![doc.path, doc.space, doc.workspace, entry.tokens],
            )?;
            analyzed.insert(doc.path.clone(), entry);
        }
        cache.retain(|path, _| analyzed.contains_key(path));
        if !analyzed.is_empty() {
            engine.connection.execute_batch(
                "PRAGMA create_fts_index('search_documents', 'path', 'tokens', stemmer='none', stopwords='none', ignore='\\s+', strip_accents=false, lower=false);"
            )?;
        }
        Ok(Self { analyzed })
    }

    pub fn search(
        &self,
        engine: &Engine,
        catalog: &crate::catalog::Catalog,
        scope: &crate::config::Scope,
        analyzer: &mut impl Analyze,
        request: SearchRequest<'_>,
    ) -> Result<Vec<Hit>> {
        let query = analyzer.analyze(request.query)?;
        anyhow::ensure!(!query.is_empty(), "검색할 수 있는 단어가 없습니다");
        if self.analyzed.is_empty() {
            return Ok(vec![]);
        }
        let mut conditions = Vec::new();
        if scope.all {
            conditions.push("true".to_owned());
        }
        if scope.shared {
            conditions.push("space = 'shared'".to_owned());
        }
        for workspace in &scope.workspaces {
            conditions.push(format!("workspace = '{}'", crate::engine::quote(workspace)));
        }
        let scope_sql = if conditions.is_empty() {
            "false".into()
        } else {
            conditions.join(" OR ")
        };
        // Restrict the scope before LIMIT so other workspaces cannot crowd out hits.
        let sql = format!(
            "SELECT path, score FROM (
                SELECT path, fts_main_search_documents.match_bm25(path, ?, conjunctive := ?) AS score
                FROM search_documents WHERE ({scope_sql}) AND starts_with(path, ?)
             ) WHERE score IS NOT NULL ORDER BY score DESC, path LIMIT ?"
        );
        let mut statement = engine.connection.prepare(&sql)?;
        let rows = statement.query_map(
            duckdb::params![
                query.join(" "),
                request.all_terms,
                request.path_prefix.unwrap_or(""),
                request.limit as i64
            ],
            |r| Ok((r.get::<_, String>(0)?, r.get::<_, f64>(1)?)),
        )?;
        let mut hits = Vec::new();
        for row in rows {
            let (path, score) = row?;
            let doc = catalog
                .document(&path)
                .context("검색 대상 문서가 없습니다")?;
            let (line, snippet) = if request.content {
                let found = self.analyzed[&path]
                    .lines
                    .iter()
                    .position(|terms| query.iter().any(|q| terms.contains(q)))
                    .map(|i| i + 1)
                    .unwrap_or(1);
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
}

pub struct SearchRequest<'a> {
    pub query: &'a str,
    pub path_prefix: Option<&'a str>,
    pub limit: usize,
    pub content: bool,
    pub all_terms: bool,
}
