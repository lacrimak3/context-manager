#!/usr/bin/env python3
"""Fetch the native static library used while building ctm."""
import os
from pathlib import Path
import platform
import shlex
import tarfile
import urllib.request

arch = {"x86_64": "amd64", "aarch64": "arm64"}.get(platform.machine())
if platform.system() != "Linux" or arch is None:
    raise SystemExit("The standalone build supports Linux x86_64 and aarch64.")
cache = Path(os.environ.get("CTM_BUILD_CACHE", Path.home() / ".cache/ctm-build")).resolve()
native = cache / "duckdb-2.0.0"
native.mkdir(parents=True, exist_ok=True)
if not (native / "libduckdb_static.a").is_file():
    archive = cache / f"duckdb-static-libs-linux-{arch}-v2.0.0.tar.gz"
    if not archive.is_file():
        temporary = archive.with_suffix(".download")
        urllib.request.urlretrieve(f"https://github.com/duckdb/duckdb/releases/download/v2.0.0/duckdb-static-libs-linux-{arch}.tar.gz", temporary)
        temporary.replace(archive)
    with tarfile.open(archive) as source:
        source.extractall(native, filter="data")
print(f"export DUCKDB_LIB_DIR={shlex.quote(str(native))}")
print("export DUCKDB_STATIC=1")
