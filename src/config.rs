use anyhow::{Context, Result, bail};
use serde::{Deserialize, Serialize};
use std::path::{Component, Path, PathBuf};

#[derive(Clone, Debug, Serialize, Deserialize)]
pub struct Scope {
    pub shared: bool,
    pub all: bool,
    pub workspaces: Vec<String>,
}

impl Default for Scope {
    fn default() -> Self {
        Self {
            shared: true,
            all: false,
            workspaces: vec![],
        }
    }
}

impl std::str::FromStr for Scope {
    type Err = String;
    fn from_str(text: &str) -> std::result::Result<Self, Self::Err> {
        let mut scope = Self {
            shared: false,
            all: false,
            workspaces: vec![],
        };
        for value in text.split(',').map(str::trim) {
            match value {
                "shared" => scope.shared = true,
                "all" => scope.all = true,
                "" => return Err("조회 범위를 지정하세요".into()),
                name => {
                    let name = name.strip_prefix("workspaces/").unwrap_or(name);
                    validate_workspace(name).map_err(|e| e.to_string())?;
                    if !scope.workspaces.iter().any(|w| w == name) {
                        scope.workspaces.push(name.into());
                    }
                }
            }
        }
        Ok(scope)
    }
}

#[derive(Debug, Clone)]
pub struct Layout {
    pub home: PathBuf,
    pub workspace: Option<String>,
    pub scope: Scope,
}

impl Layout {
    pub fn discover(home: Option<PathBuf>, scope: Option<Scope>, cwd: &Path) -> Result<Self> {
        let scope = match scope {
            Some(scope) => scope,
            None => std::env::var("CTM_SCOPE")
                .ok()
                .map(|v| v.parse::<Scope>().map_err(anyhow::Error::msg))
                .transpose()?
                .unwrap_or_default(),
        };
        let workspace = if scope.workspaces.len() == 1 {
            scope.workspaces.first().cloned()
        } else {
            None
        };
        let home = home.unwrap_or(app_home()?.join("data"));
        let home = absolute(&expand_home(&home)?, cwd);
        Ok(Self {
            home,
            workspace,
            scope,
        })
    }

    pub fn data(&self) -> PathBuf {
        self.home.clone()
    }
    pub fn system(&self) -> PathBuf {
        app_home().expect("ctm installation home").join("system")
    }
    pub fn shared(&self) -> PathBuf {
        self.data().join("shared")
    }
    pub fn workspace_path(&self) -> Option<PathBuf> {
        self.workspace
            .as_ref()
            .map(|w| self.data().join("workspaces").join(w))
    }
}

pub fn app_home() -> Result<PathBuf> {
    let path = std::env::var_os("CTM_HOME").map(PathBuf::from).unwrap_or(
        dirs::home_dir()
            .context("사용자 홈 경로가 필요합니다")?
            .join(".ctm"),
    );
    let path = expand_home(&path)?;
    Ok(if path.is_absolute() {
        path
    } else {
        absolute(&path, &std::env::current_dir()?)
    })
}

pub fn validate_workspace(name: &str) -> Result<()> {
    if name.is_empty()
        || name == "."
        || name == ".."
        || matches!(name, "shared" | "all")
        || !name
            .chars()
            .all(|c| c.is_alphanumeric() || c == '-' || c == '_')
    {
        bail!("워크스페이스 이름에는 문자, 숫자, '-'와 '_'를 사용하세요: {name}");
    }
    Ok(())
}

pub fn expand_home(path: &Path) -> Result<PathBuf> {
    let text = path.to_string_lossy();
    if text == "~" {
        return dirs::home_dir().context("사용자 홈 경로가 필요합니다");
    }
    if let Some(rest) = text.strip_prefix("~/").or_else(|| text.strip_prefix("~\\")) {
        return Ok(dirs::home_dir()
            .context("사용자 홈 경로가 필요합니다")?
            .join(rest));
    }
    Ok(path.to_owned())
}

pub fn absolute(path: &Path, cwd: &Path) -> PathBuf {
    if path.is_absolute() {
        path.to_owned()
    } else {
        cwd.join(path)
    }
}

pub fn slash(path: &Path) -> String {
    path.to_string_lossy().replace('\\', "/")
}

pub fn normalize_relative(path: &Path) -> Option<PathBuf> {
    let mut output = PathBuf::new();
    for part in path.components() {
        match part {
            Component::Normal(p) => output.push(p),
            Component::CurDir => (),
            Component::ParentDir => {
                if !output.pop() {
                    return None;
                }
            }
            Component::RootDir | Component::Prefix(_) => return None,
        }
    }
    Some(output)
}
