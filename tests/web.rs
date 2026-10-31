use ctm::{
    cli,
    config::Layout,
    files::{FileError, MemoryFiles},
    query::{Query, Target},
    service::MemoryService,
    system,
    web::{Reply, WebApplication},
};
use serde_json::{Value, json};
use std::path::Path;
fn write(root: &Path, path: &str, source: &str) {
    let file = root.join("data").join(path);
    std::fs::create_dir_all(file.parent().unwrap()).unwrap();
    std::fs::write(file, source).unwrap();
}
fn value(reply: Reply) -> Value {
    assert_eq!(
        reply.status,
        200,
        "{}",
        String::from_utf8_lossy(&reply.body)
    );
    serde_json::from_slice(&reply.body).unwrap()
}
fn url(operation: &str, params: &[(&str, &str)]) -> String {
    format!(
        "/api/viewer/{operation}?{}",
        form_urlencoded::Serializer::new(String::new())
            .extend_pairs(params.iter().copied())
            .finish()
    )
}

#[test]
fn web_reuses_read_relationships_search_writes_and_embedded_help() {
    let fixture = tempfile::tempdir().unwrap();
    let root = fixture.path();
    write(
        root,
        "shared/target.md",
        "---\naliases: [대상]\n---\n# Target\n## 자세히\n기억을 검색한다.\n## Other\n마지막\n",
    );
    write(
        root,
        "workspaces/alpha/source.md",
        "# Source\n[[대상#자세히|이동]]\n[원문](../../shared/target.md)\n[한글](../../shared/한국어.md)\n\u{0060}[[대상]]\u{0060}\n\n~~~md\n[[대상]]\n~~~\n",
    );
    write(root, "shared/한국어.md", "# 한글\n");
    write(root, "system/private.md", "# Private\nprivatewebsentinel\n");
    std::fs::create_dir_all(root.join("system")).unwrap();
    std::fs::write(root.join("system/private.md"), "privatewebsentinel").unwrap();
    let layout = Layout {
        home: root.join("data"),
        workspace: Some("alpha".into()),
        scope: "alpha,shared".parse().unwrap(),
    };
    let mut memory = MemoryService::open(layout.clone()).unwrap();
    let expected = memory
        .execute(
            &Query::Read(Target {
                target: "workspaces/alpha/source.md".into(),
                from: None,
            }),
            &"all".parse().unwrap(),
        )
        .unwrap();
    assert_eq!(expected["links"].as_array().unwrap().len(), 3);
    let html = expected["content_html"].as_str().unwrap();
    let korean_href = form_urlencoded::Serializer::new(String::new())
        .append_pair("file", "shared/한국어.md")
        .finish();
    assert!(
        html.contains(&format!("href=\"/?{korean_href}\"")),
        "{html}"
    );
    assert!(
        html.contains("<a href=\"/?file=shared%2Ftarget.md&amp;anchor="),
        "{html}"
    );
    assert!(html.contains("<code>[[대상]]</code>"), "{html}");
    assert!(
        html.contains("href=\"/?file=shared%2Ftarget.md\""),
        "{html}"
    );
    let section = memory
        .execute(
            &Query::Read(Target {
                target: "대상#자세히".into(),
                from: None,
            }),
            &"all".parse().unwrap(),
        )
        .unwrap();
    assert!(!section["content_html"].as_str().unwrap().contains("Other"));
    let pages = cli::help_pages();
    let app = WebApplication::new(layout, pages.clone(), Some(memory)).unwrap();
    assert_eq!(
        value(app.handle(
            "GET",
            &url("read", &[("path", "workspaces/alpha/source.md")]),
            b""
        )),
        expected
    );
    let root_list = value(app.handle("GET", &url("list", &[]), b""));
    assert_eq!(root_list["items"].as_array().unwrap().len(), 2);
    assert!(
        value(app.handle(
            "GET",
            &url("search", &[("query", "privatewebsentinel")]),
            b""
        ))["items"]
            .as_array()
            .unwrap()
            .is_empty()
    );
    assert_ne!(
        app.handle("GET", &url("list", &[("path", "../system")]), b"")
            .status,
        200
    );
    assert!(
        value(app.handle(
            "GET",
            &url("search", &[("query", "기억"), ("path", "workspaces/alpha")]),
            b""
        ))["items"]
            .as_array()
            .unwrap()
            .is_empty()
    );
    for topic in ["usage", "setup", "links"] {
        let guide = value(app.handle("GET", &url("guide", &[("topic", topic)]), b""));
        assert_eq!(
            guide["content"],
            system::guide(
                &Layout {
                    home: root.join("data"),
                    workspace: None,
                    scope: "all".parse().unwrap()
                },
                topic
            )
            .unwrap()
        );
        assert!(guide["content_html"].is_string());
    }
    let commands = value(app.handle("GET", &url("help", &[]), b""));
    assert!(
        commands["commands"]
            .as_array()
            .unwrap()
            .iter()
            .any(|c| c == "ctm web")
    );
    for page in pages {
        let help = value(app.handle("GET", &url("help", &[("command", &page.command)]), b""));
        assert_eq!(help["content"], page.content);
        if page.command == "ctm web" {
            assert!(page.content.contains("127.0.0.1"));
            assert!(page.content.contains("7420"));
        }
    }
    let create =
        json!({"path":"shared/new.md","content":"# New\nwebwritesentinel\n","create":true});
    let created = value(app.handle(
        "POST",
        "/api/viewer/write",
        &serde_json::to_vec(&create).unwrap(),
    ));
    assert_eq!(created["path"], "shared/new.md");
    assert_eq!(
        value(app.handle("GET", &url("search", &[("query", "webwritesentinel")]), b""))["items"][0]
            ["path"],
        "shared/new.md"
    );
    let save = json!({"path":"shared/new.md","content":"# Changed\nsavedwebsentinel\n","version":created["version"]});
    let saved = value(app.handle(
        "POST",
        "/api/viewer/write",
        &serde_json::to_vec(&save).unwrap(),
    ));
    assert_ne!(saved["version"], created["version"]);
    assert_eq!(
        std::fs::read_to_string(root.join("data/shared/new.md")).unwrap(),
        save["content"].as_str().unwrap()
    );
    assert_eq!(
        app.handle(
            "POST",
            "/api/viewer/write",
            &serde_json::to_vec(&save).unwrap()
        )
        .status,
        409
    );
    assert_eq!(
        app.handle(
            "POST",
            "/api/viewer/write",
            &serde_json::to_vec(&create).unwrap()
        )
        .status,
        409
    );
    assert_eq!(app.handle("GET", "/", b"").status, 200);
    assert_eq!(
        app.handle("GET", "/viewer/app.js", b"").content_type,
        "text/javascript; charset=utf-8"
    );
    assert_eq!(app.handle("GET", "/unknown", b"").status, 404);
}
#[test]
fn shared_file_operations_enforce_the_memory_root_and_preserve_conflicts() {
    let fixture = tempfile::tempdir().unwrap();
    let root = fixture.path();
    std::fs::create_dir_all(root.join("shared")).unwrap();
    std::fs::create_dir_all(root.join("workspaces")).unwrap();
    let files = MemoryFiles::new(root).unwrap();
    for path in [
        "system/private.md",
        "../private.md",
        "/tmp/private.md",
        "shared/../private.md",
        "workspaces/invalid name/note.md",
        "shared/private.txt",
    ] {
        assert!(files.write(path, "test", None, true).is_err(), "{path}");
    }
    files
        .write("shared/nested/note.md", "original", None, true)
        .unwrap();
    let error = files
        .write("shared/nested/note.md", "overwrite", Some("wrong"), false)
        .unwrap_err();
    assert!(matches!(
        error.downcast_ref::<FileError>(),
        Some(FileError::Conflict)
    ));
    assert_eq!(
        std::fs::read_to_string(root.join("shared/nested/note.md")).unwrap(),
        "original"
    );
    #[cfg(unix)]
    {
        let outside = tempfile::tempdir().unwrap();
        std::fs::write(outside.path().join("private.md"), "secret").unwrap();
        std::os::unix::fs::symlink(outside.path(), root.join("shared/outside")).unwrap();
        assert!(files.asset("shared/outside/private.md").is_err());
        assert!(
            files
                .list("shared")
                .unwrap()
                .iter()
                .all(|e| !e.path.contains("outside"))
        );
    }
}
