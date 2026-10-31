use crate::config::Layout;
use anyhow::{Context, Result};
use duckdb::{Connection, params};
use serde_json::Value;

pub struct Engine {
    pub connection: Connection,
}

impl Engine {
    pub fn open(layout: &Layout) -> Result<Self> {
        #[cfg(ctm_external_duckdb_static)]
        linked_extensions::register()?;
        let connection = Connection::open_in_memory().context("DuckDB를 열 수 없습니다")?;
        let extensions = layout.system().join("extensions");
        std::fs::create_dir_all(&extensions)?;
        connection.execute_batch(&format!(
            "SET extension_directory = '{}';",
            quote(&extensions.to_string_lossy())
        ))?;
        let engine = Self { connection };
        for name in ["markdown", "yaml"] {
            engine.load(name, true)?;
        }
        engine.load("json", false)?;
        Ok(engine)
    }

    pub fn load(&self, name: &str, community: bool) -> Result<()> {
        if self
            .connection
            .execute_batch(&format!("LOAD {name};"))
            .is_err()
        {
            let from = if community { " FROM community" } else { "" };
            self.connection.execute_batch(&format!("INSTALL {name}{from}; LOAD {name};"))
                .with_context(|| format!("DuckDB {name} 확장을 준비할 수 없습니다. 네트워크 연결과 ctm 시스템 경로를 확인하세요"))?;
        }
        Ok(())
    }

    pub fn metadata(&self, source: &str) -> Result<Value> {
        let raw: Option<String> =
            self.connection
                .query_row("SELECT md_extract_frontmatter(?)", [source], |r| r.get(0))?;
        match raw.filter(|r| !r.trim().is_empty()) {
            Some(raw) => {
                let text: String = self.connection.query_row(
                    "SELECT CAST(yaml_to_json(yaml(?)) AS VARCHAR)",
                    [raw],
                    |r| r.get(0),
                )?;
                let value: Value = serde_json::from_str(&text)?;
                anyhow::ensure!(value.is_object(), "프론트매터는 YAML 객체여야 합니다");
                Ok(value)
            }
            None => Ok(serde_json::json!({})),
        }
    }

    pub fn plain(&self, source: &str) -> Result<String> {
        self.connection
            .query_row("SELECT md_to_text(?)", [source], |r| r.get(0))
            .context("Markdown 텍스트를 해석할 수 없습니다")
    }

    pub fn html(&self, source: &str) -> Result<String> {
        self.connection
            .query_row("SELECT md_to_html(?)", [source], |r| r.get(0))
            .context("문서를 표시할 수 없습니다")
    }

    pub fn links(&self, source: &str, wiki: bool) -> Result<Value> {
        let sql = if wiki {
            "SELECT CAST(to_json(md_extract_wikilinks(?)) AS VARCHAR)"
        } else {
            "SELECT CAST(to_json(md_extract_links(?)) AS VARCHAR)"
        };
        let text: String = self
            .connection
            .query_row(sql, params![source], |r| r.get(0))?;
        Ok(serde_json::from_str(&text)?)
    }
}

pub fn quote(text: &str) -> String {
    text.replace('\'', "''")
}

#[cfg(ctm_external_duckdb_static)]
mod linked_extensions {
    use anyhow::Result;
    use std::ffi::c_void;
    type Describe = unsafe extern "C" fn(*mut c_void) -> i32;
    unsafe extern "C" {
        fn duckdb_register_static_extension(describe: Option<Describe>) -> i32;
        fn duckdb_extension_httplib_describe(descriptor: *mut c_void) -> i32;
        fn duckdb_extension_loadable_extensions_describe(descriptor: *mut c_void) -> i32;
        fn duckdb_extension_core_functions_describe(descriptor: *mut c_void) -> i32;
        fn duckdb_extension_json_describe(descriptor: *mut c_void) -> i32;
        fn duckdb_extension_fts_describe(descriptor: *mut c_void) -> i32;
    }
    pub fn register() -> Result<()> {
        static REGISTERED: std::sync::OnceLock<std::result::Result<(), String>> =
            std::sync::OnceLock::new();
        REGISTERED
            .get_or_init(|| register_all().map_err(|e| format!("{e:#}")))
            .as_ref()
            .map(|_| ())
            .map_err(|e| anyhow::anyhow!("{e}"))
    }

    fn register_all() -> Result<()> {
        for describe in [
            duckdb_extension_httplib_describe as Describe,
            duckdb_extension_loadable_extensions_describe,
            duckdb_extension_core_functions_describe,
            duckdb_extension_json_describe,
            duckdb_extension_fts_describe,
        ] {
            // DuckDB allocates the descriptor and copies registration data before returning.
            anyhow::ensure!(
                unsafe { duckdb_register_static_extension(Some(describe)) } == 0,
                "문서 조회 기능을 준비할 수 없습니다"
            );
        }
        Ok(())
    }
}
