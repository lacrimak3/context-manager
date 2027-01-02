package server

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"ctm/internal/api"
	"ctm/internal/core"
	"ctm/internal/web"
)

type Options struct {
	HomeDir   string
	Host      string
	Port      int
	BasePath  string
	Pair      bool
	TTL       string
	HostToken string
	Registry  *core.Registry
	Help      []core.HelpPage
	OnReady   func(webURL string, ticket *api.PairingTicket)
}

func isLoopbackHost(host string) bool {
	h := strings.TrimSpace(host)
	if h == "" || strings.EqualFold(h, "localhost") {
		return true
	}
	ip := net.ParseIP(h)
	return ip != nil && ip.IsLoopback()
}

func Run(ctx context.Context, opts Options) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	if strings.TrimSpace(opts.Host) == "" {
		opts.Host = "127.0.0.1"
	}
	if opts.Port < 0 || opts.Port > 65535 {
		return fmt.Errorf("포트 범위를 확인하세요: %d", opts.Port)
	}
	base, err := web.NormalizeBasePath(opts.BasePath)
	if err != nil {
		return err
	}

	h, err := core.Discover(opts.HomeDir)
	if err != nil {
		return err
	}
	if opts.Registry != nil {
		h = h.WithPlugins(opts.Registry)
	} else {
		h = h.WithPlugins(core.NewRegistry())
	}
	if err := h.Open(); err != nil {
		return err
	}

	hostToken := strings.TrimSpace(opts.HostToken)
	if hostToken == "" {
		hostToken = strings.TrimSpace(os.Getenv("CTM_HOST_TOKEN"))
	}

	apiSrv := api.NewServer(api.ServerOptions{
		Home:             h,
		Help:             opts.Help,
		AllowLocalUnauth: isLoopbackHost(opts.Host),
		HostToken:        hostToken,
	})
	defer apiSrv.Close()

	var ticket *api.PairingTicket
	if opts.Pair {
		var ttl time.Duration
		if rawTTL := strings.TrimSpace(opts.TTL); rawTTL != "" {
			parsed, perr := time.ParseDuration(rawTTL)
			if perr != nil || parsed <= 0 {
				return fmt.Errorf("유효 기간 형식을 확인하세요 (예: 10m, 1h): %s", rawTTL)
			}
			ttl = parsed
		}
		issued, ierr := apiSrv.Peers().IssueTicket(ttl)
		if ierr != nil {
			return ierr
		}
		ticket = &issued
	}

	webHandler, err := web.NewHandler(base, apiSrv)
	if err != nil {
		return err
	}

	listener, err := net.Listen("tcp", net.JoinHostPort(opts.Host, strconv.Itoa(opts.Port)))
	if err != nil {
		return err
	}
	defer listener.Close()

	webURL := "http://" + listener.Addr().String()
	if base != "" {
		webURL += base + "/"
	}

	httpServer := &http.Server{
		Handler:           webHandler,
		ReadHeaderTimeout: 10 * time.Second,
	}

	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		if serveErr := httpServer.Serve(listener); serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) {
			log.Printf("HTTP 서버 오류: %v", serveErr)
			cancel()
		}
	}()

	if opts.OnReady != nil {
		opts.OnReady(webURL, ticket)
	}

	<-ctx.Done()

	shutCtx, shutCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer shutCancel()
	if httpServer.Shutdown(shutCtx) != nil {
		_ = httpServer.Close()
	}
	wg.Wait()
	return nil
}
