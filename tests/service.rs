use ctm::{
    config::Layout,
    query::{Query, Target},
    service::{MemoryService, RefreshPolicy},
};
use serde_json::Value;
use std::{
    path::Path,
    time::{Duration, Instant},
};

fn write(home: &Path, path: &str, source: impl AsRef<[u8]>) {
    let path = home.join("data").join(path);
    std::fs::create_dir_all(path.parent().unwrap()).unwrap();
    std::fs::write(path, source).unwrap();
}
fn layout(home: &Path) -> Layout {
    Layout {
        home: home.join("data"),
        workspace: Some("alpha".into()),
        scope: "alpha,shared".parse().unwrap(),
    }
}
fn search(service: &mut MemoryService, text: &str) -> Value {
    service
        .execute(
            &Query::Search {
                query: text.into(),
                path_prefix: None,
                content: true,
                limit: 10,
                all_terms: false,
            },
            &"all".parse().unwrap(),
        )
        .unwrap()
}
fn wait_for(service: &mut MemoryService, predicate: impl Fn(&ctm::service::Status) -> bool) {
    let deadline = Instant::now() + Duration::from_secs(15);
    loop {
        let status = service.status();
        if predicate(&status) {
            return;
        }
        assert!(Instant::now() < deadline, "{status:?}");
        std::thread::sleep(Duration::from_millis(30));
    }
}

#[test]
fn live_service_refreshes_changes_preserves_the_last_good_snapshot_and_recovers() {
    let fixture = tempfile::tempdir().unwrap();
    let home = fixture.path();
    write(
        home,
        "workspaces/alpha/source.md",
        "# Source\n[[Destination]]\noriginaltoken\n",
    );
    let mut service = MemoryService::with_policy(
        layout(home),
        RefreshPolicy {
            scan_interval: Duration::from_millis(50),
            debounce: Duration::from_millis(30),
            rescan_interval: Duration::from_secs(60),
        },
    )
    .unwrap();
    let scope = "alpha,shared".parse().unwrap();
    assert_eq!(service.status().generation, 1);
    for _ in 0..3 {
        assert_eq!(
            search(&mut service, "originaltoken")[0]["path"],
            "workspaces/alpha/source.md"
        );
    }
    assert_eq!(service.status().generation, 1);
    write(
        home,
        "shared/target.md",
        "---\naliases: [Destination]\n---\n# Target\n한국어 검색 기억을 재사용한다.\n",
    );
    wait_for(&mut service, |status| {
        status.documents == 2 && status.generation > 1
    });
    let target = Target {
        target: "Destination".into(),
        from: None,
    };
    let backlinks = service
        .execute(&Query::Backlinks(target.clone()), &scope)
        .unwrap();
    assert_eq!(backlinks.as_array().unwrap().len(), 1);
    assert_eq!(search(&mut service, "기억")[0]["path"], "shared/target.md");
    assert_eq!(service.execute(&Query::Check, &scope).unwrap()["ok"], true);
    let generation = service.status().generation;
    write(home, "shared/target.md", [0xff, 0xfe]);
    wait_for(&mut service, |status| status.last_error.is_some());
    assert_eq!(service.status().generation, generation);
    assert_eq!(search(&mut service, "기억")[0]["path"], "shared/target.md");
    assert!(
        service.execute(&Query::Read(target), &scope).unwrap()["content"]
            .as_str()
            .unwrap()
            .contains("한국어")
    );
    write(
        home,
        "shared/target.md",
        "---\naliases: [Destination]\n---\n# Target\nupdatedtoken\n",
    );
    service.refresh().unwrap();
    assert!(service.status().last_error.is_none());
    assert_eq!(
        search(&mut service, "updatedtoken")[0]["path"],
        "shared/target.md"
    );
    assert!(search(&mut service, "기억").as_array().unwrap().is_empty());
    std::fs::rename(
        home.join("data/shared/target.md"),
        home.join("data/shared/renamed.md"),
    )
    .unwrap();
    service.refresh().unwrap();
    let backlinks = service
        .execute(
            &Query::Backlinks(Target {
                target: "Destination".into(),
                from: None,
            }),
            &scope,
        )
        .unwrap();
    assert_eq!(backlinks[0]["resolution"]["path"], "shared/renamed.md");
    std::fs::remove_file(home.join("data/shared/renamed.md")).unwrap();
    wait_for(&mut service, |status| status.documents == 1);
    assert!(
        search(&mut service, "updatedtoken")
            .as_array()
            .unwrap()
            .is_empty()
    );
    assert_eq!(service.execute(&Query::Check, &scope).unwrap()["ok"], false);
}

#[test]
fn periodic_refresh_detects_edits_with_unchanged_size_and_timestamp() {
    let fixture = tempfile::tempdir().unwrap();
    let home = fixture.path();
    write(home, "shared/source.md", "# Source\nalphasentinel\n");
    let path = home.join("data/shared/source.md");
    let mut service = MemoryService::with_policy(
        layout(home),
        RefreshPolicy {
            scan_interval: Duration::from_millis(30),
            debounce: Duration::ZERO,
            rescan_interval: Duration::from_millis(300),
        },
    )
    .unwrap();
    let modified = std::fs::metadata(&path).unwrap().modified().unwrap();
    write(home, "shared/source.md", "# Source\nbravosentinel\n");
    std::fs::File::options()
        .write(true)
        .open(&path)
        .unwrap()
        .set_modified(modified)
        .unwrap();
    let deadline = Instant::now() + Duration::from_secs(15);
    while search(&mut service, "bravosentinel")
        .as_array()
        .unwrap()
        .is_empty()
    {
        assert!(Instant::now() < deadline, "{:?}", service.status());
        std::thread::sleep(Duration::from_millis(30));
    }
    assert!(
        search(&mut service, "alphasentinel")
            .as_array()
            .unwrap()
            .is_empty()
    );
    assert!(service.status().generation > 1);
}

#[test]
fn empty_memory_is_a_valid_session_and_can_be_refreshed() {
    let fixture = tempfile::tempdir().unwrap();
    let home = fixture.path();
    let mut service = MemoryService::open(layout(home)).unwrap();
    assert_eq!(service.status().documents, 0);
    assert!(search(&mut service, "기억").as_array().unwrap().is_empty());
    write(home, "shared/first.md", "# First\nfirstsentinel\n");
    service.refresh().unwrap();
    assert_eq!(
        search(&mut service, "firstsentinel")[0]["path"],
        "shared/first.md"
    );
}
