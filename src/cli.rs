use crate::{
    config::{Layout, Scope},
    query::{Query, Target as QueryTarget},
    service::{self, MemoryService},
    system,
};
use anyhow::{Context, Result};
use clap::{Args, CommandFactory, Parser, Subcommand, error::ErrorKind};
use serde_json::{Value, json};
use std::{
    io::{self, BufRead, IsTerminal, Write},
    path::{Path, PathBuf},
};

#[derive(Parser)]
#[command(
    name = "ctm",
    version,
    about = "워크스페이스 기억을 검색하고 연결된 문서를 읽습니다",
    after_help = "ctm을 명령 없이 실행하면 같은 세션에서 명령을 계속 입력할 수 있습니다."
)]
pub struct Cli {
    #[arg(long, global = true, help = "ctm 홈 디렉터리")]
    pub home: Option<PathBuf>,
    #[arg(
        long,
        global = true,
        value_name = "SCOPE",
        help = "조회 범위: 워크스페이스 이름, shared, all 또는 쉼표로 연결한 범위"
    )]
    pub scope: Option<Scope>,
    #[arg(long, global = true, help = "구조화된 JSON 결과 출력")]
    pub json: bool,
    #[command(subcommand)]
    pub command: Option<Command>,
}

#[derive(Args)]
pub struct Target {
    #[arg(help = "문서 이름, 경로 또는 섹션")]
    pub target: String,
    #[arg(long, help = "경로와 이름을 해석할 출발 문서")]
    pub from: Option<String>,
}

#[derive(Subcommand)]
pub enum Command {
    #[command(about = "워크스페이스 기억 설정 안내")]
    Setup,
    #[command(about = "ctm 위치와 현재 워크스페이스 확인")]
    Info,
    #[command(about = "사용 안내 읽기")]
    Guide {
        #[arg(default_value="usage",value_parser=["usage","setup","links"],help="읽을 안내")]
        topic: String,
    },
    #[command(about = "문서 또는 섹션 읽기")]
    Read(Target),
    #[command(about = "문서가 연결한 대상과 문맥 조회")]
    Links(Target),
    #[command(about = "문서를 연결한 다른 문서와 문맥 조회")]
    Backlinks(Target),
    #[command(about = "문서 속성 조회")]
    Meta(Target),
    #[command(about = "문서 이름이 가리키는 실제 대상 확인")]
    Resolve(Target),
    #[command(about = "관련 문서 검색")]
    Search {
        #[arg(help = "찾을 내용")]
        query: String,
        #[arg(long, help = "해당 원문과 주변 문맥 포함")]
        content: bool,
        #[arg(long,default_value_t=10,value_parser=clap::value_parser!(u32).range(1..=1000),help="최대 결과 수")]
        limit: u32,
        #[arg(long, help = "입력한 모든 검색어를 포함하는 결과")]
        all_terms: bool,
    },
    #[command(about = "문서 속성과 연결 문제 확인")]
    Check,
    #[command(about = "선택한 범위의 문서 목록 조회")]
    List,
    #[command(hide = true)]
    Status,
    #[command(about = "현재 기억 파일을 다시 읽기")]
    Refresh,
    #[command(about = "세션 종료", alias = "quit")]
    Exit,
    #[command(hide = true)]
    Tokens { text: String },
    #[command(name = "__prepare", hide = true)]
    Prepare,
}

pub fn run() -> Result<()> {
    let cli = Cli::parse();
    let cwd = std::env::current_dir()?;
    let layout = Layout::discover(cli.home.clone(), cli.scope.clone(), &cwd)?;
    system::ensure_documents(&layout)?;
    let result = if let Some(command) = &cli.command {
        let mut memory = None;
        execute(command, &layout, &cwd, &mut memory)
            .and_then(|output| print_output(&mut io::stdout().lock(), &output, cli.json, false))
    } else {
        session(&layout, &cwd, cli.json)
    };
    if let Err(error) = &result
        && cli.json
    {
        writeln!(
            io::stdout().lock(),
            "{}",
            json!({"error":format!("{error:#}")})
        )?;
    }
    result
}

enum Output {
    Json(Value),
    Text(String),
    Setup(Value),
    Read(Value),
    Search(Value),
    Links(Value),
    Documents(Value),
}

fn execute(
    command: &Command,
    layout: &Layout,
    cwd: &Path,
    memory: &mut Option<MemoryService>,
) -> Result<Output> {
    match command {
        Command::Info => return Ok(Output::Json(system::info(layout))),
        Command::Guide { topic } if topic == "setup" => {
            return Ok(Output::Setup(system::setup(layout, cwd)?));
        }
        Command::Guide { topic } => return Ok(Output::Text(system::guide(layout, topic)?)),
        Command::Setup => return Ok(Output::Setup(system::setup(layout, cwd)?)),
        Command::Prepare => {
            if memory.is_none() {
                service::prepare(layout)?;
            }
            return Ok(Output::Text(String::new()));
        }
        Command::Exit => return Ok(Output::Text(String::new())),
        _ => (),
    }
    if memory.is_none() {
        *memory = Some(MemoryService::open(layout.clone())?);
    }
    let memory = memory.as_mut().unwrap();
    match command {
        Command::Status => Ok(Output::Json(json!(memory.status()))),
        Command::Refresh => Ok(Output::Json(json!(memory.refresh()?))),
        _ => {
            let query = command.query().context("실행할 명령이 없습니다")?;
            let value = memory.execute(&query, &layout.scope)?;
            Ok(match query {
                Query::Read(_) => Output::Read(value),
                Query::Search { .. } => Output::Search(value),
                Query::Links(_) | Query::Backlinks(_) => Output::Links(value),
                Query::List => Output::Documents(value),
                _ => Output::Json(value),
            })
        }
    }
}

impl Command {
    fn query(&self) -> Option<Query> {
        fn target(args: &Target) -> QueryTarget {
            QueryTarget {
                target: args.target.clone(),
                from: args.from.clone(),
            }
        }
        Some(match self {
            Self::Read(args) => Query::Read(target(args)),
            Self::Meta(args) => Query::Meta(target(args)),
            Self::Resolve(args) => Query::Resolve(target(args)),
            Self::Links(args) => Query::Links(target(args)),
            Self::Backlinks(args) => Query::Backlinks(target(args)),
            Self::Search {
                query,
                content,
                limit,
                all_terms,
            } => Query::Search {
                query: query.clone(),
                content: *content,
                limit: *limit as usize,
                all_terms: *all_terms,
            },
            Self::Check => Query::Check,
            Self::List => Query::List,
            Self::Tokens { text } => Query::Tokens { text: text.clone() },
            _ => return None,
        })
    }
}

fn session(layout: &Layout, cwd: &Path, json_output: bool) -> Result<()> {
    let mut memory = Some(MemoryService::open(layout.clone())?);
    let stdin = io::stdin();
    let mut input = stdin.lock();
    let mut output = io::stdout().lock();
    let mut errors = io::stderr().lock();
    let terminal = stdin.is_terminal() && !json_output;
    if json_output {
        writeln!(
            output,
            "{}",
            json!({"event":"ready","status":memory.as_mut().unwrap().status()})
        )?;
        output.flush()?;
    } else if terminal {
        writeln!(
            errors,
            "CTM 세션입니다. help로 명령을 확인하고 exit로 종료하세요."
        )?;
    }
    let mut line = String::new();
    loop {
        if terminal {
            write!(errors, "ctm> ")?;
            errors.flush()?;
        }
        line.clear();
        if input.read_line(&mut line)? == 0 {
            break;
        }
        if line.trim().is_empty() || line.trim_start().starts_with('#') {
            continue;
        }
        let mut words = match shlex::split(&line) {
            Some(words) => words,
            None => {
                print_error(
                    &mut output,
                    &mut errors,
                    "따옴표 또는 이스케이프를 완성하세요",
                    json_output,
                )?;
                continue;
            }
        };
        // The same commands shown by setup and guides can be pasted into a session.
        if words.first().is_some_and(|word| word == "ctm") {
            words.remove(0);
        }
        let parsed = match Cli::try_parse_from(std::iter::once("ctm".to_owned()).chain(words)) {
            Ok(parsed) => parsed,
            Err(error)
                if matches!(
                    error.kind(),
                    ErrorKind::DisplayHelp | ErrorKind::DisplayVersion
                ) =>
            {
                print_output(
                    &mut output,
                    &Output::Text(error.to_string()),
                    json_output,
                    true,
                )?;
                output.flush()?;
                continue;
            }
            Err(error) => {
                print_error(&mut output, &mut errors, &error.to_string(), json_output)?;
                continue;
            }
        };
        let structured = json_output || parsed.json;
        if parsed.home.is_some() {
            print_error(
                &mut output,
                &mut errors,
                "--home은 세션을 시작할 때 지정하세요",
                structured,
            )?;
            continue;
        }
        let Some(command) = parsed.command else {
            print_output(
                &mut output,
                &Output::Text(Cli::command().render_help().to_string()),
                structured,
                true,
            )?;
            output.flush()?;
            continue;
        };
        if matches!(command, Command::Exit) {
            break;
        }
        let mut selected = layout.clone();
        if let Some(scope) = parsed.scope {
            selected.workspace = if scope.workspaces.len() == 1 {
                scope.workspaces.first().cloned()
            } else {
                None
            };
            selected.scope = scope;
        }
        match execute(&command, &selected, cwd, &mut memory) {
            Ok(result) => {
                print_output(&mut output, &result, structured, true)?;
                if !structured && matches!(result, Output::Read(_)) {
                    writeln!(output)?;
                }
                output.flush()?;
            }
            Err(error) => print_error(&mut output, &mut errors, &format!("{error:#}"), structured)?,
        }
    }
    Ok(())
}

fn print_error(
    output: &mut impl Write,
    errors: &mut impl Write,
    error: &str,
    json_output: bool,
) -> Result<()> {
    if json_output {
        writeln!(output, "{}", json!({"error":error}))?;
        output.flush()?;
    } else {
        writeln!(errors, "{error}")?;
        errors.flush()?;
    }
    Ok(())
}

fn print_output(
    output: &mut impl Write,
    result: &Output,
    json_output: bool,
    compact: bool,
) -> Result<()> {
    let value = match result {
        Output::Json(v)
        | Output::Setup(v)
        | Output::Read(v)
        | Output::Search(v)
        | Output::Links(v)
        | Output::Documents(v) => v.clone(),
        Output::Text(text) => json!({"content":text}),
    };
    if json_output {
        if compact {
            writeln!(output, "{}", serde_json::to_string(&value)?)?;
        } else {
            writeln!(output, "{}", serde_json::to_string_pretty(&value)?)?;
        }
        return Ok(());
    }
    match result {
        Output::Text(text) => writeln!(output, "{text}")?,
        Output::Read(value) => write!(output, "{}", value["content"].as_str().unwrap_or_default())?,
        Output::Setup(value) => writeln!(
            output,
            "{}",
            value["instructions"].as_str().unwrap_or_default()
        )?,
        Output::Search(value) => {
            for hit in value.as_array().unwrap() {
                writeln!(
                    output,
                    "{}  {}",
                    hit["path"].as_str().unwrap_or_default(),
                    hit["title"].as_str().unwrap_or_default()
                )?;
                if let Some(content) = hit["content"].as_str() {
                    writeln!(
                        output,
                        "{}:{}\n{content}\n",
                        hit["path"].as_str().unwrap_or_default(),
                        hit["line"]
                    )?;
                }
            }
        }
        Output::Links(value) => {
            for edge in value.as_array().unwrap() {
                let target = edge["resolution"]["path"]
                    .as_str()
                    .or(edge["target"].as_str())
                    .unwrap_or_default();
                writeln!(
                    output,
                    "{}:{} → {} [{}]\n{}\n",
                    edge["source"].as_str().unwrap_or_default(),
                    edge["line"],
                    target,
                    edge["resolution"]["status"].as_str().unwrap_or_default(),
                    edge["context"].as_str().unwrap_or_default()
                )?;
            }
        }
        Output::Documents(value) => {
            for doc in value.as_array().unwrap() {
                writeln!(
                    output,
                    "{}  {}",
                    doc["path"].as_str().unwrap_or_default(),
                    doc["title"].as_str().unwrap_or_default()
                )?;
            }
        }
        Output::Json(value) => writeln!(output, "{}", serde_json::to_string_pretty(value)?)?,
    }
    Ok(())
}
