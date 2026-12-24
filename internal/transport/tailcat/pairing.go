package tailcat

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"
)

type PairingPayload struct {
	Addr  string `json:"addr"`
	Token string `json:"token"`
	Kind  string `json:"kind"`
}

func EncodePairingKey(p PairingPayload) (string, error) {
	raw, err := json.Marshal(p)
	if err != nil {
		return "", err
	}
	return "ctm1:" + base64.RawURLEncoding.EncodeToString(raw), nil
}

func DecodePairingKey(key string) (PairingPayload, error) {
	key = strings.TrimSpace(key)
	body, ok := strings.CutPrefix(key, "ctm1:")
	if !ok || body == "" {
		return PairingPayload{}, fmt.Errorf("페어링 키 형식을 확인하세요")
	}
	raw, err := base64.RawURLEncoding.DecodeString(body)
	if err != nil {
		return PairingPayload{}, fmt.Errorf("페어링 키를 해석할 수 없습니다")
	}
	var p PairingPayload
	if err := json.Unmarshal(raw, &p); err != nil || p.Addr == "" || p.Token == "" {
		return PairingPayload{}, fmt.Errorf("페어링 키 내용이 올바르지 않습니다")
	}
	if p.Kind != "permanent" && p.Kind != "temporary" {
		p.Kind = "permanent"
	}
	return p, nil
}
