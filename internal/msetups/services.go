package msetups

import (
	"context"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/yankeguo/minit/internal/mexec"
	"github.com/yankeguo/minit/internal/mlog"
)

// StartServices validates service configuration before launching any goroutine.
func StartServices(ctx context.Context, wg *sync.WaitGroup, log mlog.ProcLogger, manager *mexec.ProcessManager) error {
	dav, err := webDAVServer(log)
	if err != nil {
		return err
	}
	if dav != nil {
		startHTTP(ctx, wg, log, "WebDAV", dav)
	}
	if port := strings.TrimSpace(os.Getenv("MINIT_PPROF_PORT")); port != "" {
		startHTTP(ctx, wg, log, "pprof", &http.Server{Addr: ":" + port})
	}
	startZombieCleaner(ctx, wg, log, manager)
	return nil
}

func startHTTP(ctx context.Context, wg *sync.WaitGroup, log mlog.ProcLogger, name string, s *http.Server) {
	wg.Add(2)
	go func() {
		defer wg.Done()
		for ctx.Err() == nil {
			log.Printf("starting %s on %s", name, s.Addr)
			err := s.ListenAndServe()
			if err == http.ErrServerClosed {
				return
			}
			log.Errorf("%s server: %v", name, err)
			select {
			case <-ctx.Done():
				return
			case <-time.After(10 * time.Second):
			}
		}
	}()
	go func() {
		defer wg.Done()
		<-ctx.Done()
		timeout, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		if err := s.Shutdown(timeout); err != nil {
			log.Errorf("shut down %s: %v", name, err)
			_ = s.Close()
		}
	}()
}
