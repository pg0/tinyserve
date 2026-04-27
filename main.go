package main

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"fmt"
	"log"
	"math/big"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	flag "github.com/spf13/pflag"
)

const caCN = "tinyserve local CA"

const defaultIndex = `<!doctype html>
<html lang="en">
<head><meta charset="utf-8"><title>tinyserve</title>
<style>body{font-family:system-ui,sans-serif;margin:2rem;max-width:640px}code{background:#eee;padding:2px 6px;border-radius:4px}</style>
</head>
<body>
<h1>tinyserve is running</h1>
<p>Drop your HTML, JS, images and WebM files into this <code>webroot</code> folder. They will be served from here.</p>
<p>To serve a different folder, run <code>tinyserve.exe -webroot=path\to\folder</code>.</p>
</body></html>
`

func main() {
	webroot := flag.StringP("webroot", "w", "", "directory to serve (default: ./webroot next to exe, auto-created)")
	dir := flag.StringP("dir", "d", "", "alias for --webroot")
	httpPort := flag.Int("http", 8080, "HTTP port (0 to disable)")
	httpsPort := flag.Int("https", 8443, "HTTPS port (0 to disable)")
	open := flag.BoolP("open", "o", true, "open browser on start")
	certDir := flag.String("certdir", "", "directory for cert files (default: next to exe)")
	installCert := flag.BoolP("installcert", "i", false, "force re-install local CA into Windows CurrentUser Root store")
	noInstallCert := flag.Bool("no-installcert", false, "skip auto-install of CA on first run")
	list := flag.BoolP("list", "l", false, "always show directory listing (ignore index.html)")
	flag.Parse()

	cdir := *certDir
	if cdir == "" {
		exe, _ := os.Executable()
		cdir = filepath.Dir(exe)
	}

	serveDir := *webroot
	if serveDir == "" {
		serveDir = *dir
	}
	if serveDir == "" {
		serveDir = filepath.Join(cdir, "webroot")
		if _, err := os.Stat(serveDir); os.IsNotExist(err) {
			log.Printf("creating default webroot at %s", serveDir)
			must(os.MkdirAll(serveDir, 0755))
			must(os.WriteFile(filepath.Join(serveDir, "index.html"), []byte(defaultIndex), 0644))
		}
	}
	root, err := filepath.Abs(serveDir)
	must(err)

	var fs http.FileSystem = http.Dir(root)
	if *list {
		fs = noIndexFS{fs}
	}
	handler := http.FileServer(fs)

	if *httpPort > 0 {
		go func() {
			addr := fmt.Sprintf(":%d", *httpPort)
			log.Printf("HTTP  listening on http://localhost%s  (serving %s)", addr, root)
			log.Fatal(http.ListenAndServe(addr, handler))
		}()
	}

	if *httpsPort > 0 {
		caCert := filepath.Join(cdir, "ca.pem")
		caKey := filepath.Join(cdir, "ca-key.pem")
		certPath := filepath.Join(cdir, "cert.pem")
		keyPath := filepath.Join(cdir, "key.pem")

		freshCA := false
		if _, err := os.Stat(caCert); os.IsNotExist(err) {
			log.Printf("generating local CA at %s", caCert)
			must(generateCA(caCert, caKey))
			freshCA = true
		}
		if _, err := os.Stat(certPath); os.IsNotExist(err) {
			log.Printf("generating leaf cert signed by local CA")
			must(generateLeaf(caCert, caKey, certPath, keyPath))
		}

		shouldInstall := *installCert || (freshCA && !*noInstallCert)
		if shouldInstall {
			log.Printf("installing local CA in Windows CurrentUser Root store (Windows may prompt for confirmation)")
			if err := installCAWindows(caCert); err != nil {
				log.Printf("installcert failed: %v", err)
				log.Printf("manual fallback: certutil -user -addstore Root \"%s\"", caCert)
			} else {
				log.Printf("local CA installed (Chrome/Edge will trust it)")
			}
		}

		go func() {
			addr := fmt.Sprintf(":%d", *httpsPort)
			log.Printf("HTTPS listening on https://localhost%s  (serving %s)", addr, root)
			srv := &http.Server{
				Addr:      addr,
				Handler:   handler,
				TLSConfig: &tls.Config{MinVersion: tls.VersionTLS12},
			}
			log.Fatal(srv.ListenAndServeTLS(certPath, keyPath))
		}()
	}

	if *open {
		time.Sleep(300 * time.Millisecond)
		url := ""
		if *httpsPort > 0 {
			url = fmt.Sprintf("https://localhost:%d/", *httpsPort)
		} else if *httpPort > 0 {
			url = fmt.Sprintf("http://localhost:%d/", *httpPort)
		}
		if url != "" {
			openBrowser(url)
		}
	}

	select {}
}

func generateCA(certPath, keyPath string) error {
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return err
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		return err
	}
	tmpl := x509.Certificate{
		SerialNumber:          serial,
		Subject:               pkix.Name{CommonName: caCN},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().AddDate(10, 0, 0),
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
		BasicConstraintsValid: true,
		IsCA:                  true,
		MaxPathLenZero:        true,
	}
	der, err := x509.CreateCertificate(rand.Reader, &tmpl, &tmpl, &priv.PublicKey, priv)
	if err != nil {
		return err
	}
	return writePEM(certPath, keyPath, der, priv)
}

func generateLeaf(caCertPath, caKeyPath, certPath, keyPath string) error {
	caCertPEM, err := os.ReadFile(caCertPath)
	if err != nil {
		return err
	}
	caKeyPEM, err := os.ReadFile(caKeyPath)
	if err != nil {
		return err
	}
	cb, _ := pem.Decode(caCertPEM)
	caCert, err := x509.ParseCertificate(cb.Bytes)
	if err != nil {
		return err
	}
	kb, _ := pem.Decode(caKeyPEM)
	caKey, err := x509.ParseECPrivateKey(kb.Bytes)
	if err != nil {
		return err
	}

	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return err
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		return err
	}
	tmpl := x509.Certificate{
		SerialNumber: serial,
		Subject:      pkix.Name{CommonName: "tinyserve localhost"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().AddDate(2, 0, 0),
		KeyUsage:     x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		DNSNames:     []string{"localhost"},
		IPAddresses:  []net.IP{net.ParseIP("127.0.0.1"), net.ParseIP("::1")},
	}
	der, err := x509.CreateCertificate(rand.Reader, &tmpl, caCert, &priv.PublicKey, caKey)
	if err != nil {
		return err
	}
	return writePEM(certPath, keyPath, der, priv)
}

func writePEM(certPath, keyPath string, der []byte, priv *ecdsa.PrivateKey) error {
	cf, err := os.Create(certPath)
	if err != nil {
		return err
	}
	defer cf.Close()
	if err := pem.Encode(cf, &pem.Block{Type: "CERTIFICATE", Bytes: der}); err != nil {
		return err
	}
	keyBytes, err := x509.MarshalECPrivateKey(priv)
	if err != nil {
		return err
	}
	kf, err := os.OpenFile(keyPath, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0600)
	if err != nil {
		return err
	}
	defer kf.Close()
	return pem.Encode(kf, &pem.Block{Type: "EC PRIVATE KEY", Bytes: keyBytes})
}

type noIndexFS struct{ http.FileSystem }

func (n noIndexFS) Open(name string) (http.File, error) {
	if strings.HasSuffix(name, "/index.html") || name == "/index.html" || name == "index.html" {
		return nil, os.ErrNotExist
	}
	return n.FileSystem.Open(name)
}

func installCAWindows(certPath string) error {
	cmd := exec.Command("certutil", "-user", "-addstore", "Root", certPath)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("%v: %s", err, string(out))
	}
	return nil
}

func openBrowser(url string) {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	case "darwin":
		cmd = exec.Command("open", url)
	default:
		cmd = exec.Command("xdg-open", url)
	}
	_ = cmd.Start()
}

func must(err error) {
	if err != nil {
		log.Fatal(err)
	}
}
