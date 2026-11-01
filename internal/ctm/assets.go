package ctm

import "embed"

//go:embed system/*.md web/*
var assets embed.FS

const Version = "0.1.0"

func Guide(topic string) (string, error) {
	name := map[string]string{"usage": "guide", "guide": "guide", "setup": "setup", "links": "links"}[topic]
	if name == "" {
		return "", errf("사용 안내 주제: usage, setup, links")
	}
	b, err := assets.ReadFile("system/" + name + ".md")
	return string(b), err
}
