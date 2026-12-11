// Devserver exposes the same application use cases on loopback for browser tests.
// It is not part of the desktop application's network surface.
package main

import (
	"ai-ppt-agent/frontend"
	"ai-ppt-agent/internal/application"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
)

func main() {
	root := flag.String("data-dir", ".local/dev-data", "test data directory")
	addr := flag.String("listen", "127.0.0.1:18765", "loopback listen address")
	flag.Parse()
	host, _, e := net.SplitHostPort(*addr)
	if e != nil || net.ParseIP(host) == nil || !net.ParseIP(host).IsLoopback() {
		log.Fatal("only loopback addresses are permitted")
	}
	service, e := application.New(*root)
	if e != nil {
		log.Fatal(e)
	}
	defer service.Close()
	assets, _ := fs.Sub(frontend.Assets, "dist")
	files := http.FileServer(http.FS(assets))
	token := make([]byte, 24)
	_, _ = rand.Read(token)
	session := hex.EncodeToString(token)
	mux := http.NewServeMux()
	mux.HandleFunc("/rpc", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		cookie, e := r.Cookie("local-session")
		if r.Method != "POST" || e != nil || cookie.Value != session || r.Header.Get("X-App-Request") != "1" {
			http.Error(w, "forbidden", 403)
			return
		}
		if origin := r.Header.Get("Origin"); origin != "" && origin != "http://"+r.Host {
			http.Error(w, "origin forbidden", 403)
			return
		}
		var v struct {
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
		}
		if e = json.NewDecoder(io.LimitReader(r.Body, 96<<20)).Decode(&v); e != nil {
			http.Error(w, "invalid request", 400)
			return
		}
		_ = json.NewEncoder(w).Encode(service.Invoke(v.Method, string(v.Params)))
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		http.SetCookie(w, &http.Cookie{Name: "local-session", Value: session, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode})
		w.Header().Set("Cache-Control", "no-store")
		files.ServeHTTP(w, r)
	})
	srv := &http.Server{Addr: *addr, Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	go func() {
		<-stop
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = srv.Shutdown(ctx)
	}()
	fmt.Println("Development application: http://" + *addr)
	if e = srv.ListenAndServe(); e != nil && e != http.ErrServerClosed {
		log.Fatal(e)
	}
}
