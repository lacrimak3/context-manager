use serde_json::Value;
use std::{
    io::{BufRead, BufReader, Write},
    path::Path,
    process::{Child, ChildStdin, ChildStdout, Command, Stdio},
};

fn write(home: &Path, path: &str, source: &str) {
    let target = home.join("data").join(path);
    std::fs::create_dir_all(target.parent().unwrap()).unwrap();
    std::fs::write(target, source).unwrap();
}

fn command(home: &Path, args: &[&str]) -> std::process::Output {
    Command::new(env!("CARGO_BIN_EXE_ctm"))
        .arg("--home")
        .arg(home)
        .args(["--json"])
        .args(args)
        .env_remove("CTM_HOME")
        .env("CTM_SCOPE", "alpha,shared")
        .output()
        .unwrap()
}

fn run(home: &Path, args: &[&str]) -> Value {
    let result = command(home, args);
    assert!(
        result.status.success(),
        "{args:?}\nstdout: {}\nstderr: {}",
        String::from_utf8_lossy(&result.stdout),
        String::from_utf8_lossy(&result.stderr)
    );
    serde_json::from_slice(&result.stdout)
        .unwrap_or_else(|e| panic!("{args:?}: {e}: {}", String::from_utf8_lossy(&result.stdout)))
}

struct Session {
    child: Child,
    input: Option<ChildStdin>,
    output: BufReader<ChildStdout>,
    ready: Value,
}

impl Session {
    fn open(home: &Path) -> Self {
        let mut child = Command::new(env!("CARGO_BIN_EXE_ctm"))
            .arg("--home")
            .arg(home)
            .arg("--json")
            .env_remove("CTM_HOME")
            .env("CTM_SCOPE", "alpha,shared")
            .stdin(Stdio::piped())
            .stdout(Stdio::piped())
            .stderr(Stdio::inherit())
            .spawn()
            .unwrap();
        let input = child.stdin.take().unwrap();
        let mut output = BufReader::new(child.stdout.take().unwrap());
        let mut line = String::new();
        assert!(output.read_line(&mut line).unwrap() > 0);
        let ready: Value = serde_json::from_str(&line).unwrap();
        assert_eq!(ready["event"], "ready");
        assert_eq!(ready["status"]["pid"], child.id());
        Self {
            child,
            input: Some(input),
            output,
            ready,
        }
    }

    fn line(&mut self, line: &str) -> Value {
        let input = self.input.as_mut().unwrap();
        writeln!(input, "{line}").unwrap();
        input.flush().unwrap();
        let mut result = String::new();
        assert!(
            self.output.read_line(&mut result).unwrap() > 0,
            "{line}: session closed"
        );
        serde_json::from_str(&result).unwrap_or_else(|e| panic!("{line}: {e}: {result}"))
    }

    fn run(&mut self, args: &[&str]) -> Value {
        let line = args
            .iter()
            .map(|arg| format!("'{}'", arg.replace('\'', "'\\''")))
            .collect::<Vec<_>>()
            .join(" ");
        let result = self.line(&line);
        assert!(result.get("error").is_none(), "{args:?}: {result}");
        result
    }

    fn close_input(&mut self) {
        self.input.take();
        assert!(self.child.wait().unwrap().success());
    }
}

impl Drop for Session {
    fn drop(&mut self) {
        if let Some(mut input) = self.input.take() {
            let _ = writeln!(input, "exit");
        }
        let _ = self.child.wait();
    }
}

#[test]
fn workspace_memory_can_be_navigated_and_searched_from_source_files() {
    let fixture = tempfile::tempdir().unwrap();
    let home = fixture.path().join("ctm");
    let setup = run(&home, &["setup"]);
    assert!(home.join("data/shared").is_dir());
    assert!(!home.join("data/workspaces/alpha").exists());
    assert_eq!(
        setup["workspace_path"],
        home.join("data/workspaces/alpha").to_str().unwrap()
    );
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
    let mut session = Session::open(&home);
    assert_eq!(session.ready["status"]["generation"], 1);
    assert!(
        session
            .run(&["--scope", "all", "search", "internalsentinel"])
            .as_array()
            .unwrap()
            .is_empty()
    );
    assert_eq!(
        session.run(&["--scope", "all", "resolve", "system/private.md"])["status"],
        "missing"
    );
    assert_eq!(session.run(&["list"]).as_array().unwrap().len(), 3);
    assert_eq!(
        session
            .run(&["list", "--scope", "alpha"])
            .as_array()
            .unwrap()
            .len(),
        2
    );
    assert_eq!(
        session
            .run(&["list", "--scope", "shared"])
            .as_array()
            .unwrap()
            .len(),
        1
    );
    assert_eq!(
        session
            .run(&["list", "--scope", "all"])
            .as_array()
            .unwrap()
            .len(),
        4
    );
    let read = session.run(&["read", "설계#검색 규칙"]);
    assert_eq!(read["path"], "workspaces/alpha/design.md");
    let content = read["content"].as_str().unwrap();
    assert!(content.contains("### 예시"));
    assert!(!content.contains("## 다른 내용"));
    let relative = session.run(&[
        "resolve",
        "./design.md#검색 규칙",
        "--from",
        "workspaces/alpha/overview.md",
    ]);
    assert_eq!(relative["path"], read["path"]);
    assert_eq!(relative["line"], read["line"]);
    let metadata = session.run(&["meta", "Architecture"]);
    assert_eq!(
        metadata["metadata"]["tags"],
        serde_json::json!(["rust", "한국어"])
    );
    assert_eq!(metadata["metadata"]["owner"]["name"], "agent");
    let links = session.run(&["links", "overview"]);
    assert_eq!(links.as_array().unwrap().len(), 3);
    assert!(
        links
            .as_array()
            .unwrap()
            .iter()
            .all(|v| v["resolution"]["status"] == "resolved")
    );
    let backlinks = session.run(&["backlinks", "설계"]);
    assert_eq!(backlinks.as_array().unwrap().len(), 2);
    assert_eq!(session.run(&["check"])["ok"], true);
    let english = session.run(&["search", "node.js", "--content"]);
    assert_eq!(english[0]["path"], "workspaces/alpha/design.md");
    assert!(english[0]["content"].as_str().unwrap().contains("node.js"));
    assert!(
        !session
            .run(&["search", "기억을"])
            .as_array()
            .unwrap()
            .is_empty()
    );
    assert_eq!(
        session.run(&["search", "C++"])[0]["path"],
        "workspaces/alpha/design.md"
    );
    assert!(
        session
            .run(&["search", "exclusiveBeta"])
            .as_array()
            .unwrap()
            .is_empty()
    );
    assert_eq!(
        session.run(&["search", "exclusiveBeta", "--scope", "all"])[0]["path"],
        "workspaces/beta/design.md"
    );
    write(&home, "shared/added.md", "# Added\nrebuildsentinel\n");
    session.run(&["refresh"]);
    assert_eq!(
        session.run(&["search", "rebuildsentinel"])[0]["path"],
        "shared/added.md"
    );
    write(
        &home,
        "workspaces/alpha/invalid.md",
        "---\ntags: [broken\n---\n# Invalid metadata\n[[missing-document]]\n",
    );
    session.run(&["refresh"]);
    let check = session.run(&["check"]);
    assert_eq!(check["ok"], false);
    let diagnostics = check["diagnostics"].as_array().unwrap();
    assert!(
        diagnostics
            .iter()
            .any(|d| d["kind"] == "invalid_frontmatter")
    );
    assert!(diagnostics.iter().any(|d| d["kind"] == "missing"));
    assert_eq!(session.run(&["list"]).as_array().unwrap().len(), 5);
    let raw = session.run(&["read", "invalid"]);
    assert!(raw["content"].as_str().unwrap().contains("tags: [broken"));
    assert!(
        session
            .run(&["search", "rebuildsentinel"])
            .as_array()
            .unwrap()
            .len()
            == 1
    );
    let status = session.run(&["status"]);
    let generation = status["generation"].clone();
    for _ in 0..3 {
        assert_eq!(session.run(&["status"])["generation"], generation);
        assert!(
            !session
                .run(&["search", "기억"])
                .as_array()
                .unwrap()
                .is_empty()
        );
    }
    assert_eq!(status["pid"], session.child.id());
    #[cfg(target_os = "linux")]
    assert!(
        std::fs::read_to_string(format!(
            "/proc/{}/task/{}/children",
            session.child.id(),
            session.child.id()
        ))
        .unwrap()
        .trim()
        .is_empty()
    );
    assert!(session.line("search \"unterminated").get("error").is_some());
    assert!(session.line("unknown-command").get("error").is_some());
    assert!(session.run(&["ctm", "--scope", "alpha", "read", "설계"])["content"].is_string());
    assert!(
        session.line("help")["content"]
            .as_str()
            .unwrap()
            .contains("search")
    );
    session.close_input();
}

#[test]
fn help_and_setup_explain_usage_without_development_internals() {
    let fixture = tempfile::tempdir().unwrap();
    let home = fixture.path();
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
    let setup = run(home, &["setup"]);
    assert_eq!(setup["instructions"], include_str!("../system/setup.md"));
    assert!(
        setup["agent_instructions"]
            .as_str()
            .unwrap()
            .starts_with("## CTM 사용법")
    );
}
