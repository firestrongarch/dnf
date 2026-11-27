package main

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// hmacSecretHex is injected at build time:
//
//	go build -ldflags "-X main.hmacSecretHex=<hex-secret>"
//
// It can also be supplied through DNF_PVF_SECRET or -secret-file.
var hmacSecretHex string

var serverURLRe = regexp.MustCompile(`(?m)^\s*server_url\s*=\s*"([^"]*)"`)

func hashFile(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

type pvfManifest struct {
	SHA256 string `json:"sha256"`
	Size   int64  `json:"size"`
	URL    string `json:"url"`
}

func assetBase(upstream string) string {
	u, err := url.Parse(upstream)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return upstream
	}
	return u.Scheme + "://" + u.Host
}

func fetchManifest(base string) (pvfManifest, error) {
	var m pvfManifest
	client := &http.Client{Timeout: 15 * time.Second}
	resp, err := client.Get(strings.TrimRight(base, "/") + "/pvf/manifest.json")
	if err != nil {
		return m, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return m, fmt.Errorf("manifest status %d", resp.StatusCode)
	}
	if err := json.NewDecoder(resp.Body).Decode(&m); err != nil {
		return m, err
	}
	if len(m.SHA256) != 64 || m.URL == "" {
		return m, fmt.Errorf("invalid manifest")
	}
	return m, nil
}

func ensurePVF(dir, base string) (string, error) {
	path := filepath.Join(dir, "Script.pvf")
	local, localErr := hashFile(path)
	if localErr != nil && !os.IsNotExist(localErr) {
		return "", localErr
	}
	m, err := fetchManifest(base)
	if err != nil {
		if localErr != nil {
			return "", fmt.Errorf("cannot read Script.pvf and manifest unavailable: %v", err)
		}
		log.Printf("PVF manifest unavailable (%v); using local Script.pvf", err)
		return local, nil
	}
	if strings.EqualFold(local, m.SHA256) {
		log.Printf("Script.pvf already up to date (%s)", local[:12])
		return local, nil
	}
	log.Printf("Script.pvf update required: local=%s remote=%s", short(local), short(m.SHA256))
	downloadURL := m.URL
	if u, err := url.Parse(downloadURL); err == nil && !u.IsAbs() {
		b, _ := url.Parse(base)
		downloadURL = b.ResolveReference(u).String()
	}
	client := &http.Client{Timeout: 30 * time.Minute}
	resp, err := client.Get(downloadURL)
	if err != nil {
		return "", fmt.Errorf("download PVF: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("download PVF: status %d", resp.StatusCode)
	}
	tmp := path + ".download"
	f, err := os.Create(tmp)
	if err != nil {
		return "", err
	}
	h := sha256.New()
	n, copyErr := io.Copy(io.MultiWriter(f, h), resp.Body)
	closeErr := f.Close()
	if copyErr != nil {
		_ = os.Remove(tmp)
		return "", copyErr
	}
	if closeErr != nil {
		_ = os.Remove(tmp)
		return "", closeErr
	}
	sum := hex.EncodeToString(h.Sum(nil))
	if !strings.EqualFold(sum, m.SHA256) {
		_ = os.Remove(tmp)
		return "", fmt.Errorf("PVF hash mismatch after download: got %s", sum)
	}
	if m.Size > 0 && n != m.Size {
		_ = os.Remove(tmp)
		return "", fmt.Errorf("PVF size mismatch: got %d, want %d", n, m.Size)
	}
	backup := path + ".bak-pvfguard"
	if err := os.Remove(backup); err != nil && !os.IsNotExist(err) {
		log.Printf("warning: cannot remove old PVF backup: %v", err)
	}
	if localErr == nil {
		if err := os.Rename(path, backup); err != nil {
			_ = os.Remove(tmp)
			return "", fmt.Errorf("backup old PVF: %w", err)
		}
	}
	if err := os.Rename(tmp, path); err != nil {
		if localErr == nil {
			_ = os.Rename(backup, path)
		}
		_ = os.Remove(tmp)
		return "", fmt.Errorf("replace PVF: %w", err)
	}
	final, err := hashFile(path)
	if err != nil || !strings.EqualFold(final, m.SHA256) {
		return "", fmt.Errorf("PVF verify after replace failed: %v", err)
	}
	log.Printf("Script.pvf updated successfully (%s), old file: %s", short(final), backup)
	return final, nil
}

func short(h string) string {
	if len(h) > 12 {
		return h[:12]
	}
	return h
}

func patchConfig(dir, listen string) {
	path := filepath.Join(dir, "Config.toml")
	b, err := os.ReadFile(path)
	if err != nil {
		log.Printf("Config.toml not found: %v (set server_url manually)", err)
		return
	}
	text := string(b)
	if !serverURLRe.MatchString(text) {
		log.Printf("server_url not found in Config.toml; set it manually to http://%s", listen)
		return
	}
	backup := path + ".bak-pvfguard"
	if _, err := os.Stat(backup); os.IsNotExist(err) {
		_ = os.WriteFile(backup, b, 0600)
	}
	text = serverURLRe.ReplaceAllString(text, `server_url = "http://`+listen+`"`)
	if err := os.WriteFile(path, []byte(text), 0600); err != nil {
		log.Printf("write Config.toml: %v", err)
	} else {
		log.Printf("Config.toml server_url -> http://%s", listen)
	}
}

func readServerURL(dir string) string {
	paths := []string{
		filepath.Join(dir, "Config.toml.bak-pvfguard"),
		filepath.Join(dir, "Config.toml"),
	}
	for _, p := range paths {
		b, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		if m := serverURLRe.FindStringSubmatch(string(b)); len(m) == 2 && m[1] != "" {
			return m[1]
		}
	}
	return ""
}

func main() {
	listen := flag.String("listen", "127.0.0.1:15505", "local listen address")
	upstream := flag.String("upstream", "", "server gate address (default: Config.toml server_url)")
	noLaunch := flag.Bool("no-launch", false, "do not auto-launch dnf-launcher.exe")
	assetBaseFlag := flag.String("asset-base", "", "manifest/PVF asset base (default: upstream scheme://host)")
	secretFile := flag.String("secret-file", "", "file containing hex HMAC secret (default: built-in value or DNF_PVF_SECRET)")
	flag.Parse()

	exe, err := os.Executable()
	if err != nil {
		log.Fatal(err)
	}
	dir := filepath.Dir(exe)
	_ = os.Chdir(dir)

	if *secretFile != "" {
		b, err := os.ReadFile(*secretFile)
		if err != nil {
			log.Fatalf("read secret file: %v", err)
		}
		hmacSecretHex = strings.TrimSpace(string(b))
	} else if hmacSecretHex == "" {
		hmacSecretHex = strings.TrimSpace(os.Getenv("DNF_PVF_SECRET"))
	}
	secret, err := hex.DecodeString(hmacSecretHex)
	if err != nil || len(secret) == 0 {
		log.Fatal("HMAC secret not set: build with -ldflags \"-X main.hmacSecretHex=<hex>\", set DNF_PVF_SECRET, or pass -secret-file")
	}
	if *upstream == "" {
		if u := readServerURL(dir); u != "" {
			*upstream = u
		} else {
			log.Fatal("upstream not set: pass -upstream or set server_url in Config.toml")
		}
	}
	base := *assetBaseFlag
	if base == "" {
		base = assetBase(*upstream)
	}
	hash, err := ensurePVF(dir, base)
	if err != nil {
		log.Fatalf("PVF update failed: %v", err)
	}
	target, err := url.Parse(*upstream)
	if err != nil {
		log.Fatalf("bad upstream: %v", err)
	}
	proxy := httputil.NewSingleHostReverseProxy(target)
	proxy.ErrorHandler = func(w http.ResponseWriter, r *http.Request, err error) {
		log.Printf("upstream error: %v", err)
		http.Error(w, "server unavailable", http.StatusBadGateway)
	}

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ts := strconv.FormatInt(time.Now().Unix(), 10)
		mac := hmac.New(sha256.New, secret)
		mac.Write([]byte(hash + "|" + ts))
		r.Header.Set("X-DNF-PVF-HASH", hash)
		r.Header.Set("X-DNF-PVF-TS", ts)
		r.Header.Set("X-DNF-PVF-SIG", hex.EncodeToString(mac.Sum(nil)))
		proxy.ServeHTTP(w, r)
	})

	ln, err := net.Listen("tcp", *listen)
	if err != nil {
		log.Fatalf("listen %s: %v", *listen, err)
	}
	patchConfig(dir, *listen)
	go func() {
		log.Printf("PVF guard local proxy http://%s -> %s", *listen, *upstream)
		if err := http.Serve(ln, handler); err != nil {
			log.Fatal(err)
		}
	}()

	launcher := filepath.Join(dir, "dnf-launcher.exe")
	if *noLaunch {
		fmt.Println("guard running; start dnf-launcher.exe manually")
		select {}
	}
	if _, err := os.Stat(launcher); err != nil {
		fmt.Println("dnf-launcher.exe not found; guard is running. Start your launcher manually.")
		select {}
	}
	cmd := exec.Command(launcher)
	cmd.Dir = dir
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	log.Printf("starting %s", launcher)
	if err := cmd.Run(); err != nil {
		log.Printf("launcher exited: %v", err)
	}
}
