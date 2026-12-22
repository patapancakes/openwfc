package nas

import (
	"bufio"
	"bytes"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"owfc/common"
	"owfc/logging"
	"strings"
	"time"

	"github.com/logrusorgru/aurora/v3"
	"github.com/patapancakes/minissl"
)

type httpListener struct {
	net.Listener
}

type nasInConn struct {
	net.Conn
	in io.Reader
}

func (c nasInConn) Read(b []byte) (int, error) { return c.in.Read(b) }

func (c nasInConn) Close() error {
	err := c.Conn.Close()
	if closer, ok := c.in.(io.Closer); ok {
		_ = closer.Close()
	}
	return err
}

func (l *httpListener) Accept() (net.Conn, error) {
	conn, err := l.Listener.Accept()
	if err != nil {
		return nil, err
	}

	pr, pw := io.Pipe()
	go func() {
		r := bufio.NewReader(conn)
		if err := filterDuplicateHost(pw, r); err != nil {
			_ = pw.CloseWithError(err)
			return
		}
		_, err := io.Copy(pw, r)
		_ = pw.CloseWithError(err)
	}()
	return &nasInConn{
		Conn: conn,
		in:   pr,
	}, nil
}

func listenAndServe(addr string) {
	logging.Notice("NAS", "Starting HTTP server on", aurora.BrightCyan(addr))

	l, err := net.Listen("tcp", addr)
	common.ShouldNotError(err)
	listener := &httpListener{Listener: l}

	err = server.Serve(listener)
	if err != nil && !errors.Is(err, http.ErrServerClosed) {
		panic(err)
	}
}

func listenAndServeTLS(addr string) {
	logging.Notice("NAS", "Starting HTTPS server on", aurora.BrightCyan(addr))

	leaf, authority, key, err := getConsoleCertKey(common.GetConfig())
	common.ShouldNotError(err)

	var l net.Listener
	l, err = minissl.NewListenerWithCertificates(addr, [][]byte{leaf, authority}, key)
	common.ShouldNotError(err)

	l = &httpListener{Listener: l}

	defer func() {
		common.ShouldNotError(l.Close())
	}()

	err = server.Serve(l)
	if err != nil && !errors.Is(err, http.ErrServerClosed) {
		panic(err)
	}
}

// filterDuplicateHost wraps a net.Conn and filters out duplicate Host headers from the HTTP request,
// making the invalid requests sent by DWC acceptable to the standard library's HTTP server.
func filterDuplicateHost(w *io.PipeWriter, r *bufio.Reader) error {
	// Read the first line of the HTTP request
	line, err := r.ReadString('\n')
	_, errPipe := w.Write([]byte(line))
	if err != nil || errPipe != nil {
		return errPipe
	}

	// Is this an HTTP request we handle?
	if !strings.HasSuffix(line, "HTTP/1.1\r\n") {
		return nil
	}

	// Iterate through the HTTP headers and remove any duplicate Host headers
	hostSeen := false
	for errPipe == nil {
		line, err = r.ReadString('\n')
		if err != nil || line == "\r\n" || line == "\n" {
			_, errPipe = w.Write([]byte(line))
			break
		}

		if strings.HasPrefix(strings.ToLower(line), "host:") {
			if hostSeen {
				continue
			}
			hostSeen = true
		}
		_, errPipe = w.Write([]byte(line))
	}
	return errPipe
}

func getConsoleCertKey(config common.Config) ([]byte, []byte, *rsa.PrivateKey, error) {
	wiiCertPEM, err := os.ReadFile(config.WiiCertPath)
	if err != nil {
		return nil, nil, nil, err
	}
	wiiKeyPEM, err := os.ReadFile(config.WiiKeyPath)
	if err != nil {
		return nil, nil, nil, err
	}

	wiiCertBlock, _ := pem.Decode(wiiCertPEM)
	wiiKeyBlock, _ := pem.Decode(wiiKeyPEM)

	wiiCert, err := x509.ParseCertificate(wiiCertBlock.Bytes)
	if err != nil {
		return nil, nil, nil, err
	}
	wiiKey, err := x509.ParsePKCS8PrivateKey(wiiKeyBlock.Bytes)
	if err != nil {
		return nil, nil, nil, err
	}

	key, err := rsa.GenerateKey(rand.Reader, 1024)
	if err != nil {
		return nil, nil, nil, err
	}

	cert, err := x509.CreateCertificate(rand.Reader, &x509.Certificate{
		Subject:            pkix.Name{CommonName: "*.nintendowifi.net"},
		NotAfter:           time.Now().UTC().Add(time.Hour * 24 * 365 * 5),
		SignatureAlgorithm: x509.SHA1WithRSA,
	}, wiiCert, &key.PublicKey, wiiKey)
	if err != nil {
		return nil, nil, nil, err
	}

	// wii exploit
	cert = bytes.ReplaceAll(cert, []byte{0x05, 0x00, 0x03, 0x81, 0x81}, []byte{0x04, 0x00, 0x03, 0x81, 0x81})

	return cert, wiiCert.Raw, key, nil
}
