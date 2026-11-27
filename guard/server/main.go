package main

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"flag"
	"log"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

var (
	expectedHash string
	secret       []byte
)

func load(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		log.Fatalf("read %s: %v", path, err)
	}
	return strings.TrimSpace(string(b))
}

func verify(r *http.Request) bool {
	h := r.Header.Get("X-DNF-PVF-HASH")
	ts := r.Header.Get("X-DNF-PVF-TS")
	sig := r.Header.Get("X-DNF-PVF-SIG")
	if h == "" || ts == "" || sig == "" {
		return false
	}
	if subtle.ConstantTimeCompare([]byte(h), []byte(expectedHash)) != 1 {
		return false
	}
	n, err := strconv.ParseInt(ts, 10, 64)
	if err != nil {
		return false
	}
	now := time.Now().Unix()
	d := now - n
	if d < -300 || d > 300 {
		return false
	}
	mac := hmac.New(sha256.New, secret)
	mac.Write([]byte(h + "|" + ts))
	want := mac.Sum(nil)
	got, err := hex.DecodeString(sig)
	if err != nil || !hmac.Equal(got, want) {
		return false
	}
	return true
}

func main() {
	listen := flag.String("listen", "0.0.0.0:5505", "listen address")
	upstream := flag.String("upstream", "http://127.0.0.1:5506", "gate upstream")
	hashFile := flag.String("hash-file", "expected_sha256", "expected SHA-256 file")
	secretFile := flag.String("secret-file", "hmac_secret", "HMAC secret file")
	pvfFile := flag.String("pvf-file", "client/Script.pvf", "client PVF file to serve for auto-update")
	flag.Parse()

	expectedHash = load(*hashFile)
	decodedSecret, err := hex.DecodeString(load(*secretFile))
	if err != nil {
		log.Fatalf("bad hmac secret: %v", err)
	}
	secret = decodedSecret
	target, err := url.Parse(*upstream)
	if err != nil {
		log.Fatalf("bad upstream: %v", err)
	}
	proxy := httputil.NewSingleHostReverseProxy(target)
	proxy.ErrorHandler = func(w http.ResponseWriter, r *http.Request, err error) {
		log.Printf("upstream error: %v", err)
		http.Error(w, "gate upstream unavailable", http.StatusBadGateway)
	}

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/healthz":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("ok\n"))
			return
		case "/pvf/manifest.json":
			st, err := os.Stat(*pvfFile)
			if err != nil {
				http.Error(w, "client pvf unavailable", http.StatusServiceUnavailable)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Cache-Control", "no-store")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"sha256": expectedHash,
				"size":   st.Size(),
				"url":    "/pvf/Script.pvf",
			})
			return
		case "/pvf/Script.pvf":
			if _, err := os.Stat(*pvfFile); err != nil {
				http.Error(w, "client pvf unavailable", http.StatusServiceUnavailable)
				return
			}
			w.Header().Set("Content-Disposition", "attachment; filename=Script.pvf")
			http.ServeFile(w, r, *pvfFile)
			return
		}
		if !verify(r) {
			w.Header().Set("X-PVF-Guard", "reject")
			http.Error(w, "client Script.pvf mismatch; update client and use dnf-pvf-guard.exe", http.StatusForbidden)
			return
		}
		// Do not forward the signed guard headers to the gate.
		r.Header.Del("X-DNF-PVF-HASH")
		r.Header.Del("X-DNF-PVF-TS")
		r.Header.Del("X-DNF-PVF-SIG")
		proxy.ServeHTTP(w, r)
	})

	log.Printf("PVF guard listening on %s -> %s", *listen, *upstream)
	log.Fatal(http.ListenAndServe(*listen, handler))
}
