// nssdvr-web: live viewer for the NSS / Raysharp PDR-M800 DVR in any modern browser.
//
// Per stream quality (MAIN = 1080p, SUB = low-res), one connection to the DVR
// (/monitor.cgi with a multi-channel mask) is demuxed and fanned out to browser
// tabs. A quality's DVR connection is open only while someone watches it.
// Video is passed through untouched (H.264 Annex-B) and decoded in the browser
// with WebCodecs — no transcoding, no ffmpeg.
//
//	go run ./cmd/nssdvr-web            # then open http://127.0.0.1:8090
package main

import (
	"bufio"
	"embed"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"
	"nssdvr/pkg/config"

	"nssdvr/pkg/dvr"
)

//go:embed web
var webFS embed.FS

// newHTTPServer has no WriteTimeout: it would cut off /stream.
func newHTTPServer(addr string, h http.Handler) *http.Server {
	return &http.Server{Addr: addr, Handler: h, ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 120 * time.Second}
}

func staticHandler() http.Handler {
	sub, _ := fs.Sub(webFS, "web")
	return http.FileServer(http.FS(sub))
}

func main() {
	cfgPath := flag.String("config", "", "settings file (default ~/.nssdvr.yaml)")
	host := flag.String("host", "", "DVR address (overrides config)")
	port := flag.Int("port", 0, "DVR port (overrides config, default 7000)")
	user := flag.String("user", "", "DVR user (overrides config, default admin)")
	pass := flag.String("pass", "", "DVR password (overrides config, default 000000)")
	chans := flag.String("channels", "auto", "hex channel mask to stream (e.g. 0007), or auto = connected cameras")
	listen := flag.String("listen", "", "web UI address (overrides config, default 127.0.0.1:8090; WebCodecs needs localhost or HTTPS)")
	hashPw := flag.Bool("hash-password", false, "read a password from stdin, print its bcrypt hash for remote_password_hash, and exit")
	flag.Parse()
	if *hashPw {
		line, _ := bufio.NewReader(os.Stdin).ReadString('\n')
		pw := strings.TrimRight(line, "\r\n")
		if len(pw) < 8 {
			log.Fatal("password must be at least 8 characters")
		}
		h, err := bcrypt.GenerateFromPassword([]byte(pw), bcrypt.DefaultCost)
		if err != nil {
			log.Fatal(err)
		}
		fmt.Println(string(h))
		return
	}

	cfg, err := config.Load(*cfgPath)
	if err != nil {
		log.Fatal(err)
	}
	for _, o := range []struct {
		dst *string
		v   string
	}{{&cfg.Host, *host}, {&cfg.Username, *user}, {&cfg.Password, *pass}, {&cfg.Listen, *listen}} {
		if o.v != "" {
			*o.dst = o.v
		}
	}
	if *port != 0 {
		cfg.Port = *port
	}
	if cfg.Host == "" {
		log.Fatalf("DVR address not set: put \"host: <ip>\" in %s or pass -host (see nssdvr.example.yaml)", config.DefaultPath())
	}
	host, port, listen = &cfg.Host, &cfg.Port, &cfg.Listen

	client, err := dvr.New(dvr.Config{Host: cfg.Host, Port: cfg.Port, Username: cfg.Username, Password: cfg.Password})
	if err != nil {
		log.Fatal(err)
	}
	srv := &server{
		client:      client,
		chans:       *chans,
		cameras:     cfg.Cameras,
		auth:        newAuth(cfg.RemotePasswordHash),
		listen:      cfg.Listen,
		dataDir:     cfg.DataDir,
		backupsKeep: cfg.BackupsKeep,
		hubs: map[string]*hub{
			"main": newHub("main", dvr.StreamMain),
			"sub":  newHub("sub", dvr.StreamSub),
		},
	}
	sweepClipTemps(filepath.Join(cfg.DataDir, "tmp"))
	go func() { // learn the camera list up front so the page can create tiles
		m := srv.pickMask()
		srv.mu.Lock()
		if srv.mask == 0 {
			srv.mask = m
		}
		srv.mu.Unlock()
	}()
	for _, h := range srv.hubs {
		go h.run(srv)
	}

	log.Printf("DVR %s:%d — local UI http://%s", *host, *port, *listen)
	if cfg.RemotePasswordHash == "" {
		log.Printf("remote listener disabled: remote_password_hash is not set (generate one with nssdvr-web -hash-password)")
	} else {
		go func() {
			log.Printf("remote UI on %s (login required)", cfg.RemoteListen)
			log.Fatal(newHTTPServer(cfg.RemoteListen, newMux(srv, RoleRemote)).ListenAndServe())
		}()
	}
	log.Fatal(newHTTPServer(*listen, newMux(srv, RoleLocal)).ListenAndServe())
}
