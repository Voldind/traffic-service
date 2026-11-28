// Package web реализует входящий HTTP-адаптер (Web UI и JSON API для графиков).
package web

import "embed"

//go:embed templates/*.html static/*
var contentFS embed.FS
