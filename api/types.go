// Package api describes the public JSON wire types, independent of stores.
//
//go:generate go run ../tools/apigen -out ../web/src/api/generated.ts
package api

type Problem struct {
	Code      string `json:"code"`
	RequestID string `json:"requestId"`
}

type Health struct {
	Status string `json:"status"`
}

type Endpoint struct {
	Name, Method, Path string
	Result             any
}

var Endpoints = []Endpoint{
	{"health", "GET", "/healthz", Health{}},
	{"ready", "GET", "/readyz", Health{}},
}
