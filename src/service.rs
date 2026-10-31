//! Owns the live memory snapshot. This module has no command parser or terminal I/O.
use crate::{
    config::{Layout, Scope},
    index::Snapshot,
    query::{self, Query},
    search::{AnalysisCache, AnalysisClient},
    system,
};
use anyhow::{Context, Result};
use serde::Serialize;
use serde_json::Value;
use std::{
    collections::BTreeMap,
    path::PathBuf,
    sync::{Arc, Mutex, mpsc},
    thread::{self, JoinHandle},
    time::{Duration, Instant, SystemTime, UNIX_EPOCH},
};
use walkdir::WalkDir;

pub fn prepare(layout: &Layout) -> Result<()> {
    system::ensure_documents(layout)?;
    let engine = crate::engine::Engine::open(layout)?;
    engine.load("fts", false)?;
    crate::search::Tokenizer::with_cache(layout.system().join("kiwi")).prepare()?;
    Ok(())
}

#[derive(Clone, Copy)]
pub struct RefreshPolicy {
    pub scan_interval: Duration,
    pub debounce: Duration,
    pub rescan_interval: Duration,
}

impl Default for RefreshPolicy {
    fn default() -> Self {
        Self {
            scan_interval: Duration::from_secs(1),
            debounce: Duration::from_millis(300),
            rescan_interval: Duration::from_secs(60),
        }
    }
}

#[derive(Debug, Serialize)]
pub struct Status {
    pub pid: u32,
    pub generation: u64,
    pub documents: usize,
    pub indexed_at: u64,
    pub refreshing: bool,
    pub last_error: Option<String>,
}

struct Updates {
    pending: Option<Snapshot>,
    generation: u64,
    indexed_at: u64,
    refreshing: bool,
    last_error: Option<String>,
}

enum Trigger {
    Refresh(mpsc::Sender<std::result::Result<(), String>>),
    Stop,
}

pub struct MemoryService {
    layout: Layout,
    snapshot: Snapshot,
    analyzer: AnalysisClient,
    updates: Arc<Mutex<Updates>>,
    triggers: mpsc::Sender<Trigger>,
    worker: Option<JoinHandle<()>>,
}

impl MemoryService {
    pub fn open(layout: Layout) -> Result<Self> {
        Self::with_policy(layout, RefreshPolicy::default())
    }

    pub fn with_policy(layout: Layout, policy: RefreshPolicy) -> Result<Self> {
        anyhow::ensure!(
            !policy.scan_interval.is_zero() && !policy.rescan_interval.is_zero(),
            "갱신 간격은 0보다 커야 합니다"
        );
        system::ensure_documents(&layout)?;
        let mut analyzer = AnalysisClient::start(layout.system().join("kiwi"))?;
        let initial_stamp = stamp(&layout)?;
        let mut cache = AnalysisCache::new();
        let snapshot = Snapshot::build(&layout, &mut analyzer, &mut cache)?;
        let updates = Arc::new(Mutex::new(Updates {
            pending: None,
            generation: 1,
            indexed_at: timestamp(),
            refreshing: false,
            last_error: None,
        }));
        let (triggers, receiver) = mpsc::channel();
        let worker_layout = layout.clone();
        let worker_analyzer = analyzer.clone();
        let worker_updates = Arc::clone(&updates);
        let worker = thread::Builder::new()
            .name("ctm-index".into())
            .spawn(move || {
                watch(
                    worker_layout,
                    worker_analyzer,
                    cache,
                    initial_stamp,
                    policy,
                    receiver,
                    worker_updates,
                );
            })?;
        Ok(Self {
            layout,
            snapshot,
            analyzer,
            updates,
            triggers,
            worker: Some(worker),
        })
    }

    fn apply_pending(&mut self) {
        let mut updates = self.updates.lock().unwrap_or_else(|e| e.into_inner());
        if let Some(snapshot) = updates.pending.take() {
            self.snapshot = snapshot;
        }
    }

    pub fn execute(&mut self, request: &Query, scope: &Scope) -> Result<Value> {
        self.apply_pending();
        let mut layout = self.layout.clone();
        layout.workspace = if scope.workspaces.len() == 1 {
            scope.workspaces.first().cloned()
        } else {
            None
        };
        layout.scope = scope.clone();
        query::execute(&self.snapshot, &layout, &mut self.analyzer, request)
    }

    pub fn status(&mut self) -> Status {
        let mut updates = self.updates.lock().unwrap_or_else(|e| e.into_inner());
        if let Some(snapshot) = updates.pending.take() {
            self.snapshot = snapshot;
        }
        Status {
            pid: std::process::id(),
            generation: updates.generation,
            documents: self.snapshot.catalog.documents.len(),
            indexed_at: updates.indexed_at,
            refreshing: updates.refreshing,
            last_error: updates.last_error.clone(),
        }
    }

    pub fn directory(&self, path: &str) -> Result<Vec<crate::files::Entry>> {
        crate::files::MemoryFiles::new(&self.layout.data())?.list(path)
    }

    pub fn write_document(
        &mut self,
        path: &str,
        content: &str,
        expected_version: Option<&str>,
        create: bool,
    ) -> Result<Value> {
        crate::files::MemoryFiles::new(&self.layout.data())?.write(
            path,
            content,
            expected_version,
            create,
        )?;
        self.refresh()?;
        self.execute(
            &Query::Read(crate::query::Target {
                target: path.to_owned(),
                from: None,
            }),
            &"all".parse().unwrap(),
        )
    }

    pub fn guide(&self, topic: &str) -> Result<Value> {
        let content = system::guide(&self.layout, topic)?;
        Ok(
            serde_json::json!({"topic":topic,"content":content,"content_html":self.snapshot.engine.html(&content)?}),
        )
    }

    /// Waits for a completed refresh, then makes it visible to subsequent requests.
    pub fn refresh(&mut self) -> Result<Status> {
        let (reply, receiver) = mpsc::channel();
        self.triggers
            .send(Trigger::Refresh(reply))
            .context("기억 갱신을 시작할 수 없습니다")?;
        receiver
            .recv()
            .context("기억 갱신이 중단됐습니다")?
            .map_err(anyhow::Error::msg)?;
        Ok(self.status())
    }
}

impl Drop for MemoryService {
    fn drop(&mut self) {
        let _ = self.triggers.send(Trigger::Stop);
        if let Some(worker) = self.worker.take() {
            let _ = worker.join();
        }
    }
}

type Stamp = BTreeMap<PathBuf, (u64, SystemTime)>;

fn stamp(layout: &Layout) -> Result<Stamp> {
    let mut files = BTreeMap::new();
    for entry in WalkDir::new(layout.data())
        .follow_links(false)
        .into_iter()
        .filter_entry(|e| e.depth() == 0 || !e.file_name().to_string_lossy().starts_with('.'))
    {
        let entry = entry?;
        if entry.file_type().is_file() {
            let metadata = entry.metadata()?;
            files.insert(
                entry.path().to_owned(),
                (metadata.len(), metadata.modified()?),
            );
        }
    }
    Ok(files)
}

fn timestamp() -> u64 {
    SystemTime::now()
        .duration_since(UNIX_EPOCH)
        .unwrap_or_default()
        .as_secs()
}

fn watch(
    layout: Layout,
    mut analyzer: AnalysisClient,
    mut cache: AnalysisCache,
    mut previous: Stamp,
    policy: RefreshPolicy,
    triggers: mpsc::Receiver<Trigger>,
    updates: Arc<Mutex<Updates>>,
) {
    let mut last_full = Instant::now();
    loop {
        let mut replies = Vec::new();
        match triggers.recv_timeout(policy.scan_interval) {
            Ok(Trigger::Refresh(reply)) => replies.push(reply),
            Ok(Trigger::Stop) | Err(mpsc::RecvTimeoutError::Disconnected) => return,
            Err(mpsc::RecvTimeoutError::Timeout) => (),
        }
        for trigger in triggers.try_iter() {
            match trigger {
                Trigger::Refresh(reply) => replies.push(reply),
                Trigger::Stop => return,
            }
        }
        let current = match stamp(&layout) {
            Ok(current) => current,
            Err(error) => {
                failed(&updates, format!("{error:#}"), replies);
                continue;
            }
        };
        if replies.is_empty() && current == previous && last_full.elapsed() < policy.rescan_interval
        {
            continue;
        }
        if replies.is_empty() {
            // Debounce editor save bursts, and allow shutdown while waiting.
            match triggers.recv_timeout(policy.debounce) {
                Ok(Trigger::Refresh(reply)) => replies.push(reply),
                Ok(Trigger::Stop) | Err(mpsc::RecvTimeoutError::Disconnected) => return,
                Err(mpsc::RecvTimeoutError::Timeout) => (),
            }
        }
        updates.lock().unwrap_or_else(|e| e.into_inner()).refreshing = true;
        // An edit during the build must remain detectable by the next scan.
        let result = stamp(&layout).and_then(|before| {
            Snapshot::build(&layout, &mut analyzer, &mut cache).map(|snapshot| (snapshot, before))
        });
        match result {
            Ok((snapshot, before)) => {
                previous = before;
                last_full = Instant::now();
                {
                    let mut updates = updates.lock().unwrap_or_else(|e| e.into_inner());
                    // Retain only the latest completed snapshot when the session is idle.
                    updates.pending = Some(snapshot);
                    updates.generation += 1;
                    updates.indexed_at = timestamp();
                    updates.refreshing = false;
                    updates.last_error = None;
                }
                for reply in replies {
                    let _ = reply.send(Ok(()));
                }
            }
            Err(error) => failed(&updates, format!("{error:#}"), replies),
        }
    }
}

fn failed(
    updates: &Mutex<Updates>,
    error: String,
    replies: Vec<mpsc::Sender<std::result::Result<(), String>>>,
) {
    {
        let mut updates = updates.lock().unwrap_or_else(|e| e.into_inner());
        updates.refreshing = false;
        updates.last_error = Some(error.clone());
    }
    for reply in replies {
        let _ = reply.send(Err(error.clone()));
    }
}
