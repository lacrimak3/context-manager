use crate::{
    config::{Layout, Scope},
    connection::{self, AppRequest},
    query::{Query, Target as QueryTarget},
    system,
};
use anyhow::{Context, Result};
use clap::{Args, CommandFactory, Parser, Subcommand};
use serde_json::{Value, json};
use std::{
    io::{self, Write},
    path::PathBuf,
};

#[derive(Parser)]
#[command(
    name = "ctm",
    version,
    subcommand_required = true,
    arg_required_else_help = false,
    about = "워크스페이스 기억을 검색하고 연결된 문서를 읽습니다"
)]
pub struct Cli {
    #[command(subcommand)]
    pub command: Command,
}

#[derive(Args)]
pub struct OutputOptions {
    #[arg(long, help = "JSON 결과 출력")]
    pub json: bool,
}

#[derive(Args)]
pub struct QueryOptions {
    #[arg(
        long,
        value_name = "SCOPE",
        help = "조회 범위: 워크스페이스 이름, shared, all 또는 쉼표로 연결한 범위"
    )]
    pub scope: Option<Scope>,
    #[command(flatten)]
    pub output: OutputOptions,
}

#[derive(Args)]
pub struct DocumentArgs {
    #[arg(value_name = "DOCUMENT", help = "문서 이름 또는 경로")]
    pub target: String,
    #[arg(long, value_name = "DOCUMENT", help = "경로와 이름을 해석할 기준 문서")]
    pub from: Option<String>,
    #[command(flatten)]
    pub options: QueryOptions,
}

#[derive(Args)]
pub struct SectionArgs {
    #[arg(value_name = "DOCUMENT", help = "문서 이름, 경로 또는 섹션")]
    pub target: String,
    #[arg(long, value_name = "DOCUMENT", help = "경로와 이름을 해석할 기준 문서")]
    pub from: Option<String>,
    #[command(flatten)]
    pub options: QueryOptions,
}

#[derive(Args)]
pub struct GuideArgs {
    #[arg(default_value="usage",value_parser=["usage","setup","links"],help="읽을 안내")]
    pub topic: String,
    #[command(flatten)]
    pub output: OutputOptions,
}

#[derive(Args)]
pub struct SearchArgs {
    #[arg(help = "찾을 내용")]
    pub query: String,
    #[arg(long, help = "검색 결과의 본문과 주변 문맥 포함")]
    pub content: bool,
    #[arg(long,default_value_t=10,value_parser=clap::value_parser!(u32).range(1..=1000),help="최대 결과 수")]
    pub limit: u32,
    #[arg(long, help = "입력한 모든 검색어를 포함하는 결과")]
    pub all_terms: bool,
    #[command(flatten)]
    pub options: QueryOptions,
}

#[derive(Subcommand)]
pub enum Command {
    #[command(about = "웹 실행")]
    Web {
        #[arg(long, help = "기억 홈")]
        home: Option<PathBuf>,
        #[arg(long, default_value = "127.0.0.1", help = "수신 주소")]
        host: std::net::IpAddr,
        #[arg(long, default_value_t = 7420, help = "포트")]
        port: u16,
    },
    #[command(about = "워크스페이스 기억 설정 안내")]
    Setup(OutputOptions),
    #[command(about = "기억 홈과 폴더 위치 확인")]
    Info(OutputOptions),
    #[command(about = "사용 안내 읽기")]
    Guide(GuideArgs),
    #[command(about = "문서 또는 섹션 읽기")]
    Read(SectionArgs),
    #[command(about = "문서가 연결한 대상과 문맥 조회")]
    Links(DocumentArgs),
    #[command(about = "문서를 연결한 다른 문서와 문맥 조회")]
    Backlinks(DocumentArgs),
    #[command(about = "문서 이름이 가리키는 실제 대상 확인")]
    Resolve(SectionArgs),
    #[command(about = "관련 문서 검색")]
    Search(SearchArgs),
    #[command(about = "문서 속성과 연결 문제 확인")]
    Check(QueryOptions),
    #[command(about = "선택한 범위의 문서 목록 조회")]
    List(QueryOptions),
    #[command(hide = true)]
    Status(OutputOptions),
    #[command(about = "현재 기억 파일을 다시 읽기")]
    Refresh(OutputOptions),
    #[command(hide = true)]
    Tokens {
        text: String,
        #[command(flatten)]
        output: OutputOptions,
    },
}

pub fn run() -> Result<()> {
    let cli = Cli::parse();
    let structured = cli.command.json();
    let result = match &cli.command {
        Command::Web { home, host, port } => {
            let layout = Layout::discover(
                home.clone(),
                Some(Scope::default()),
                &std::env::current_dir()?,
            )?;
            crate::web::serve(layout, *host, *port, help_pages(), None)
        }
        command => execute(command)
            .and_then(|output| print_output(&mut io::stdout().lock(), &output, structured)),
    };
    if let Err(error) = &result
        && structured
    {
        writeln!(
            io::stdout().lock(),
            "{}",
            json!({"error":format!("{error:#}")})
        )?;
    }
    result
}

pub fn help_pages() -> Vec<crate::web::HelpPage> {
    fn collect(command: &clap::Command, path: &str, pages: &mut Vec<crate::web::HelpPage>) {
        let mut help = command.clone().bin_name(path);
        pages.push(crate::web::HelpPage {
            command: path.to_owned(),
            content: help.render_help().to_string(),
        });
        for child in command
            .get_subcommands()
            .filter(|child| !child.is_hide_set() && child.get_name() != "help")
        {
            collect(child, &format!("{path} {}", child.get_name()), pages);
        }
    }
    let mut command = Cli::command();
    command.build();
    let mut pages = Vec::new();
    collect(&command, "ctm", &mut pages);
    pages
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

fn execute(command: &Command) -> Result<Output> {
    match command {
        Command::Info(_) => {
            return Ok(Output::Json(connection::request(AppRequest::Info)?));
        }
        Command::Setup(_) => {
            return Ok(Output::Setup(connection::request(AppRequest::Setup)?));
        }
        Command::Guide(args) => {
            return Ok(Output::Text(
                match args.topic.as_str() {
                    "usage" => system::GUIDE,
                    "setup" => system::SETUP,
                    "links" => system::LINKS,
                    _ => unreachable!(),
                }
                .to_owned(),
            ));
        }
        Command::Status(_) => return Ok(Output::Json(connection::request(AppRequest::Status)?)),
        Command::Refresh(_) => return Ok(Output::Json(connection::request(AppRequest::Refresh)?)),
        _ => (),
    }
    let query = command.query().context("실행할 명령이 없습니다")?;
    let value = connection::request(AppRequest::Query {
        query: query.clone(),
        scope: command.scope()?,
    })?;
    Ok(match query {
        Query::Read(_) => Output::Read(value),
        Query::Search { .. } => Output::Search(value),
        Query::Links(_) | Query::Backlinks(_) => Output::Links(value),
        Query::List => Output::Documents(value),
        _ => Output::Json(value),
    })
}

impl Command {
    fn json(&self) -> bool {
        match self {
            Self::Web { .. } => false,
            Self::Setup(output)
            | Self::Info(output)
            | Self::Status(output)
            | Self::Refresh(output) => output.json,
            Self::Guide(args) => args.output.json,
            Self::Read(args) | Self::Resolve(args) => args.options.output.json,
            Self::Links(args) | Self::Backlinks(args) => args.options.output.json,
            Self::Search(args) => args.options.output.json,
            Self::List(options) | Self::Check(options) => options.output.json,
            Self::Tokens { output, .. } => output.json,
        }
    }
    fn scope(&self) -> Result<Scope> {
        let options = match self {
            Self::Read(args) | Self::Resolve(args) => &args.options,
            Self::Links(args) | Self::Backlinks(args) => &args.options,
            Self::Search(args) => &args.options,
            Self::Check(options) | Self::List(options) => options,
            _ => return Ok(Scope::default()),
        };
        match &options.scope {
            Some(scope) => Ok(scope.clone()),
            None => std::env::var("CTM_SCOPE")
                .ok()
                .map(|scope| scope.parse().map_err(anyhow::Error::msg))
                .transpose()
                .map(Option::unwrap_or_default),
        }
    }
    fn query(&self) -> Option<Query> {
        fn target(name: &str, from: &Option<String>) -> QueryTarget {
            QueryTarget {
                target: name.to_owned(),
                from: from.clone(),
            }
        }
        Some(match self {
            Self::Read(args) => Query::Read(target(&args.target, &args.from)),
            Self::Resolve(args) => Query::Resolve(target(&args.target, &args.from)),
            Self::Links(args) => Query::Links(target(&args.target, &args.from)),
            Self::Backlinks(args) => Query::Backlinks(target(&args.target, &args.from)),
            Self::Search(args) => Query::Search {
                query: args.query.clone(),
                path_prefix: None,
                content: args.content,
                limit: args.limit as usize,
                all_terms: args.all_terms,
            },
            Self::Check(_) => Query::Check,
            Self::List(_) => Query::List,
            Self::Tokens { text, .. } => Query::Tokens { text: text.clone() },
            _ => return None,
        })
    }
}

fn print_output(output: &mut impl Write, result: &Output, json_output: bool) -> Result<()> {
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
        writeln!(output, "{}", serde_json::to_string_pretty(&value)?)?;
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
