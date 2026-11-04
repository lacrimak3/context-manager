package ctm

import "embed"

//go:embed system/*.md web/*
var assets embed.FS

const Version = "0.1.0"

type GuideTopic struct {
	Topic string `json:"topic"`
	Title string `json:"title"`
}

func GuideTopics() []GuideTopic {
	return []GuideTopic{{"setup", "워크스페이스 설정"}, {"links", "문서 연결"}}
}

func Guide(topic string) (string, error) {
	name := map[string]string{"setup": "setup", "links": "links"}[topic]
	if name == "" {
		return "", errf("안내 문서: setup, links")
	}
	b, err := assets.ReadFile("system/" + name + ".md")
	return string(b), err
}
