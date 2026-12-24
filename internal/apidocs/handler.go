package apidocs

import (
	_ "embed"
	"net/http"
)

//go:embed openapi.yaml
var specification []byte

func Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/yaml; charset=utf-8")
		w.Header().Set("Cache-Control", "public, max-age=300")
		_, _ = w.Write(specification)
	})
}

func Specification() []byte { return append([]byte(nil), specification...) }
