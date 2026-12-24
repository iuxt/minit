package msetups

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/yankeguo/minit/internal/mlog"
)

func testWebDAV(t *testing.T) mlog.ProcLogger {
	t.Helper()
	logger, err := mlog.NewProcLogger(mlog.ProcLoggerOptions{ConsoleOut: io.Discard, ConsoleErr: io.Discard})
	require.NoError(t, err)
	t.Cleanup(func() { logger.Close() })
	dir := t.TempDir()
	t.Setenv("MINIT_WEBDAV_ROOT", dir)
	t.Setenv("MINIT_WEBDAV_USERNAME", "")
	t.Setenv("MINIT_WEBDAV_PASSWORD", "")
	require.NoError(t, os.WriteFile(filepath.Join(dir, "file"), []byte("ok"), 0600))
	return logger
}

func TestWebDAVCredentials(t *testing.T) {
	logger := testWebDAV(t)
	for _, tc := range []struct{ user, password string }{
		{"", ""}, {"demo", ""}, {"", "pw"}, {"demo", "pw"},
	} {
		t.Setenv("MINIT_WEBDAV_USERNAME", tc.user)
		t.Setenv("MINIT_WEBDAV_PASSWORD", tc.password)
		srv, err := webDAVServer(logger)
		if (tc.user == "") != (tc.password == "") {
			require.ErrorContains(t, err, "MINIT_WEBDAV_PASSWORD")
			require.Nil(t, srv)
			continue
		}
		require.NoError(t, err)
		req := httptest.NewRequest(http.MethodGet, "/file", nil)
		if tc.user != "" {
			res := httptest.NewRecorder()
			srv.Handler.ServeHTTP(res, req)
			require.Equal(t, http.StatusUnauthorized, res.Code)
			req.SetBasicAuth(tc.user, tc.password)
		}
		res := httptest.NewRecorder()
		srv.Handler.ServeHTTP(res, req)
		require.Equal(t, http.StatusOK, res.Code)
		require.Equal(t, "ok", res.Body.String())
	}
}

func TestWebDAVShutdownDrainsRequests(t *testing.T) {
	logger := testWebDAV(t)
	srv, err := webDAVServer(logger)
	require.NoError(t, err)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	srv.Addr = ln.Addr().String()
	require.NoError(t, ln.Close())
	started, release := make(chan struct{}), make(chan struct{})
	original := srv.Handler
	srv.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(started)
		<-release
		original.ServeHTTP(w, r)
	})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var wg sync.WaitGroup
	startHTTP(ctx, &wg, logger, "WebDAV", srv)
	var conn net.Conn
	require.Eventually(t, func() bool {
		conn, err = net.DialTimeout("tcp", srv.Addr, 100*time.Millisecond)
		return err == nil
	}, 2*time.Second, 10*time.Millisecond)
	defer conn.Close()
	require.NoError(t, conn.SetDeadline(time.Now().Add(4*time.Second)))
	_, err = io.WriteString(conn, "GET /file HTTP/1.0\r\nHost: localhost\r\n\r\n")
	require.NoError(t, err)
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("no request")
	}
	cancel()
	done := make(chan struct{})
	go func() { wg.Wait(); close(done) }()
	select {
	case <-done:
		t.Error("exited during active request")
	case <-time.After(50 * time.Millisecond):
	}
	close(release)
	response, err := io.ReadAll(conn)
	require.NoError(t, err)
	require.Contains(t, string(response), "200 OK")
	require.Contains(t, string(response), "\r\n\r\nok")
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("server did not drain")
	}
}

func TestCancelHTTPRetry(t *testing.T) {
	logger := testWebDAV(t)
	srv := &http.Server{Addr: "invalid"}
	ctx, cancel := context.WithCancel(context.Background())
	var wg sync.WaitGroup
	startHTTP(ctx, &wg, logger, "WebDAV", srv)
	cancel()
	done := make(chan struct{})
	go func() { wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("retry held up shutdown")
	}
}
