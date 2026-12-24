package client

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

const LocalHostID = "local"

type HostConfig struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Kind       string `json:"kind"`
	Addr       string `json:"addr,omitempty"`
	PeerID     string `json:"peer_id,omitempty"`
	PeerSecret string `json:"peer_secret,omitempty"`
	Role       string `json:"role,omitempty"`
	SSHHost    string `json:"ssh_host,omitempty"`
}

type HostsFile struct {
	Default string       `json:"default"`
	Hosts   []HostConfig `json:"hosts"`
}

var hostIDPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

func ValidateHostID(id string) error {
	id = strings.TrimSpace(id)
	if !hostIDPattern.MatchString(id) {
		return fmt.Errorf("홈 이름에는 영문, 숫자, '.', '-', '_'를 사용하세요: %s", id)
	}
	return nil
}

func hostsPath() (string, error) {
	file := strings.TrimSpace(os.Getenv("CTM_HOSTS"))
	if file == "" {
		user, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		file = filepath.Join(user, ".ctm", "hosts.json")
	}
	return expandAbsPath(file)
}

func defaultHostsFile() HostsFile {
	return HostsFile{
		Default: LocalHostID,
		Hosts: []HostConfig{
			{ID: LocalHostID, Name: "로컬", Kind: "local", Role: "local"},
		},
	}
}

func LoadHosts() (HostsFile, error) {
	file, err := hostsPath()
	if err != nil {
		return HostsFile{}, err
	}
	raw, err := os.ReadFile(file)
	if os.IsNotExist(err) {
		return defaultHostsFile(), nil
	}
	if err != nil {
		return HostsFile{}, err
	}
	var hf HostsFile
	if err := json.Unmarshal(raw, &hf); err != nil {
		return HostsFile{}, fmt.Errorf("호스트 설정을 읽을 수 없습니다 (%s): %w", file, err)
	}
	hasLocal := false
	for _, h := range hf.Hosts {
		if h.ID == LocalHostID {
			hasLocal = true
			break
		}
	}
	if !hasLocal {
		hf.Hosts = append([]HostConfig{{ID: LocalHostID, Name: "로컬", Kind: "local", Role: "local"}}, hf.Hosts...)
	}
	if strings.TrimSpace(hf.Default) == "" {
		hf.Default = LocalHostID
	}
	return hf, nil
}

func SaveHosts(hf HostsFile) error {
	file, err := hostsPath()
	if err != nil {
		return err
	}
	if hf.Default == "" {
		hf.Default = LocalHostID
	}
	return writeJSONFile(file, hf, 0600)
}

func (hf HostsFile) Find(id string) (HostConfig, bool) {
	id = strings.TrimSpace(id)
	for _, h := range hf.Hosts {
		if h.ID == id {
			return h, true
		}
	}
	return HostConfig{}, false
}

func (hf HostsFile) Upsert(cfg HostConfig) HostsFile {
	for i := range hf.Hosts {
		if hf.Hosts[i].ID == cfg.ID {
			hf.Hosts[i] = cfg
			return hf
		}
	}
	hf.Hosts = append(hf.Hosts, cfg)
	return hf
}

func (hf HostsFile) Remove(id string) (HostsFile, error) {
	if id == LocalHostID {
		return hf, fmt.Errorf("로컬 홈은 삭제할 수 없습니다")
	}
	found := false
	kept := make([]HostConfig, 0, len(hf.Hosts))
	for _, h := range hf.Hosts {
		if h.ID == id {
			found = true
			continue
		}
		kept = append(kept, h)
	}
	if !found {
		return hf, fmt.Errorf("등록된 홈을 찾을 수 없습니다: %s", id)
	}
	hf.Hosts = kept
	if hf.Default == id {
		hf.Default = LocalHostID
	}
	return hf, nil
}

func expandAbsPath(p string) (string, error) {
	if p == "~" || strings.HasPrefix(p, "~/") {
		user, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		p = filepath.Join(user, strings.TrimPrefix(p, "~"))
	}
	return filepath.Abs(p)
}

func writeJSONFile(target string, v any, perm os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(target), 0700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(target), ".ctm-cfg-")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if err := tmp.Chmod(perm); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Write(append(data, '\n')); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), target)
}
