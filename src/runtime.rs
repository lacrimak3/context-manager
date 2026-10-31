use anyhow::{Context, Result, bail};
use kiwi_rs::{Kiwi, KiwiConfig};
use std::{
    fs,
    path::{Path, PathBuf},
};
use walkdir::WalkDir;

pub const KIWI_VERSION: &str = "v0.24.0";

pub fn kiwi(cache_root: Option<&Path>) -> Result<Kiwi> {
    if std::env::var_os("KIWI_LIBRARY_PATH").is_some()
        && std::env::var_os("KIWI_MODEL_PATH").is_some()
    {
        return Kiwi::from_config(config()).context("한국어 검색을 준비할 수 없습니다");
    }
    let cache = std::env::var_os("KIWI_RS_CACHE_DIR")
        .map(PathBuf::from)
        .or_else(|| cache_root.map(Path::to_owned))
        .or_else(|| dirs::home_dir().map(|p| p.join(".ctm/system/kiwi")))
        .context("검색 파일을 저장할 위치가 없습니다")?
        .join(KIWI_VERSION);
    let (platform, archive_type, library) = match (std::env::consts::OS, std::env::consts::ARCH) {
        ("linux", "x86_64") => ("lnx_x86_64", "tgz", "libkiwi.so"),
        ("linux", "aarch64") => ("lnx_aarch64", "tgz", "libkiwi.so"),
        ("macos", "x86_64") => ("mac_x86_64", "tgz", "libkiwi.dylib"),
        ("macos", "aarch64") => ("mac_arm64", "tgz", "libkiwi.dylib"),
        ("windows", "x86_64") => ("win_x64", "zip", "kiwi.dll"),
        _ => bail!("이 환경에서 한국어 검색을 준비할 수 없습니다"),
    };
    let library_root = cache.join("library");
    let model_root = cache.join("model");
    if find(&library_root, library).is_none() {
        let name = format!("kiwi_{platform}_{KIWI_VERSION}.{archive_type}");
        fetch_extract(&name, &library_root)?;
    }
    if find(&model_root, "default.dict").is_none() {
        fetch_extract(&format!("kiwi_model_{KIWI_VERSION}_base.tgz"), &model_root)?;
    }
    let library = find(&library_root, library).context("한국어 검색 파일을 찾을 수 없습니다")?;
    let model = find(&model_root, "default.dict")
        .and_then(|p| p.parent().map(Path::to_owned))
        .context("한국어 검색 사전을 찾을 수 없습니다")?;
    Kiwi::from_config(config().with_library_path(library).with_model_path(model))
        .context("한국어 검색을 시작할 수 없습니다")
}

fn config() -> KiwiConfig {
    let mut config = KiwiConfig::default();
    // CLI documents are analyzed sequentially; avoid starting an unused worker pool.
    config.builder.num_threads = 1;
    config
}

fn find(root: &Path, name: &str) -> Option<PathBuf> {
    WalkDir::new(root)
        .into_iter()
        .filter_map(Result::ok)
        .map(|e| e.into_path())
        .find(|p| p.file_name().is_some_and(|n| n == name) && p.is_file())
}

fn fetch_extract(name: &str, destination: &Path) -> Result<()> {
    fs::create_dir_all(destination)?;
    let archive = destination.join("download.archive");
    let url = format!("https://github.com/bab2min/Kiwi/releases/download/{KIWI_VERSION}/{name}");
    let mut response = ureq::get(&url)
        .call()
        .context("검색에 필요한 파일을 받을 수 없습니다. 네트워크 연결을 확인하세요")?;
    let mut output = fs::File::create(&archive)?;
    std::io::copy(&mut response.body_mut().as_reader(), &mut output)?;
    drop(output);
    if name.ends_with(".zip") {
        zip::ZipArchive::new(fs::File::open(&archive)?)?.extract(destination)?;
    } else {
        tar::Archive::new(flate2::read::GzDecoder::new(fs::File::open(&archive)?))
            .unpack(destination)?;
    }
    fs::remove_file(archive)?;
    Ok(())
}
