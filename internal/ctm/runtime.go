package ctm

import (
	"archive/tar"
	"compress/gzip"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const KiwiVersion = "v0.24.0"

func modelPath(l Layout) (string, error) {
	if p := os.Getenv("KIWI_MODEL_PATH"); p != "" {
		return p, nil
	}
	root := filepath.Join(l.System, "kiwi", KiwiVersion, "model")
	if c := os.Getenv("KIWI_RS_CACHE_DIR"); c != "" {
		root = filepath.Join(c, KiwiVersion, "model")
	}
	find := func() string {
		var found string
		_ = filepath.WalkDir(root, func(p string, d os.DirEntry, e error) error {
			if e == nil && !d.IsDir() && d.Name() == "default.dict" {
				found = filepath.Dir(p)
			}
			return nil
		})
		return found
	}
	if p := find(); p != "" {
		return p, nil
	}
	if err := os.MkdirAll(filepath.Dir(root), 0755); err != nil {
		return "", err
	}
	tmp, err := os.MkdirTemp(filepath.Dir(root), ".model-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(tmp)
	client := http.Client{Timeout: 10 * time.Minute}
	resp, err := client.Get("https://github.com/bab2min/Kiwi/releases/download/" + KiwiVersion + "/kiwi_model_" + KiwiVersion + "_base.tgz")
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return "", errf("검색에 필요한 파일을 받을 수 없습니다: %s", resp.Status)
	}
	gz, err := gzip.NewReader(resp.Body)
	if err != nil {
		return "", err
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	for {
		h, e := tr.Next()
		if e == io.EOF {
			break
		}
		if e != nil {
			return "", e
		}
		p := filepath.Clean(h.Name)
		if filepath.IsAbs(p) || p == ".." || strings.HasPrefix(p, ".."+string(filepath.Separator)) {
			return "", errf("검색 파일 경로 오류")
		}
		dest := filepath.Join(tmp, p)
		switch h.Typeflag {
		case tar.TypeDir:
			if e = os.MkdirAll(dest, 0755); e != nil {
				return "", e
			}
		case tar.TypeReg, tar.TypeRegA:
			if e = os.MkdirAll(filepath.Dir(dest), 0755); e != nil {
				return "", e
			}
			f, e := os.OpenFile(dest, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0644)
			if e != nil {
				return "", e
			}
			_, e = io.Copy(f, tr)
			ce := f.Close()
			if e != nil {
				return "", e
			}
			if ce != nil {
				return "", ce
			}
		}
	}
	// Model directories are published only after a complete download and extraction.
	if err = os.RemoveAll(root); err != nil {
		return "", err
	}
	if err = os.Rename(tmp, root); err != nil {
		return "", err
	}
	if p := find(); p != "" {
		return p, nil
	}
	return "", errf("한국어 검색 사전을 찾을 수 없습니다")
}
