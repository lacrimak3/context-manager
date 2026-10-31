use crate::config::Layout;
use anyhow::{Context, Result};
use serde_json::{Value, json};
use std::path::Path;

pub const GUIDE: &str = include_str!("../system/guide.md");
pub const SETUP: &str = include_str!("../system/setup.md");
pub const LINKS: &str = include_str!("../system/links.md");

pub fn ensure_documents(layout: &Layout) -> Result<()> {
    std::fs::create_dir_all(layout.system()).context("ctm 사용 안내 위치를 준비할 수 없습니다")?;
    std::fs::create_dir_all(layout.shared()).context("ctm 공용 공간을 준비할 수 없습니다")?;
    std::fs::create_dir_all(layout.data().join("workspaces"))
        .context("ctm 워크스페이스 위치를 준비할 수 없습니다")?;
    Ok(())
}

pub fn guide(_layout: &Layout, topic: &str) -> Result<String> {
    let content = match topic {
        "usage" | "guide" => GUIDE,
        "setup" => SETUP,
        "links" => LINKS,
        _ => anyhow::bail!("사용 안내 주제: usage, setup, links"),
    };
    Ok(content.to_owned())
}

pub fn info(layout: &Layout) -> Value {
    json!({"version":env!("CARGO_PKG_VERSION"),"home":layout.home,"system":layout.system(),"data":layout.data(),"shared":layout.shared(),"workspaces":layout.data().join("workspaces"),"workspace_id":layout.workspace,"workspace_path":layout.workspace_path(),"scope":{"shared":layout.scope.shared,"all":layout.scope.all,"workspaces":layout.scope.workspaces},"guide_command":"ctm guide"})
}

pub fn setup(layout: &Layout, _cwd: &Path) -> Result<Value> {
    let instructions = guide(layout, "setup")?;
    let template = instructions
        .split_once("```markdown\n")
        .and_then(|(_, rest)| rest.split_once("\n```").map(|(template, _)| template))
        .context("설정 지침의 CTM 사용법 템플릿을 찾을 수 없습니다")?;
    Ok(json!({
        "workspace_id":layout.workspace,
        "workspace_path":layout.workspace_path(),
        "shared_path":layout.shared(),
        "workspaces_path":layout.data().join("workspaces"),
        "agent_instructions":template,
        "instructions":instructions,
    }))
}
