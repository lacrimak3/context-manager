//! Markdown file operations in the user-visible memory root, independent of HTTP.
use crate::config::{slash, validate_workspace};
use anyhow::{Context, Result, bail, ensure};
use serde::Serialize;
use std::{
    fs,
    io::Write,
    path::{Component, Path, PathBuf},
    sync::atomic::{AtomicU64, Ordering},
    time::UNIX_EPOCH,
};

#[derive(Debug)]
pub enum FileError {
    InvalidPath,
    NotFound,
    Exists,
    Conflict,
}
impl std::fmt::Display for FileError {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        f.write_str(match self {
            Self::InvalidPath => "경로 오류",
            Self::NotFound => "문서 없음",
            Self::Exists => "이름 중복",
            Self::Conflict => "변경 충돌",
        })
    }
}
impl std::error::Error for FileError {}

#[derive(Serialize)]
pub struct Entry {
    pub path: String,
    #[serde(rename = "type")]
    pub kind: &'static str,
    pub size_bytes: Option<u64>,
    pub modified_at: Option<u64>,
}

#[derive(Clone)]
pub struct MemoryFiles {
    root: PathBuf,
}
impl MemoryFiles {
    pub fn new(root: &Path) -> Result<Self> {
        Ok(Self {
            root: fs::canonicalize(root).context("기억 홈 없음")?,
        })
    }

    fn path(&self, name: &str) -> Result<PathBuf> {
        let path = Path::new(name);
        let parts: Vec<_> = path.components().collect();
        ensure!(
            !name.contains('\\') && !parts.iter().any(|p| !matches!(p, Component::Normal(_))),
            FileError::InvalidPath
        );
        ensure!(
            parts
                .iter()
                .all(|p| !p.as_os_str().to_string_lossy().starts_with('.')),
            FileError::InvalidPath
        );
        if !name.is_empty() {
            let values: Vec<_> = name.split('/').collect();
            ensure!(
                matches!(values[0], "shared" | "workspaces"),
                FileError::InvalidPath
            );
            if values[0] == "workspaces" && values.len() > 1 {
                validate_workspace(values[1])?;
            }
        }
        let mut absolute = self.root.clone();
        for component in parts {
            absolute.push(component.as_os_str());
            if let Ok(metadata) = fs::symlink_metadata(&absolute) {
                ensure!(!metadata.file_type().is_symlink(), FileError::InvalidPath);
            }
        }
        Ok(absolute)
    }

    fn document(&self, name: &str) -> Result<PathBuf> {
        let path = self.path(name)?;
        let parts: Vec<_> = name.split('/').collect();
        ensure!(
            (parts[0] == "shared" && parts.len() >= 2)
                || (parts[0] == "workspaces" && parts.len() >= 3),
            FileError::InvalidPath
        );
        ensure!(
            path.extension()
                .is_some_and(|e| e == "md" || e == "markdown"),
            FileError::InvalidPath
        );
        Ok(path)
    }

    pub fn list(&self, directory: &str) -> Result<Vec<Entry>> {
        let path = self.path(directory)?;
        ensure!(path.is_dir(), FileError::NotFound);
        let mut entries = Vec::new();
        for entry in fs::read_dir(path)? {
            let entry = entry?;
            let name = entry.file_name();
            if name.to_string_lossy().starts_with('.') {
                continue;
            }
            let file_type = entry.file_type()?;
            if file_type.is_symlink() {
                continue;
            }
            let relative = slash(entry.path().strip_prefix(&self.root)?);
            if self.path(&relative).is_err() {
                continue;
            }
            let directory = file_type.is_dir();
            if !directory && self.document(&relative).is_err() {
                continue;
            }
            if !directory && !file_type.is_file() {
                continue;
            }
            let metadata = entry.metadata()?;
            entries.push(Entry {
                path: relative,
                kind: if directory { "directory" } else { "file" },
                size_bytes: (!directory).then_some(metadata.len()),
                modified_at: metadata
                    .modified()
                    .ok()
                    .and_then(|t| t.duration_since(UNIX_EPOCH).ok())
                    .map(|d| d.as_millis() as u64),
            });
        }
        entries.sort_by(|a, b| {
            (a.kind != "directory", a.path.to_lowercase())
                .cmp(&(b.kind != "directory", b.path.to_lowercase()))
        });
        Ok(entries)
    }

    pub fn write(
        &self,
        name: &str,
        content: &str,
        expected: Option<&str>,
        create: bool,
    ) -> Result<()> {
        let path = self.document(name)?;
        if create {
            ensure!(!path.exists(), FileError::Exists);
        } else {
            let original = fs::read_to_string(&path).map_err(|e| {
                if e.kind() == std::io::ErrorKind::NotFound {
                    anyhow::Error::new(FileError::NotFound)
                } else {
                    e.into()
                }
            })?;
            ensure!(
                expected == Some(version(&original).as_str()),
                FileError::Conflict
            );
        }
        let parent = path.parent().context("폴더 없음")?;
        fs::create_dir_all(parent)?;
        if create {
            let mut file = fs::OpenOptions::new()
                .write(true)
                .create_new(true)
                .open(path)?;
            file.write_all(content.as_bytes())?;
        } else {
            static NEXT: AtomicU64 = AtomicU64::new(0);
            let temporary = parent.join(format!(
                ".ctm-save-{}-{}",
                std::process::id(),
                NEXT.fetch_add(1, Ordering::Relaxed)
            ));
            let result = (|| -> Result<()> {
                let mut output = fs::OpenOptions::new()
                    .write(true)
                    .create_new(true)
                    .open(&temporary)?;
                output.set_permissions(fs::metadata(&path)?.permissions())?;
                output.write_all(content.as_bytes())?;
                drop(output);
                fs::rename(&temporary, &path)?;
                Ok(())
            })();
            if result.is_err() {
                let _ = fs::remove_file(temporary);
            }
            result?;
        }
        Ok(())
    }

    pub fn asset(&self, name: &str) -> Result<Vec<u8>> {
        let path = self.path(name)?;
        if !path.is_file() {
            bail!(FileError::NotFound);
        }
        Ok(fs::read(path)?)
    }
}

pub fn version(source: &str) -> String {
    let hash = source.bytes().fold(0xcbf29ce484222325u64, |hash, byte| {
        (hash ^ u64::from(byte)).wrapping_mul(0x100000001b3)
    });
    format!("{hash:016x}-{}", source.len())
}
