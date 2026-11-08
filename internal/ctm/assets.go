package ctm

import (
	"embed"
	"strings"
)

//go:embed system/*.md web/*
var assets embed.FS

const Version = "0.1.0"

type GuideTopic struct {
	Topic string `json:"topic"`
	Title string `json:"title"`
}

func GuideTopics() []GuideTopic {
	return []GuideTopic{{"setup", "워크스페이스 설정"}, {"links", "문서 연결"}, {"ignore", "변경 이력 제외"}}
}

func Guide(topic string) (string, error) {
	var topics []string
	for _, guide := range GuideTopics() {
		if topic == guide.Topic {
			b, err := assets.ReadFile("system/" + guide.Topic + ".md")
			return string(b), err
		}
		topics = append(topics, guide.Topic)
	}
	return "", errf("안내 문서를 선택하세요 (%s)", strings.Join(topics, ", "))
}
