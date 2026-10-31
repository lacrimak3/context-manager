use serde_json::Value;
use std::{
    io::{BufRead, BufReader},
    path::Path,
    process::{Child, Command, Stdio},
};

fn write(home: &Path, path: &str, source: &str) {
    let target = home.join("data").join(path);
    std::fs::create_dir_all(target.parent().unwrap()).unwrap();
    std::fs::write(target, source).unwrap();
}

fn command(home: &Path, args: &[&str]) -> std::process::Output {
    Command::new(env!("CARGO_BIN_EXE_ctm"))
        .args(args)
        .env("CTM_HOME", home)
        .env("CTM_SCOPE", "alpha,shared")
        .output()
        .unwrap()
}

fn run(home: &Path, args: &[&str]) -> Value {
    let mut json_args = args.to_vec();
    json_args.push("--json");
    let result = command(home, &json_args);
    assert!(
        result.status.success(),
        "{args:?}\nstdout: {}\nstderr: {}",
        String::from_utf8_lossy(&result.stdout),
        String::from_utf8_lossy(&result.stderr)
    );
    serde_json::from_slice(&result.stdout)
        .unwrap_or_else(|e| panic!("{args:?}: {e}: {}", String::from_utf8_lossy(&result.stdout)))
}

struct Running {
    child: Child,
    home: std::path::PathBuf,
    ready: Value,
}
impl Running {
    fn open(home: &Path) -> Self {
        Self::open_at(home, &home.join("data"))
    }
    fn open_at(home: &Path, memory: &Path) -> Self {
        let mut child = Command::new(env!("CARGO_BIN_EXE_ctm"))
            .args(["web", "--home"])
            .arg(memory)
            .args(["--port", "0"])
            .env("CTM_HOME", home)
            .env_remove("CTM_SCOPE")
            .stdin(Stdio::null())
            .stdout(Stdio::piped())
            .stderr(Stdio::inherit())
            .spawn()
            .unwrap();
        let mut output = BufReader::new(child.stdout.take().unwrap());
        let mut line = String::new();
        assert!(output.read_line(&mut line).unwrap() > 0);
        assert!(line.starts_with("http://"), "{line}");
        let ready = run(home, &["status"]);
        assert_eq!(ready["pid"], child.id());
        Self {
            child,
            home: home.to_owned(),
            ready,
        }
    }
    fn run(&mut self, args: &[&str]) -> Value {
        run(&self.home, args)
    }
    fn stop(&mut self) {
        let _ = self.child.kill();
        let _ = self.child.wait();
    }
}
impl Drop for Running {
    fn drop(&mut self) {
        self.stop();
    }
}

#[test]
fn workspace_memory_can_be_navigated_and_searched_from_source_files() {
    let fixture = tempfile::tempdir().unwrap();
    let home = fixture.path().join("ctm");
    let mut server = Running::open(&home);
    let setup = run(&home, &["setup"]);
    assert!(home.join("data/shared").is_dir());
    assert!(!home.join("data/workspaces/alpha").exists());
    assert!(setup.get("workspace_id").is_none());
    assert!(setup.get("workspace_path").is_none());
    assert!(
        setup["agent_instructions"]
            .as_str()
            .unwrap()
            .contains("<WORKSPACE_ID>")
    );
    assert!(!setup["instructions"].as_str().unwrap().contains("{{"));
    write(
        &home,
        "shared/preferences.md",
        "---\naliases: [선호]\n---\n# Preferences\n공용 기억을 참고한다.\n",
    );
    write(
        &home,
        "workspaces/alpha/design.md",
        "---\ntitle: Search decisions\naliases: [설계, Architecture]\ntags: [rust, 한국어]\nowner:\n  name: agent\n---\n# Design\n## 검색 규칙\n기억을 검색하고 이전 결정을 확인한다. node.js C++ read_yaml_frontmatter HTTPServer getUserId\n### 예시\n본문 예시\n## 다른 내용\n나머지\n",
    );
    write(
        &home,
        "workspaces/alpha/overview.md",
        "# Overview\n[[설계#검색 규칙|검색 기준]]\n[공용](../../shared/preferences.md)\n[설계 원문][design]\n\n[design]: ./design.md\n\n`[[fake-inline]]`\n\n~~~md\n[[fake-fenced]]\n~~~\n",
    );
    write(
        &home,
        "workspaces/beta/design.md",
        "---\naliases: [설계]\n---\n# Other workspace\nexclusiveBeta zebra\n",
    );
    std::fs::create_dir_all(home.join("system")).unwrap();
    std::fs::write(
        home.join("system/private.md"),
        "# Private\ninternalsentinel\n",
    )
    .unwrap();
    write(&home, "system/private.md", "# Private\ninternalsentinel\n");
    assert_eq!(server.ready["generation"], 1);
    server.run(&["refresh"]);
    assert!(
        server
            .run(&["search", "internalsentinel", "--scope", "all"])
            .as_array()
            .unwrap()
            .is_empty()
    );
    assert_eq!(
        server.run(&["resolve", "system/private.md", "--scope", "all"])["status"],
        "missing"
    );
    assert_eq!(server.run(&["list"]).as_array().unwrap().len(), 3);
    assert_eq!(
        server
            .run(&["list", "--scope", "alpha"])
            .as_array()
            .unwrap()
            .len(),
        2
    );
    assert_eq!(
        server
            .run(&["list", "--scope", "shared"])
            .as_array()
            .unwrap()
            .len(),
        1
    );
    assert_eq!(
        server
            .run(&["list", "--scope", "all"])
            .as_array()
            .unwrap()
            .len(),
        4
    );
    let read = server.run(&["read", "설계#검색 규칙"]);
    assert_eq!(read["path"], "workspaces/alpha/design.md");
    let content = read["content"].as_str().unwrap();
    assert!(content.contains("### 예시"));
    assert!(!content.contains("## 다른 내용"));
    let relative = server.run(&[
        "resolve",
        "./design.md#검색 규칙",
        "--from",
        "workspaces/alpha/overview.md",
    ]);
    assert_eq!(relative["path"], read["path"]);
    assert_eq!(relative["line"], read["line"]);
    let metadata = server.run(&["read", "Architecture"]);
    assert_eq!(
        metadata["metadata"]["tags"],
        serde_json::json!(["rust", "한국어"])
    );
    assert_eq!(metadata["metadata"]["owner"]["name"], "agent");
    let links = server.run(&["links", "overview"]);
    assert_eq!(links.as_array().unwrap().len(), 3);
    assert!(
        links
            .as_array()
            .unwrap()
            .iter()
            .all(|v| v["resolution"]["status"] == "resolved")
    );
    let backlinks = server.run(&["backlinks", "설계"]);
    assert_eq!(backlinks.as_array().unwrap().len(), 2);
    assert_eq!(server.run(&["check"])["ok"], true);
    let english = server.run(&["search", "node.js", "--content"]);
    assert_eq!(english[0]["path"], "workspaces/alpha/design.md");
    assert!(english[0]["content"].as_str().unwrap().contains("node.js"));
    assert!(
        !server
            .run(&["search", "기억을"])
            .as_array()
            .unwrap()
            .is_empty()
    );
    assert_eq!(
        server.run(&["search", "C++"])[0]["path"],
        "workspaces/alpha/design.md"
    );
    assert!(
        server
            .run(&["search", "exclusiveBeta"])
            .as_array()
            .unwrap()
            .is_empty()
    );
    assert_eq!(
        server.run(&["search", "exclusiveBeta", "--scope", "all"])[0]["path"],
        "workspaces/beta/design.md"
    );
    write(&home, "shared/added.md", "# Added\nrebuildsentinel\n");
    server.run(&["refresh"]);
    assert_eq!(
        server.run(&["search", "rebuildsentinel"])[0]["path"],
        "shared/added.md"
    );
    write(
        &home,
        "workspaces/alpha/invalid.md",
        "---\ntags: [broken\n---\n# Invalid metadata\n[[missing-document]]\n",
    );
    server.run(&["refresh"]);
    let check = server.run(&["check"]);
    assert_eq!(check["ok"], false);
    let diagnostics = check["diagnostics"].as_array().unwrap();
    assert!(
        diagnostics
            .iter()
            .any(|d| d["kind"] == "invalid_frontmatter")
    );
    assert!(diagnostics.iter().any(|d| d["kind"] == "missing"));
    assert_eq!(server.run(&["list"]).as_array().unwrap().len(), 5);
    let raw = server.run(&["read", "invalid"]);
    assert!(raw["content"].as_str().unwrap().contains("tags: [broken"));
    assert!(
        server
            .run(&["search", "rebuildsentinel"])
            .as_array()
            .unwrap()
            .len()
            == 1
    );
    let status = server.run(&["status"]);
    let generation = status["generation"].clone();
    for _ in 0..3 {
        assert_eq!(server.run(&["status"])["generation"], generation);
        assert!(
            !server
                .run(&["search", "기억"])
                .as_array()
                .unwrap()
                .is_empty()
        );
    }
    assert_eq!(status["pid"], server.child.id());
    #[cfg(target_os = "linux")]
    assert!(
        std::fs::read_to_string(format!(
            "/proc/{}/task/{}/children",
            server.child.id(),
            server.child.id()
        ))
        .unwrap()
        .trim()
        .is_empty()
    );
    assert!(!command(&home, &["unknown-command"]).status.success());
    assert!(server.run(&["read", "설계", "--scope", "alpha"])["content"].is_string());
    server.stop();
    let disconnected = command(&home, &["search", "기억", "--json"]);
    assert!(!disconnected.status.success());
    assert!(
        String::from_utf8(disconnected.stdout)
            .unwrap()
            .contains("ctm web")
    );
}

#[test]
fn help_and_setup_explain_usage_without_development_internals() {
    let fixture = tempfile::tempdir().unwrap();
    let home = fixture.path();
    let _server = Running::open(home);
    let info = run(home, &["info"]);
    assert!(info.get("system").is_none());
    assert!(info.get("data").is_none());
    assert_eq!(info["home"], home.join("data").to_str().unwrap());
    let help = Command::new(env!("CARGO_BIN_EXE_ctm"))
        .arg("--help")
        .output()
        .unwrap();
    assert!(help.status.success());
    let text = String::from_utf8(help.stdout).unwrap();
    assert!(!text.contains("install"));
    assert!(!text.contains("tokens"));
    assert!(!text.contains("--workspace"));
    for topic in ["usage", "links", "setup"] {
        let output = run(home, &["guide", topic]);
        let content = output
            .get("content")
            .or_else(|| output.get("instructions"))
            .unwrap()
            .as_str()
            .unwrap();
        if matches!(topic, "usage" | "setup") {
            assert!(content.contains("직접 읽고 작성·수정"));
        }
        for internal in [
            "DuckDB",
            "Kiwi",
            "BM25",
            "런타임",
            "ctm install",
            "ctm:start",
            "Agent skills",
            ".ctm.toml",
            "system/",
            "data/",
        ] {
            assert!(!content.contains(internal), "{topic}: {internal}");
        }
    }
}

#[test]
fn guides_and_setup_are_embedded_and_ignore_external_document_files() {
    let fixture = tempfile::tempdir().unwrap();
    let home = fixture.path();
    let guide = run(home, &["guide"]);
    assert!(!home.join("system/guide.md").exists());
    assert!(!home.join("system/setup.md").exists());
    assert!(!home.join("system").exists());
    std::fs::create_dir_all(home.join("system")).unwrap();
    std::fs::write(home.join("system/guide.md"), "unrelated external guide").unwrap();
    std::fs::write(home.join("system/setup.md"), "unrelated external setup").unwrap();
    assert_eq!(run(home, &["guide"]), guide);
    let _server = Running::open(home);
    let setup = run(home, &["setup"]);
    assert_eq!(setup["instructions"], include_str!("../system/setup.md"));
    assert!(
        setup["agent_instructions"]
            .as_str()
            .unwrap()
            .starts_with("## CTM 사용법")
    );
}
#[test]
fn startup_options_are_web_only_and_plain_ctm_is_a_usage_error() {
    let fixture = tempfile::tempdir().unwrap();
    let home = fixture.path().join("private");
    for args in [
        vec![],
        vec!["--host", "0.0.0.0"],
        vec!["read", "note", "--home", "x"],
        vec!["exit"],
        vec!["quit"],
    ] {
        let result = command(&home, &args);
        assert!(!result.status.success(), "{args:?}");
        assert!(
            String::from_utf8(result.stderr).unwrap().contains("Usage:"),
            "{args:?}"
        );
        assert!(!home.exists());
    }
    for page in ctm::cli::help_pages() {
        assert!(!page.content.contains("세션"));
        assert!(!page.content.contains("ctm>"));
        if page.command == "ctm web" {
            for flag in ["--home", "--host", "--port"] {
                assert!(page.content.contains(flag));
            }
            assert!(page.content.contains("127.0.0.1"));
            assert!(page.content.contains("7420"));
        } else {
            for flag in ["--home", "--host", "--port"] {
                assert!(!page.content.contains(flag), "{}: {flag}", page.command);
            }
        }
    }
    let help = command(&home, &["help"]);
    assert!(help.status.success());
    assert!(!home.exists());
}

#[test]
fn startup_home_is_used_by_every_cli_without_repeating_home_or_port() {
    let fixture = tempfile::tempdir().unwrap();
    let private = fixture.path().join("private");
    let memory = fixture.path().join("chosen memory");
    std::fs::create_dir_all(memory.join("shared")).unwrap();
    std::fs::write(
        memory.join("shared/note.md"),
        "# Chosen\ncustomhomesentinel\n",
    )
    .unwrap();
    let mut server = Running::open_at(&private, &memory);
    assert_eq!(server.run(&["info"])["home"], memory.to_str().unwrap());
    assert_eq!(
        server.run(&["read", "note"])["content"],
        "# Chosen\ncustomhomesentinel\n"
    );
    assert_eq!(
        server.run(&["search", "customhomesentinel"])[0]["path"],
        "shared/note.md"
    );
    assert_eq!(
        server.run(&["setup"])["shared_path"],
        memory.join("shared").to_str().unwrap()
    );
    let first = server.run(&["status"]);
    assert_eq!(first["pid"], server.child.id());
    assert_eq!(first["generation"], 1);
    let duplicate = Command::new(env!("CARGO_BIN_EXE_ctm"))
        .args(["web", "--port", "0"])
        .env("CTM_HOME", &private)
        .output()
        .unwrap();
    assert!(!duplicate.status.success());
    assert!(
        String::from_utf8(duplicate.stderr)
            .unwrap()
            .contains("이미 실행 중")
    );
    assert_eq!(server.run(&["status"])["generation"], first["generation"]);
}

#[test]
fn every_command_exposes_only_its_own_options_and_web_help_matches_dash_h() {
    use clap::CommandFactory;
    use std::collections::{BTreeMap, BTreeSet};
    let expected: BTreeMap<&str, &[&str]> = BTreeMap::from([
        ("ctm", &["help", "version"][..]),
        ("ctm web", &["help", "home", "host", "port"][..]),
        ("ctm setup", &["help", "json"][..]),
        ("ctm guide", &["help", "json"][..]),
        ("ctm info", &["help", "json"][..]),
        ("ctm refresh", &["help", "json"][..]),
        ("ctm read", &["from", "help", "json", "scope"][..]),
        ("ctm links", &["from", "help", "json", "scope"][..]),
        ("ctm backlinks", &["from", "help", "json", "scope"][..]),
        ("ctm resolve", &["from", "help", "json", "scope"][..]),
        (
            "ctm search",
            &["all-terms", "content", "help", "json", "limit", "scope"][..],
        ),
        ("ctm list", &["help", "json", "scope"][..]),
        ("ctm check", &["help", "json", "scope"][..]),
    ]);
    let mut root = ctm::cli::Cli::command();
    root.build();
    let pages = ctm::cli::help_pages();
    assert_eq!(pages.len(), expected.len());
    let fixture = tempfile::tempdir().unwrap();
    for page in pages {
        let definition = match page.command.strip_prefix("ctm ") {
            Some(name) => root.find_subcommand(name).unwrap(),
            None => &root,
        };
        let actual: BTreeSet<_> = definition
            .get_arguments()
            .filter_map(|a| a.get_long())
            .collect();
        assert_eq!(
            actual,
            expected[page.command.as_str()].iter().copied().collect(),
            "{}",
            page.command
        );
        let args: Vec<_> = page
            .command
            .split_whitespace()
            .skip(1)
            .chain(["-h"])
            .collect();
        let result = command(fixture.path(), &args);
        assert!(result.status.success(), "{}", page.command);
        assert_eq!(
            String::from_utf8(result.stdout).unwrap(),
            page.content,
            "{}",
            page.command
        );
    }
    for args in [
        vec!["setup", "--scope", "alpha"],
        vec!["guide", "--scope", "alpha"],
        vec!["info", "--scope", "alpha"],
        vec!["refresh", "--scope", "alpha"],
        vec!["web", "--scope", "alpha"],
        vec!["web", "--json"],
        vec!["--scope", "alpha", "read", "note"],
        vec!["--json", "guide"],
        vec!["meta", "note"],
    ] {
        let result = command(fixture.path(), &args);
        assert_eq!(result.status.code(), Some(2), "{args:?}");
    }
    assert!(!fixture.path().join("system").exists());
}

#[test]
fn non_query_commands_ignore_scope_environment() {
    let fixture = tempfile::tempdir().unwrap();
    let home = fixture.path();
    let _server = Running::open(home);
    for args in [
        vec!["guide", "--json"],
        vec!["setup", "--json"],
        vec!["info", "--json"],
        vec!["refresh", "--json"],
    ] {
        let result = Command::new(env!("CARGO_BIN_EXE_ctm"))
            .args(&args)
            .env("CTM_HOME", home)
            .env("CTM_SCOPE", "../invalid")
            .output()
            .unwrap();
        assert!(
            result.status.success(),
            "{args:?}: {}",
            String::from_utf8_lossy(&result.stderr)
        );
    }
    let info = run(home, &["info"]);
    for field in ["scope", "workspace_id", "workspace_path"] {
        assert!(info.get(field).is_none(), "{field}");
    }
}
