//! Connection to the program explicitly started by the user.
use crate::{
    config::{self, Scope},
    query::Query,
};
use anyhow::{Context, Result, bail, ensure};
use serde::{Deserialize, Serialize};
use serde_json::Value;
use std::{
    fs::{self, File, OpenOptions},
    net::{IpAddr, Ipv4Addr, Ipv6Addr, SocketAddr},
    os::fd::AsRawFd,
    path::PathBuf,
    time::{SystemTime, UNIX_EPOCH},
};

#[derive(Debug, Serialize, Deserialize)]
pub enum AppRequest {
    Query { query: Query, scope: Scope },
    Info,
    Setup,
    Refresh,
    Status,
}
#[derive(Serialize, Deserialize)]
pub struct Call {
    pub instance: String,
    pub request: AppRequest,
}
#[derive(Serialize, Deserialize)]
pub struct Endpoint {
    pub url: String,
    pub instance: String,
    pub pid: u32,
}

fn endpoint_path() -> Result<PathBuf> {
    Ok(config::app_home()?.join("system/connection.json"))
}
pub fn request(request: AppRequest) -> Result<Value> {
    const CONNECT_ERROR: &str = "프로그램에 연결할 수 없습니다. ctm web을 먼저 실행하세요";
    let endpoint: Endpoint =
        serde_json::from_slice(&fs::read(endpoint_path()?).context(CONNECT_ERROR)?)
            .context(CONNECT_ERROR)?;
    let body = serde_json::to_vec(&Call {
        instance: endpoint.instance,
        request,
    })?;
    let mut response = ureq::post(format!("{}/api/command", endpoint.url))
        .header("Content-Type", "application/json")
        .send(body.as_slice())
        .context(CONNECT_ERROR)?;
    let text = std::io::read_to_string(response.body_mut().as_reader()).context(CONNECT_ERROR)?;
    let value: Value = serde_json::from_str(&text).context("응답 오류")?;
    if let Some(error) = value.get("error").and_then(Value::as_str) {
        bail!("{error}");
    }
    value.get("result").cloned().context("응답 오류")
}

pub struct Registration {
    _lock: File,
    path: PathBuf,
    pub instance: String,
}
impl Registration {
    pub fn acquire() -> Result<Self> {
        let path = endpoint_path()?;
        fs::create_dir_all(path.parent().context("설치 위치 없음")?)?;
        let lock = OpenOptions::new()
            .read(true)
            .write(true)
            .create(true)
            .truncate(false)
            .open(path.with_extension("lock"))?;
        // SAFETY: the descriptor is owned by this guard and remains open for its lifetime.
        let locked = unsafe { libc::flock(lock.as_raw_fd(), libc::LOCK_EX | libc::LOCK_NB) };
        ensure!(locked == 0, "이미 실행 중입니다");
        let instance = format!(
            "{}-{}",
            std::process::id(),
            SystemTime::now().duration_since(UNIX_EPOCH)?.as_nanos()
        );
        Ok(Self {
            _lock: lock,
            path,
            instance,
        })
    }
    pub fn publish(&self, address: SocketAddr) -> Result<()> {
        let ip = match address.ip() {
            IpAddr::V4(ip) if ip.is_unspecified() => IpAddr::V4(Ipv4Addr::LOCALHOST),
            IpAddr::V6(ip) if ip.is_unspecified() => IpAddr::V6(Ipv6Addr::LOCALHOST),
            ip => ip,
        };
        let endpoint = Endpoint {
            url: format!("http://{}", SocketAddr::new(ip, address.port())),
            instance: self.instance.clone(),
            pid: std::process::id(),
        };
        let temporary = self.path.with_extension("pending");
        fs::write(&temporary, serde_json::to_vec(&endpoint)?)?;
        fs::rename(temporary, &self.path)?;
        Ok(())
    }
}
impl Drop for Registration {
    fn drop(&mut self) {
        let _ = fs::remove_file(&self.path);
    }
}
