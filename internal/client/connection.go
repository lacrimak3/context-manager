package client

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"ctm/internal/api"
)

type ConnectionConfig struct {
	ServerURL string `json:"server_url"`
	DeviceID  string `json:"device_id,omitempty"`
	Name      string `json:"name,omitempty"`
	Token     string `json:"token,omitempty"`
}

func clientConfigPath() (string, error) {
	file := strings.TrimSpace(os.Getenv("CTM_CLIENT_CONFIG"))
	if file == "" {
		user, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		file = filepath.Join(user, ".ctm", "client.json")
	}
	return expandAbsPath(file)
}

func NormalizeServerURL(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", fmt.Errorf("서버 주소를 입력하세요 (예: http://127.0.0.1:7420)")
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return "", fmt.Errorf("서버 주소 형식이 올바르지 않습니다: %s", raw)
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return "", fmt.Errorf("서버 주소는 http:// 또는 https:// 로 시작해야 합니다: %s", raw)
	}
	if strings.TrimSpace(u.Host) == "" {
		return "", fmt.Errorf("서버 주소에 호스트가 없습니다: %s", raw)
	}
	u.Scheme = scheme
	u.RawQuery = ""
	u.Fragment = ""
	return strings.TrimRight(u.String(), "/"), nil
}

func LoadConnection() (*ConnectionConfig, bool, error) {
	if envURL := strings.TrimSpace(os.Getenv("CTM_SERVER")); envURL != "" {
		normURL, err := NormalizeServerURL(envURL)
		if err != nil {
			return nil, false, err
		}
		return &ConnectionConfig{
			ServerURL: normURL,
			Token:     strings.TrimSpace(os.Getenv("CTM_TOKEN")),
		}, true, nil
	}
	file, err := clientConfigPath()
	if err != nil {
		return nil, false, err
	}
	raw, err := os.ReadFile(file)
	if os.IsNotExist(err) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	var cfg ConnectionConfig
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return nil, false, fmt.Errorf("연결 설정 파일을 읽을 수 없습니다 (%s): %w", file, err)
	}
	if strings.TrimSpace(cfg.ServerURL) == "" {
		return nil, false, nil
	}
	normURL, err := NormalizeServerURL(cfg.ServerURL)
	if err != nil {
		return nil, false, err
	}
	cfg.ServerURL = normURL
	cfg.Token = strings.TrimSpace(cfg.Token)
	cfg.DeviceID = strings.TrimSpace(cfg.DeviceID)
	cfg.Name = strings.TrimSpace(cfg.Name)
	return &cfg, true, nil
}

func SaveConnection(cfg ConnectionConfig) error {
	normURL, err := NormalizeServerURL(cfg.ServerURL)
	if err != nil {
		return err
	}
	cfg.ServerURL = normURL
	cfg.Token = strings.TrimSpace(cfg.Token)
	cfg.DeviceID = strings.TrimSpace(cfg.DeviceID)
	cfg.Name = strings.TrimSpace(cfg.Name)
	file, err := clientConfigPath()
	if err != nil {
		return err
	}
	return writeJSONFile(file, cfg, 0600)
}

func ClearConnection() error {
	file, err := clientConfigPath()
	if err != nil {
		return err
	}
	if err := os.Remove(file); err != nil && !os.IsNotExist(err) {
		return err
	}
	if strings.TrimSpace(os.Getenv("CTM_SERVER")) != "" {
		return fmt.Errorf("설정 파일 연결 정보는 지웠지만 CTM_SERVER 환경 변수가 설정되어 있어 계속 원격 서버로 연결됩니다 (환경 변수를 해제하세요)")
	}
	return nil
}

func ConnectWithPairCode(ctx context.Context, serverURL, code, deviceName string) (ConnectionConfig, error) {
	normURL, err := NormalizeServerURL(serverURL)
	if err != nil {
		return ConnectionConfig{}, err
	}
	code = strings.TrimSpace(code)
	if code == "" {
		return ConnectionConfig{}, fmt.Errorf("--pair에 페어링 코드를 지정하세요")
	}
	deviceName = strings.TrimSpace(deviceName)
	if deviceName == "" {
		if host, herr := os.Hostname(); herr == nil && strings.TrimSpace(host) != "" {
			deviceName = strings.TrimSpace(host)
		} else {
			deviceName = "device"
		}
	}
	c := api.NewRemoteClient(normURL, "")
	res, err := c.ExchangePairingTicket(ctx, code, deviceName)
	if err != nil {
		return ConnectionConfig{}, err
	}
	cfg := ConnectionConfig{
		ServerURL: normURL,
		DeviceID:  res.DeviceID,
		Name:      res.Name,
		Token:     res.Token,
	}
	if err := SaveConnection(cfg); err != nil {
		return ConnectionConfig{}, err
	}
	return cfg, nil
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
