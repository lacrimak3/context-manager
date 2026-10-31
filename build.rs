fn main() {
    println!("cargo:rustc-check-cfg=cfg(ctm_external_duckdb_static)");
    println!("cargo:rerun-if-env-changed=DUCKDB_STATIC");
    println!("cargo:rerun-if-env-changed=DUCKDB_LIB_DIR");
    assert!(
        std::env::var("DUCKDB_STATIC").is_ok_and(|v| v != "0"),
        "Build ctm with scripts/build.sh so DuckDB is linked into the executable"
    );
    let directory = std::path::PathBuf::from(
        std::env::var_os("DUCKDB_LIB_DIR").expect("DUCKDB_LIB_DIR: run scripts/build.sh"),
    );
    let target = std::env::var("CARGO_CFG_TARGET_OS").unwrap_or_default();
    assert_eq!(
        target, "linux",
        "The standalone build currently supports Linux"
    );
    println!("cargo:rustc-cfg=ctm_external_duckdb_static");
    let mut archives: Vec<_> = std::fs::read_dir(&directory)
        .expect("DuckDB directory")
        .filter_map(Result::ok)
        .map(|e| e.path())
        .filter(|p| p.extension().is_some_and(|e| e == "a"))
        .collect();
    archives.sort();
    println!("cargo:rustc-link-arg=-Wl,--export-dynamic");
    println!("cargo:rustc-link-arg=-Wl,--start-group");
    for archive in archives {
        println!("cargo:rustc-link-arg={}", archive.display());
    }
    println!("cargo:rustc-link-arg=-Wl,--end-group");
    for library in ["stdc++", "m", "dl", "pthread"] {
        println!("cargo:rustc-link-arg=-l{library}");
    }
}
