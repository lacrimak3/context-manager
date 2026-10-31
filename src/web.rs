//! HTTP adaptation and embedded assets; document operations are shared with the CLI.
use crate::{
    config::Layout,
    connection::{AppRequest, Call, Registration},
    files::{FileError, MemoryFiles},
    query::{Query, Target},
    service::MemoryService,
};
use anyhow::{Context, Result};
use serde::{Deserialize, Serialize};
use serde_json::{Value, json};
use std::{
    collections::HashMap,
    io::Read,
    net::{IpAddr, SocketAddr},
    sync::{Arc, Mutex},
};
use tiny_http::{Header, Response, Server, StatusCode};

#[derive(Clone, Serialize)]
pub struct HelpPage {
    pub command: String,
    pub content: String,
}

pub struct WebApplication {
    layout: Layout,
    instance: String,
    memory: Mutex<MemoryService>,
    files: MemoryFiles,
    help: Vec<HelpPage>,
}
pub struct Reply {
    pub status: u16,
    pub content_type: &'static str,
    pub body: Vec<u8>,
}
impl Reply {
    fn json(value: Value) -> Self {
        Self {
            status: 200,
            content_type: "application/json; charset=utf-8",
            body: serde_json::to_vec(&value).unwrap(),
        }
    }
    fn asset(content_type: &'static str, body: impl Into<Vec<u8>>) -> Self {
        Self {
            status: 200,
            content_type,
            body: body.into(),
        }
    }
    fn error(status: u16, code: &str, message: &str) -> Self {
        Self {
            status,
            ..Self::json(json!({"error":{"code":code,"message":message}}))
        }
    }
}
#[derive(Deserialize)]
struct WriteDocument {
    path: String,
    content: String,
    version: Option<String>,
    #[serde(default)]
    create: bool,
}

impl WebApplication {
    pub fn new(layout: Layout, help: Vec<HelpPage>, memory: Option<MemoryService>) -> Result<Self> {
        let memory = match memory {
            Some(memory) => memory,
            None => MemoryService::open(layout.clone())?,
        };
        Ok(Self {
            layout: layout.clone(),
            instance: String::new(),
            files: MemoryFiles::new(&layout.data())?,
            memory: Mutex::new(memory),
            help,
        })
    }
    pub fn handle(&self, method: &str, url: &str, body: &[u8]) -> Reply {
        let (path, raw_query) = url.split_once('?').unwrap_or((url, ""));
        if path == "/api/command" {
            if method != "POST" {
                return Reply::error(405, "method_not_allowed", "지원하지 않는 요청");
            }
            let result = (|| -> Result<Value> {
                let call: Call = serde_json::from_slice(body)?;
                anyhow::ensure!(
                    call.instance == self.instance,
                    "프로그램 연결 정보가 다릅니다. ctm web 실행 상태를 확인하세요"
                );
                match call.request {
                    AppRequest::Query { query, scope } => self
                        .memory
                        .lock()
                        .unwrap_or_else(|e| e.into_inner())
                        .execute(&query, &scope),
                    AppRequest::Refresh => Ok(json!(
                        self.memory
                            .lock()
                            .unwrap_or_else(|e| e.into_inner())
                            .refresh()?
                    )),
                    AppRequest::Status => Ok(json!(
                        self.memory
                            .lock()
                            .unwrap_or_else(|e| e.into_inner())
                            .status()
                    )),
                    AppRequest::Info => Ok(crate::system::info(&self.layout)),
                    AppRequest::Setup => {
                        crate::system::setup(&self.layout, std::path::Path::new(""))
                    }
                }
            })();
            return Reply::json(match result {
                Ok(value) => json!({"result":value}),
                Err(error) => json!({"error":format!("{error:#}")}),
            });
        }
        if method == "GET" {
            match path {
                "/" => {
                    return Reply::asset(
                        "text/html; charset=utf-8",
                        include_bytes!("../web/index.html").as_slice(),
                    );
                }
                "/viewer/app.js" => {
                    return Reply::asset(
                        "text/javascript; charset=utf-8",
                        include_bytes!("../web/app.js").as_slice(),
                    );
                }
                "/viewer/theme.js" => {
                    return Reply::asset(
                        "text/javascript; charset=utf-8",
                        include_bytes!("../web/theme.js").as_slice(),
                    );
                }
                "/viewer/app.css" => {
                    return Reply::asset(
                        "text/css; charset=utf-8",
                        include_bytes!("../web/app.css").as_slice(),
                    );
                }
                "/favicon.ico" => {
                    return Reply {
                        status: 204,
                        content_type: "image/x-icon",
                        body: vec![],
                    };
                }
                _ => (),
            }
        }
        let Some(operation) = path.strip_prefix("/api/viewer/") else {
            return Reply::error(404, "not_found", "대상 없음");
        };
        let params: HashMap<String, String> = form_urlencoded::parse(raw_query.as_bytes())
            .into_owned()
            .collect();
        match self.api(method, operation, &params, body) {
            Ok(reply) => reply,
            Err(error) => {
                let (status, code, label) = match error.downcast_ref::<FileError>() {
                    Some(FileError::InvalidPath) => (400, "invalid_path", "경로 오류"),
                    Some(FileError::NotFound) => (404, "not_found", "문서 없음"),
                    Some(FileError::Exists) => (409, "already_exists", "이름 중복"),
                    Some(FileError::Conflict) => (409, "conflict", "변경 충돌"),
                    None if matches!(operation, "read" | "resolve") => {
                        (404, "not_found", "문서 없음")
                    }
                    None if operation == "write" => (400, "write_failed", "저장 실패"),
                    None if operation == "search" => (400, "search_failed", "검색 실패"),
                    _ => (400, "request_failed", "요청 실패"),
                };
                eprintln!("ctm web {operation}: {error:#}");
                Reply::error(status, code, label)
            }
        }
    }
    fn api(
        &self,
        method: &str,
        operation: &str,
        params: &HashMap<String, String>,
        body: &[u8],
    ) -> Result<Reply> {
        let param = |name: &str| params.get(name).map(String::as_str).unwrap_or_default();
        if method == "POST" && operation == "write" {
            let document: WriteDocument = serde_json::from_slice(body)?;
            let result = self
                .memory
                .lock()
                .unwrap_or_else(|e| e.into_inner())
                .write_document(
                    &document.path,
                    &document.content,
                    document.version.as_deref(),
                    document.create,
                )?;
            return Ok(Reply::json(result));
        }
        if method == "POST" && operation == "refresh" {
            return Ok(Reply::json(json!(
                self.memory
                    .lock()
                    .unwrap_or_else(|e| e.into_inner())
                    .refresh()?
            )));
        }
        if method != "GET" {
            return Ok(Reply::error(
                405,
                "method_not_allowed",
                "지원하지 않는 요청",
            ));
        }
        match operation {
            "list" => {
                let items = self.files.list(param("path"))?;
                let offset = param("cursor").parse::<usize>().unwrap_or(0);
                let limit = param("limit").parse::<usize>().unwrap_or(40).clamp(1, 100);
                let end = offset.saturating_add(limit).min(items.len());
                let next = (end < items.len()).then_some(end);
                Ok(Reply::json(
                    json!({"items":items.into_iter().skip(offset).take(limit).collect::<Vec<_>>(),"next_cursor":next}),
                ))
            }
            "read" | "resolve" | "links" | "backlinks" => {
                let target = Target {
                    target: param("path").into(),
                    from: params.get("from").cloned(),
                };
                let query = match operation {
                    "read" => Query::Read(target),
                    "resolve" => Query::Resolve(target),
                    "links" => Query::Links(target),
                    _ => Query::Backlinks(target),
                };
                Ok(Reply::json(
                    self.memory
                        .lock()
                        .unwrap_or_else(|e| e.into_inner())
                        .execute(&query, &"all".parse().unwrap())?,
                ))
            }
            "search" => {
                let directory = param("path").trim_end_matches('/');
                if !directory.is_empty() {
                    self.files.list(directory)?;
                }
                let offset = param("cursor").parse::<usize>().unwrap_or(0).min(1000);
                let limit = param("limit").parse::<usize>().unwrap_or(20).clamp(1, 100);
                let query = Query::Search {
                    query: param("query").into(),
                    content: true,
                    limit: (offset + limit + 1).min(1000),
                    all_terms: false,
                    path_prefix: (!directory.is_empty()).then(|| format!("{directory}/")),
                };
                let mut value = self
                    .memory
                    .lock()
                    .unwrap_or_else(|e| e.into_inner())
                    .execute(&query, &"all".parse().unwrap())?;
                let hits = value.as_array_mut().context("검색 결과 없음")?;
                let more = hits.len() > offset + limit;
                let items:Vec<_>=hits.iter().skip(offset).take(limit).map(|hit|json!({"path":hit["path"],"type":"file","title":hit["title"],"snippet":hit["content"],"line":hit["line"],"score":hit["score"]})).collect();
                Ok(Reply::json(
                    json!({"items":items,"next_cursor":more.then_some(offset+limit)}),
                ))
            }
            "guide" => {
                if param("topic").is_empty() {
                    return Ok(Reply::json(
                        json!({"topics":[{"topic":"usage","title":"사용법"},{"topic":"setup","title":"워크스페이스 설정"},{"topic":"links","title":"문서 연결"}]}),
                    ));
                }
                let mut result = self
                    .memory
                    .lock()
                    .unwrap_or_else(|e| e.into_inner())
                    .guide(param("topic"))?;
                result["title"] = json!(match param("topic") {
                    "usage" => "사용법",
                    "setup" => "워크스페이스 설정",
                    "links" => "문서 연결",
                    _ => "가이드",
                });
                Ok(Reply::json(result))
            }
            "help" => {
                if param("command").is_empty() {
                    Ok(Reply::json(
                        json!({"commands":self.help.iter().map(|page|&page.command).collect::<Vec<_>>()}),
                    ))
                } else {
                    Ok(self
                        .help
                        .iter()
                        .find(|page| page.command == param("command"))
                        .map(|page| Reply::json(json!(page)))
                        .unwrap_or_else(|| Reply::error(404, "not_found", "명령어 없음")))
                }
            }
            "info" => Ok(Reply::json(json!(
                self.memory
                    .lock()
                    .unwrap_or_else(|e| e.into_inner())
                    .status()
            ))),
            "asset" => {
                let content = self.files.asset(param("path"))?;
                let kind = match param("path")
                    .rsplit('.')
                    .next()
                    .unwrap_or_default()
                    .to_lowercase()
                    .as_str()
                {
                    "png" => "image/png",
                    "jpg" | "jpeg" => "image/jpeg",
                    "gif" => "image/gif",
                    "svg" => "image/svg+xml",
                    "webp" => "image/webp",
                    "pdf" => "application/pdf",
                    _ => "application/octet-stream",
                };
                Ok(Reply::asset(kind, content))
            }
            _ => Ok(Reply::error(404, "not_found", "대상 없음")),
        }
    }
}

pub fn serve(
    layout: Layout,
    host: IpAddr,
    port: u16,
    help: Vec<HelpPage>,
    memory: Option<MemoryService>,
) -> Result<()> {
    let registration = Registration::acquire()?;
    let server =
        Arc::new(Server::http(SocketAddr::new(host, port)).map_err(|e| anyhow::anyhow!("{e}"))?);
    let mut application = WebApplication::new(layout, help, memory)?;
    application.instance = registration.instance.clone();
    registration.publish(server.server_addr().to_ip().context("수신 주소 없음")?)?;
    let application = Arc::new(application);
    println!("http://{}", server.server_addr());
    for _ in 0..3 {
        let server = Arc::clone(&server);
        let application = Arc::clone(&application);
        std::thread::spawn(move || {
            for request in server.incoming_requests() {
                respond(request, &application);
            }
        });
    }
    for request in server.incoming_requests() {
        respond(request, &application);
    }
    Ok(())
}
fn respond(mut request: tiny_http::Request, application: &WebApplication) {
    let mut body = Vec::new();
    let read = request
        .as_reader()
        .take(16 * 1024 * 1024 + 1)
        .read_to_end(&mut body);
    let reply = if read.is_err() {
        Reply::error(400, "invalid_body", "요청 오류")
    } else if body.len() > 16 * 1024 * 1024 {
        Reply::error(413, "too_large", "파일 크기 초과")
    } else {
        application.handle(request.method().as_str(), request.url(), &body)
    };
    let response = Response::from_data(reply.body)
        .with_status_code(StatusCode(reply.status))
        .with_header(Header::from_bytes("Content-Type", reply.content_type).unwrap())
        .with_header(Header::from_bytes("Cache-Control", "no-cache").unwrap());
    let _ = request.respond(response);
}
