package msetups

import (
	"fmt"
	"net/http"
	"os"
	"strings"

	"github.com/yankeguo/minit/internal/mlog"
	"golang.org/x/net/webdav"
)

func webDAVServer(logger mlog.ProcLogger) (*http.Server, error) {
	envUsername := strings.TrimSpace(os.Getenv("MINIT_WEBDAV_USERNAME"))
	envPassword := strings.TrimSpace(os.Getenv("MINIT_WEBDAV_PASSWORD"))
	envRoot := strings.TrimSpace(os.Getenv("MINIT_WEBDAV_ROOT"))
	if envRoot == "" {
		return nil, nil
	}
	if (envUsername == "") != (envPassword == "") {
		return nil, fmt.Errorf("MINIT_WEBDAV_USERNAME and MINIT_WEBDAV_PASSWORD must both be set or both be empty")
	}
	if err := os.MkdirAll(envRoot, 0755); err != nil {
		return nil, fmt.Errorf("initialize WebDAV root %q: %w", envRoot, err)
	}
	envPort := strings.TrimSpace(os.Getenv("MINIT_WEBDAV_PORT"))
	if envPort == "" {
		envPort = "7486"
	}

	h := &webdav.Handler{
		FileSystem: webdav.Dir(envRoot),
		LockSystem: webdav.NewMemLS(),
		Logger: func(req *http.Request, err error) {
			if err != nil {
				logger.Printf("WebDAV: %s %s: %s", req.Method, req.URL.Path, err.Error())
			} else {
				logger.Printf("WebDAV: %s %s", req.Method, req.URL.Path)
			}
		},
	}
	s := &http.Server{
		Addr: ":" + envPort,
		Handler: http.HandlerFunc(func(rw http.ResponseWriter, req *http.Request) {
			if envUsername != "" && envPassword != "" {
				if username, password, ok := req.BasicAuth(); !ok || username != envUsername || password != envPassword {
					rw.Header().Add("WWW-Authenticate", `Basic realm="Minit WebDAV"`)
					rw.WriteHeader(http.StatusUnauthorized)
					return
				}
			}
			h.ServeHTTP(rw, req)
		}),
	}
	return s, nil
}
