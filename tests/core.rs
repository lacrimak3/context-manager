use ctm::{
    catalog::{Catalog, Document, LinkKind},
    config::Layout,
    markdown, resolve,
    search::Tokenizer,
    system,
};
use serde_json::json;
use std::path::PathBuf;

fn document(path: &str, aliases: &[&str], source: &str) -> Document {
    let (space, workspace) = ctm::catalog::ownership(path);
    Document {
        path: path.into(),
        absolute_path: PathBuf::from("/memory").join(path),
        space: space.into(),
        workspace,
        title: path.into(),
        aliases: aliases.iter().map(|a| (*a).into()).collect(),
        metadata: json!({}),
        headings: markdown::parse(source).headings,
        source: source.into(),
        plain: source.into(),
        body_source: markdown::parse(source).body_source,
        wiki_source: markdown::parse(source).wiki_source,
    }
}
fn layout() -> Layout {
    Layout {
        home: "/ctm".into(),
        workspace: Some("alpha".into()),
        scope: "alpha,shared".parse().unwrap(),
    }
}
fn catalog() -> Catalog {
    Catalog {
        documents: vec![
            document("shared/common.md", &["공통"], "# Common\nbody\n"),
            document("shared/design.md", &[], "# Shared\n"),
            document(
                "workspaces/alpha/design.md",
                &["설계"],
                "# Design\n## 검색 기준\n본문\n### 하위\n내용\n## 다음\n끝\n",
            ),
            document("workspaces/beta/design.md", &[], "# Beta\n"),
            document("workspaces/alpha/nested/source.md", &[], "# Source\n"),
        ],
        links: vec![],
        diagnostics: vec![],
    }
}

#[test]
fn workspace_scope_and_name_resolution_are_consistent() {
    let catalog = catalog();
    let mut layout = layout();
    assert_eq!(catalog.selected(&layout).len(), 4);
    layout.scope = "alpha".parse().unwrap();
    assert_eq!(catalog.selected(&layout).len(), 2);
    layout.scope = "alpha,shared".parse().unwrap();
    let result = resolve::resolve(
        &catalog,
        &layout,
        "설계#검색 기준",
        None,
        LinkKind::Wiki,
        None,
    );
    assert_eq!(result.path.as_deref(), Some("workspaces/alpha/design.md"));
    assert_eq!((result.line, result.end_line), (Some(2), Some(5)));
    let explicit = resolve::resolve(
        &catalog,
        &layout,
        "workspaces/beta/design",
        None,
        LinkKind::Wiki,
        None,
    );
    assert_eq!(explicit.path.as_deref(), Some("workspaces/beta/design.md"));
    let common = resolve::resolve(
        &catalog,
        &layout,
        "[[공통|표시명]]",
        None,
        LinkKind::Wiki,
        None,
    );
    assert_eq!(common.path.as_deref(), Some("shared/common.md"));
}

#[test]
fn relative_links_match_reads_and_preserve_source_context() {
    let catalog = catalog();
    let layout = layout();
    let from = catalog.document("workspaces/alpha/nested/source.md");
    for kind in [LinkKind::Wiki, LinkKind::Markdown] {
        let result = resolve::resolve(
            &catalog,
            &layout,
            "../design.md#검색%20기준",
            from,
            kind,
            None,
        );
        assert!(result.resolved());
        assert_eq!(result.path.as_deref(), Some("workspaces/alpha/design.md"));
    }
    let outside = resolve::resolve(
        &catalog,
        &layout,
        "../../../../escape.md",
        from,
        LinkKind::Markdown,
        None,
    );
    assert_eq!(outside.status, "outside_data");
    assert_eq!(
        resolve::resolve(
            &catalog,
            &layout,
            "https://example.com",
            from,
            LinkKind::Markdown,
            None
        )
        .status,
        "external"
    );
}

#[test]
fn ambiguous_names_and_missing_sections_are_reported() {
    let mut catalog = catalog();
    let layout = layout();
    catalog.documents.push(document(
        "workspaces/alpha/other/design.md",
        &["설계"],
        "# Other\n",
    ));
    let ambiguous = resolve::resolve(&catalog, &layout, "design", None, LinkKind::Wiki, None);
    assert_eq!(ambiguous.status, "ambiguous");
    assert_eq!(ambiguous.candidates.len(), 2);
    let missing = resolve::resolve(
        &catalog,
        &layout,
        "workspaces/alpha/design.md#없는 제목",
        None,
        LinkKind::Wiki,
        None,
    );
    assert_eq!(missing.status, "missing_fragment");
}

#[test]
fn parsing_excludes_examples_and_keeps_heading_positions() {
    let source = "\u{feff}---\naliases: ['[[metadata]]']\n---\n# `API` 사용\n[[actual]]\n`[[inline]]`\n~~~md\n[[fenced]]\n~~~\n    [[indented]]\n## 중복\ntext\n## 중복\nlast\n";
    let parsed = markdown::parse(source);
    assert!(parsed.wiki_source.contains("[[actual]]"));
    for fake in ["[[metadata]]", "[[inline]]", "[[fenced]]", "[[indented]]"] {
        assert!(!parsed.wiki_source.contains(fake), "{fake}");
    }
    assert_eq!(parsed.headings[0].title, "API 사용");
    assert_eq!(parsed.headings[0].line, 4);
    assert_eq!(parsed.headings[2].slug, "중복-1");
}

#[test]
fn technical_terms_keep_their_complete_names() {
    let tokens = Tokenizer::new()
        .tokenize("read_yaml_frontmatter getUserId HTTPServer C++ C# node.js BM25 src/foo.py")
        .unwrap();
    for term in [
        "read_yaml_frontmatter",
        "getuserid",
        "httpserver",
        "c++",
        "c#",
        "node.js",
        "bm25",
        "src/foo.py",
        "frontmatter",
        "user",
        "id",
    ] {
        assert!(
            tokens.contains(&term.to_owned()),
            "missing {term}: {tokens:?}"
        );
    }
    let repeat = Tokenizer::new().tokenize("token token").unwrap();
    assert_eq!(repeat.iter().filter(|t| t.as_str() == "token").count(), 2);
}

#[test]
fn setup_is_a_recipe_and_system_updates_preserve_memory() {
    let temp = tempfile::tempdir().unwrap();
    let root = temp.path();
    let layout = Layout {
        home: root.join("home"),
        workspace: Some("alpha".into()),
        scope: "alpha,shared".parse().unwrap(),
    };
    let setup = system::setup(&layout, root).unwrap();
    assert!(!layout.home.exists());
    assert!(
        !setup["agent_instructions"]
            .as_str()
            .unwrap()
            .contains("<!--")
    );
    assert!(
        setup["agent_instructions"]
            .as_str()
            .unwrap()
            .starts_with("## CTM 사용법")
    );
    assert!(!setup.to_string().contains(".ctm.toml"));
    assert!(!setup["instructions"].as_str().unwrap().contains("{{"));
    for placeholder in [
        "<WORKSPACE_ID>",
        "<WORKSPACE_MEMORY_PATH>",
        "<SHARED_MEMORY_PATH>",
    ] {
        assert!(
            setup["agent_instructions"]
                .as_str()
                .unwrap()
                .contains(placeholder)
        );
    }
    assert!(setup.get("workspace_id").is_none());
    assert!(setup.get("workspace_path").is_none());
    assert_eq!(
        setup["workspaces_path"],
        layout.data().join("workspaces").to_str().unwrap()
    );
    system::ensure_documents(&layout).unwrap();
    std::fs::create_dir_all(layout.shared()).unwrap();
    let memory = layout.shared().join("remember.md");
    std::fs::write(&memory, "keep this").unwrap();
    system::ensure_documents(&layout).unwrap();
    assert_eq!(std::fs::read_to_string(memory).unwrap(), "keep this");
    let guide = system::guide(&layout, "usage").unwrap();
    for internal in [
        "DuckDB",
        "Kiwi",
        "BM25",
        "런타임",
        "토큰",
        "이전 버전",
        "신규 구현",
    ] {
        assert!(!guide.contains(internal), "{internal}");
    }
}

#[test]
fn workspace_selection_is_explicit_and_independent_of_working_directory() {
    let temp = tempfile::tempdir().unwrap();
    let nested = temp.path().join("a/b");
    std::fs::create_dir_all(&nested).unwrap();
    let config = Layout::discover(
        Some(temp.path().join("memory")),
        Some("alpha".parse().unwrap()),
        &nested,
    )
    .unwrap();
    assert_eq!(config.workspace.as_deref(), Some("alpha"));
    assert!(ctm::config::validate_workspace("../escape").is_err());
}
