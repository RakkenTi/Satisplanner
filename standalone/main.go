package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"
)

var version = "0.1.0"

func probeExistingInstance(url string) bool {
	client := &http.Client{Timeout: 500 * time.Millisecond}
	resp, err := client.Get(url + "/api/health")
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return false
	}
	var payload struct {
		App string `json:"app"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return false
	}
	return payload.App == "satisplanner"
}

func displayHost(bindHost string) string {
	if bindHost == "" || bindHost == "0.0.0.0" || bindHost == "::" {
		return "127.0.0.1"
	}
	return bindHost
}

func main() {
	host := flag.String("host", "127.0.0.1", "Host interface to bind")
	port := flag.Int("port", 41731, "Port to listen on (0 for random available port)")
	noOpen := flag.Bool("no-open", false, "Do not open the browser automatically")
	appMode := flag.Bool("app", false, "Open in a chromeless browser app window when available")
	dataDir := flag.String("data-dir", "", "Directory used to store plan.json")
	showVersion := flag.Bool("version", false, "Print version and exit")
	flag.Parse()

	if *showVersion {
		fmt.Printf("Satisplanner %s\n", version)
		return
	}

	portExplicit := false
	flag.Visit(func(f *flag.Flag) {
		if f.Name == "port" {
			portExplicit = true
		}
	})

	resolvedDir := *dataDir
	if resolvedDir == "" {
		dir, err := defaultDataDir()
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error resolving data directory: %v\n", err)
			os.Exit(1)
		}
		resolvedDir = dir
	}

	assets, err := loadEmbeddedDist()
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error loading embedded assets: %v\n", err)
		os.Exit(1)
	}

	addr := net.JoinHostPort(*host, strconv.Itoa(*port))
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		if !portExplicit {
			probeURL := "http://" + net.JoinHostPort(displayHost(*host), strconv.Itoa(*port))
			if probeExistingInstance(probeURL) {
				fmt.Printf("Satisplanner is already running at %s\n", probeURL)
				if !*noOpen {
					if openErr := openBrowser(probeURL, *appMode); openErr != nil {
						fmt.Fprintf(os.Stderr, "Could not open browser: %v\n", openErr)
					}
				}
				return
			}
			ln, err = net.Listen("tcp", net.JoinHostPort(*host, "0"))
		}
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error listening on %s: %v\n", addr, err)
			os.Exit(1)
		}
	}

	actualPort := ln.Addr().(*net.TCPAddr).Port
	serveURL := "http://" + net.JoinHostPort(displayHost(*host), strconv.Itoa(actualPort))

	store := NewPlanStore(resolvedDir)
	srv := &http.Server{
		Handler:           NewServer(assets, store, version),
		ReadHeaderTimeout: 10 * time.Second,
	}

	fmt.Printf("Satisplanner %s\n", version)
	fmt.Printf("Serving at: %s\n", serveURL)
	fmt.Printf("Data dir:   %s\n", store.Dir())
	fmt.Println("Press Ctrl+C to stop.")

	errCh := make(chan error, 1)
	go func() {
		if serveErr := srv.Serve(ln); serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) {
			errCh <- serveErr
		}
		close(errCh)
	}()

	if !*noOpen {
		if openErr := openBrowser(serveURL, *appMode); openErr != nil {
			fmt.Fprintf(os.Stderr, "Open this URL in your browser: %s (auto-open failed: %v)\n", serveURL, openErr)
		}
	}

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)

	select {
	case serveErr := <-errCh:
		if serveErr != nil {
			fmt.Fprintf(os.Stderr, "Server error: %v\n", serveErr)
			os.Exit(1)
		}
	case <-sigCh:
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(ctx)
	}
}
