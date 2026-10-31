use crate::{
    catalog::{Catalog, Diagnostic, Document, LinkKind},
    config::{Layout, Scope},
    engine::Engine,
    resolve::{self, Resolution},
    search::{self, Tokenizer},
    system,
};
use anyhow::{Context, Result, bail};
use clap::{Args, Parser, Subcommand};
use serde_json::{Value, json};
use std::{collections::HashSet, path::PathBuf};

#[derive(Parser)]
#[command(
    name = "ctm",
    version,
    about = "워크스페이스 기억을 검색하고 연결된 문서를 읽습니다"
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
    pub command: Command,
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
    Tokens { text: String },
    #[command(name = "__prepare", hide = true)]
    Prepare,
}

pub fn run() -> Result<()> {
    let cli = Cli::parse();
    let cwd = std::env::current_dir()?;
    let layout = Layout::discover(cli.home.clone(), cli.scope.clone(), &cwd)?;
    system::ensure_documents(&layout)?;
    // This entry point runs before DuckDB or Kiwi can start worker threads.
    if std::env::var_os("KIWI_RS_CACHE_DIR").is_none() {
        unsafe {
            std::env::set_var("KIWI_RS_CACHE_DIR", layout.system().join("kiwi"));
        }
    }
    let result = execute(&cli, &layout, &cwd);
    match result {
        Ok(output) => {
            print_output(&output, cli.json)?;
            Ok(())
        }
        Err(error) => {
            if cli.json {
                println!(
                    "{}",
                    serde_json::to_string_pretty(&json!({"error":format!("{error:#}")}))?
                );
            }
            Err(error)
        }
    }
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

fn execute(cli: &Cli, layout: &Layout, cwd: &std::path::Path) -> Result<Output> {
    match &cli.command {
        Command::Info => return Ok(Output::Json(system::info(layout))),
        Command::Guide { topic } if topic == "setup" => {
            return Ok(Output::Setup(system::setup(layout, cwd)?));
        }
        Command::Guide { topic } => return Ok(Output::Text(system::guide(layout, topic)?)),
        Command::Setup => return Ok(Output::Setup(system::setup(layout, cwd)?)),
        Command::Tokens { text } => {
            return Ok(Output::Json(
                json!({"tokens":Tokenizer::new().tokenize(text)?}),
            ));
        }
        Command::Prepare => {
            let engine = Engine::open(layout)?;
            engine.load("fts", false)?;
            Tokenizer::new().prepare()?;
            return Ok(Output::Text(String::new()));
        }
        _ => (),
    }
    let engine = Engine::open(layout)?;
    let catalog = Catalog::load(layout, &engine)?;
    let selected = catalog.selected(layout);
    match &cli.command {
        Command::Search {
            query,
            content,
            limit,
            all_terms,
        } => {
            let hits = search::search(
                &engine,
                &selected,
                &mut Tokenizer::new(),
                query,
                *limit as usize,
                *content,
                *all_terms,
            )?;
            Ok(Output::Search(json!(hits)))
        }
        Command::List => Ok(Output::Documents(json!(selected))),
        Command::Check => {
            let paths: HashSet<_> = selected.iter().map(|d| d.path.as_str()).collect();
            let mut diagnostics: Vec<_> = catalog
                .diagnostics
                .iter()
                .filter(|d| paths.contains(d.path.as_str()))
                .cloned()
                .collect();
            diagnostics.extend(catalog.duplicate_aliases(&selected));
            for link in catalog
                .links
                .iter()
                .filter(|l| paths.contains(l.source.as_str()))
            {
                let from = catalog.document(&link.source);
                let resolution = resolve::resolve(
                    &catalog,
                    layout,
                    &link.target,
                    from,
                    link.kind,
                    link.fragment.as_deref(),
                );
                if !matches!(
                    resolution.status.as_str(),
                    "resolved" | "external" | "attachment"
                ) {
                    diagnostics.push(Diagnostic {
                        kind: resolution.status.clone(),
                        path: link.source.clone(),
                        line: link.line,
                        message: format!(
                            "연결할 수 없는 대상: {}{}",
                            link.target,
                            link.fragment
                                .as_ref()
                                .map(|f| format!("#{f}"))
                                .unwrap_or_default()
                        ),
                        candidates: resolution.candidates,
                    });
                }
            }
            diagnostics.sort_by(|a, b| (&a.path, a.line, &a.kind).cmp(&(&b.path, b.line, &b.kind)));
            Ok(Output::Json(
                json!({"ok":diagnostics.is_empty(),"documents":selected.len(),"diagnostics":diagnostics}),
            ))
        }
        Command::Read(args)
        | Command::Meta(args)
        | Command::Resolve(args)
        | Command::Links(args)
        | Command::Backlinks(args) => {
            let from = source_document(&catalog, layout, args.from.as_deref())?;
            let resolution =
                resolve::resolve(&catalog, layout, &args.target, from, LinkKind::Wiki, None);
            if matches!(cli.command, Command::Resolve(_)) {
                return Ok(Output::Json(json!(resolution)));
            }
            require_resolved(&resolution)?;
            let doc = catalog
                .document(resolution.path.as_deref().unwrap())
                .context("문서가 없습니다")?;
            match &cli.command {
                Command::Read(_) => {
                    let start = resolution.line.unwrap_or(1);
                    let end = resolution.end_line.unwrap_or(doc.source.lines().count());
                    let text = if resolution.fragment.as_ref().is_some_and(|f| !f.is_empty()) {
                        doc.source
                            .lines()
                            .skip(start - 1)
                            .take(end.saturating_sub(start) + 1)
                            .collect::<Vec<_>>()
                            .join("\n")
                    } else {
                        doc.source.clone()
                    };
                    Ok(Output::Read(
                        json!({"path":doc.path,"absolute_path":doc.absolute_path,"title":doc.title,"space":doc.space,"workspace":doc.workspace,"line":start,"end_line":end,"content":text}),
                    ))
                }
                Command::Meta(_) => Ok(Output::Json(
                    json!({"path":doc.path,"absolute_path":doc.absolute_path,"space":doc.space,"workspace":doc.workspace,"metadata":doc.metadata}),
                )),
                Command::Links(_) | Command::Backlinks(_) => {
                    let paths: HashSet<_> = selected.iter().map(|d| d.path.as_str()).collect();
                    let mut edges = Vec::new();
                    for link in &catalog.links {
                        if matches!(cli.command, Command::Links(_)) && link.source != doc.path {
                            continue;
                        }
                        if matches!(cli.command, Command::Backlinks(_))
                            && !paths.contains(link.source.as_str())
                        {
                            continue;
                        }
                        let result = resolve::resolve(
                            &catalog,
                            layout,
                            &link.target,
                            catalog.document(&link.source),
                            link.kind,
                            link.fragment.as_deref(),
                        );
                        if matches!(cli.command, Command::Backlinks(_))
                            && result.path.as_deref() != Some(doc.path.as_str())
                        {
                            continue;
                        }
                        edges.push(json!({"source":link.source,"source_absolute_path":catalog.document(&link.source).map(|d|&d.absolute_path),"target":link.target,"label":link.label,"fragment":link.fragment,"line":link.line,"kind":link.kind,"context":link.context,"resolution":result}));
                    }
                    Ok(Output::Links(json!(edges)))
                }
                _ => unreachable!(),
            }
        }
        _ => unreachable!(),
    }
}

fn source_document<'a>(
    catalog: &'a Catalog,
    layout: &Layout,
    argument: Option<&str>,
) -> Result<Option<&'a Document>> {
    argument
        .map(|argument| {
            let absolute = std::path::Path::new(argument);
            let argument = if absolute.is_absolute() {
                absolute
                    .strip_prefix(layout.data())
                    .map(crate::config::slash)
                    .context("출발 문서는 ctm 데이터 영역 안에 있어야 합니다")?
            } else {
                argument.to_owned()
            };
            let result = resolve::resolve(catalog, layout, &argument, None, LinkKind::Wiki, None);
            require_resolved(&result)?;
            catalog
                .document(result.path.as_deref().unwrap())
                .context("출발 문서가 없습니다")
        })
        .transpose()
}

fn require_resolved(result: &Resolution) -> Result<()> {
    if result.resolved() {
        return Ok(());
    }
    if result.status == "ambiguous" {
        bail!(
            "문서 이름이 모호합니다: {}\n후보: {}",
            result.target,
            result.candidates.join(", ")
        );
    }
    bail!(
        "문서를 읽을 수 없습니다: {} ({})",
        result.target,
        result.status
    )
}

fn print_output(output: &Output, json_output: bool) -> Result<()> {
    let value = match output {
        Output::Json(v)
        | Output::Setup(v)
        | Output::Read(v)
        | Output::Search(v)
        | Output::Links(v)
        | Output::Documents(v) => v.clone(),
        Output::Text(text) => json!({"content":text}),
    };
    if json_output {
        println!("{}", serde_json::to_string_pretty(&value)?);
        return Ok(());
    }
    match output {
        Output::Text(text) => println!("{text}"),
        Output::Read(value) => print!("{}", value["content"].as_str().unwrap_or_default()),
        Output::Setup(value) => println!("{}", value["instructions"].as_str().unwrap_or_default()),
        Output::Search(value) => {
            for hit in value.as_array().unwrap() {
                println!(
                    "{}  {}",
                    hit["path"].as_str().unwrap_or_default(),
                    hit["title"].as_str().unwrap_or_default()
                );
                if let Some(content) = hit["content"].as_str() {
                    println!(
                        "{}:{}\n{content}\n",
                        hit["path"].as_str().unwrap_or_default(),
                        hit["line"]
                    );
                }
            }
        }
        Output::Links(value) => {
            for edge in value.as_array().unwrap() {
                let target = edge["resolution"]["path"]
                    .as_str()
                    .or(edge["target"].as_str())
                    .unwrap_or_default();
                println!(
                    "{}:{} → {} [{}]\n{}\n",
                    edge["source"].as_str().unwrap_or_default(),
                    edge["line"],
                    target,
                    edge["resolution"]["status"].as_str().unwrap_or_default(),
                    edge["context"].as_str().unwrap_or_default()
                );
            }
        }
        Output::Documents(value) => {
            for doc in value.as_array().unwrap() {
                println!(
                    "{}  {}",
                    doc["path"].as_str().unwrap_or_default(),
                    doc["title"].as_str().unwrap_or_default()
                );
            }
        }
        Output::Json(value) => println!("{}", serde_json::to_string_pretty(value)?),
    }
    Ok(())
}
